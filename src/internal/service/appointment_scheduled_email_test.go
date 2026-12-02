package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"b2b-diagnostic-aggregator/apis/internal/config"
	"b2b-diagnostic-aggregator/apis/internal/domain"
	"b2b-diagnostic-aggregator/apis/internal/dto"
	persistencemodels "b2b-diagnostic-aggregator/apis/internal/persistence/models"
	"b2b-diagnostic-aggregator/apis/internal/repository"
	"b2b-diagnostic-aggregator/apis/internal/timeutil"
)

type fakeEmailEnqueuer struct {
	queued []domain.QueuedEmail
	err    error
}

func (f *fakeEmailEnqueuer) Enqueue(ctx context.Context, e domain.QueuedEmail) error {
	if f.err != nil {
		return f.err
	}
	f.queued = append(f.queued, e)
	return nil
}

type mockLeadRepoForApptEmail struct {
	repository.LeadRepository
	leads map[int64]*domain.Lead
}

func (m *mockLeadRepoForApptEmail) FindByID(id int64) (*domain.Lead, error) {
	if l, ok := m.leads[id]; ok {
		cp := *l
		return &cp, nil
	}
	return nil, nil
}

func (m *mockLeadRepoForApptEmail) Create(lead *domain.Lead) error {
	if m.leads == nil {
		m.leads = make(map[int64]*domain.Lead)
	}
	if lead.LeadID == 0 {
		lead.LeadID = int64(len(m.leads) + 1)
	}
	cp := *lead
	m.leads[lead.LeadID] = &cp
	return nil
}

func (m *mockLeadRepoForApptEmail) Update(lead *domain.Lead) error {
	cp := *lead
	m.leads[lead.LeadID] = &cp
	return nil
}

func (m *mockLeadRepoForApptEmail) FindLeadStatusNameByID(id int8) (string, error) {
	return "Appointment Scheduled", nil
}

func (m *mockLeadRepoForApptEmail) UpdateStatusForIDs(leadIDs []int64, statusID int8, lastUpdatedBy int64, labID *int64, appointmentAt *time.Time) (int64, error) {
	return int64(len(leadIDs)), nil
}

type mockLeadHistoryRepoForApptEmail struct {
	repository.LeadHistoryRepository
}

func (m *mockLeadHistoryRepoForApptEmail) LogAction(h *domain.LeadHistory) error { return nil }
func (m *mockLeadHistoryRepoForApptEmail) BulkLogActions(hs []domain.LeadHistory) error {
	return nil
}

type mockPackageRepoForApptEmail struct {
	repository.PackageRepository
	packages map[int64]*domain.Package
	tests    map[int64][]string
}

func (m *mockPackageRepoForApptEmail) FindByID(id int64) (*domain.Package, error) {
	if p, ok := m.packages[id]; ok {
		return p, nil
	}
	return nil, nil
}

func (m *mockPackageRepoForApptEmail) FindActiveTestNamesByPackageIDs(packageIDs []int64) (map[int64][]string, error) {
	out := make(map[int64][]string)
	for _, id := range packageIDs {
		if t, ok := m.tests[id]; ok {
			out[id] = t
		}
	}
	return out, nil
}

type mockLabRepoForApptEmail struct {
	repository.LabRepository
	labs map[int64]*domain.Lab
}

func (m *mockLabRepoForApptEmail) FindByID(id int64) (*domain.Lab, error) {
	if l, ok := m.labs[id]; ok {
		return l, nil
	}
	return nil, nil
}

func strPtr(s string) *string { return &s }

func int64Ptr(v int64) *int64 { return &v }

func newTestLeadServiceForApptEmail(leadRepo *mockLeadRepoForApptEmail, pkgRepo *mockPackageRepoForApptEmail, emailSink *fakeEmailEnqueuer) *leadService {
	histRepo := &mockLeadHistoryRepoForApptEmail{}
	uow := &mockLeadUowForUpload{leadRepo: leadRepo, historyRepo: histRepo}
	return &leadService{
		repo:        leadRepo,
		uow:         uow,
		packageRepo: pkgRepo,
		emails:      emailSink,
		emailCfg: config.OutboundEmailConfig{
			FromAddress:  "noreply@medlyfehealth.com",
			CCAddress:    "ops@medlyfehealth.com",
			BCCAddress:   "audit@medlyfehealth.com",
			SupportPhone: "9082040325",
			SupportEmail: "Operation.team@medlyfehealth.com",
			LogoURL:      "https://medlyfehealth.com/logo.png",
		},
	}
}

func TestUpdateLead_AppointmentEmail_ScheduleRescheduleAndUnchanged(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })

	for _, schema := range []string{"MedLyfeDB", "MedLyfe"} {
		t.Run(schema, func(t *testing.T) {
			persistencemodels.SetSchema(schema)

			leadRepo := &mockLeadRepoForApptEmail{
				leads: map[int64]*domain.Lead{
					10: {
						LeadID:         10,
						ClientID:       1,
						PatientName:    "Asha Nair",
						ContactNumber:  "9876543210",
						Emailid:        "asha.nair@example.com",
						PackageID:      100,
						PackageName:    "Old Package",
						CollectionType: domain.LeadCollectionHome,
						LeadStatusID:   1,
						AppointmentAt:  nil, // LabID is intentionally nil too
					},
				},
			}
			pkgRepo := &mockPackageRepoForApptEmail{
				packages: map[int64]*domain.Package{
					100: {PackageID: 100, PackageName: "Pre-Employment Basic"},
					200: {PackageID: 200, PackageName: "Executive Health Package"},
				},
				tests: map[int64][]string{
					100: {"CBC", "Urine Routine"},
					200: {"CBC", "Lipid Profile", "Liver Function Test"},
				},
			}
			emailSink := &fakeEmailEnqueuer{}
			svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)

			// 1. Initial appointment scheduling (no LabID required for email)
			firstAppt := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Minute)
			_, err := svc.UpdateLead(10, &dto.LeadUpdateRequest{AppointmentAt: &firstAppt}, 42)
			if err != nil {
				t.Fatalf("initial schedule UpdateLead failed: %v", err)
			}
			if len(emailSink.queued) != 1 {
				t.Fatalf("expected 1 queued email on initial schedule, got %d", len(emailSink.queued))
			}
			firstEmail := emailSink.queued[0]
			wantDate := firstAppt.Format("02-01-2006")
			wantTime := firstAppt.Format("03:04 PM")
			if firstEmail.ToAddress != "asha.nair@example.com" {
				t.Errorf("ToAddress = %q, want asha.nair@example.com", firstEmail.ToAddress)
			}
			if firstEmail.EmailType != emailTypeAppointmentScheduled {
				t.Errorf("EmailType = %q, want %q", firstEmail.EmailType, emailTypeAppointmentScheduled)
			}
			if firstEmail.CreatedBy != 42 {
				t.Errorf("CreatedBy = %d, want 42", firstEmail.CreatedBy)
			}
			wantSubject := "Appointment Confirmation – Pre-Employment Basic | " + wantDate
			if firstEmail.Subject != wantSubject {
				t.Errorf("Subject = %q, want %q", firstEmail.Subject, wantSubject)
			}
			for _, want := range []string{"Asha Nair", wantDate, wantTime, "Pre-Employment Basic", "CBC", "Urine Routine", "9082040325", "Operation.team@medlyfehealth.com"} {
				if !strings.Contains(firstEmail.BodyContent, want) {
					t.Errorf("email body missing %q", want)
				}
			}

			// 2. Saving with the SAME AppointmentAt must NOT queue a duplicate email
			sameAppt := firstAppt
			_, err = svc.UpdateLead(10, &dto.LeadUpdateRequest{AppointmentAt: &sameAppt}, 42)
			if err != nil {
				t.Fatalf("unchanged UpdateLead failed: %v", err)
			}
			if len(emailSink.queued) != 1 {
				t.Fatalf("expected still 1 queued email when AppointmentAt unchanged, got %d", len(emailSink.queued))
			}

			// 3. Updating another field without AppointmentAt must NOT queue an email
			newAddr := "New Address"
			_, err = svc.UpdateLead(10, &dto.LeadUpdateRequest{Address: &newAddr}, 42)
			if err != nil {
				t.Fatalf("address-only UpdateLead failed: %v", err)
			}
			if len(emailSink.queued) != 1 {
				t.Fatalf("expected still 1 queued email when AppointmentAt omitted, got %d", len(emailSink.queued))
			}

			// 4. Rescheduling AppointmentAt + changing PackageID must queue a new email with the NEW package and tests
			rescheduledAppt := firstAppt.Add(24 * time.Hour)
			newPkgID := 200
			_, err = svc.UpdateLead(10, &dto.LeadUpdateRequest{
				AppointmentAt: &rescheduledAppt,
				PackageID:     &newPkgID,
			}, 99)
			if err != nil {
				t.Fatalf("reschedule UpdateLead failed: %v", err)
			}
			if len(emailSink.queued) != 2 {
				t.Fatalf("expected 2 queued emails after reschedule, got %d", len(emailSink.queued))
			}
			secondEmail := emailSink.queued[1]
			wantReschedDate := rescheduledAppt.Format("02-01-2006")
			wantReschedSubject := "Appointment Confirmation – Executive Health Package | " + wantReschedDate
			if secondEmail.Subject != wantReschedSubject {
				t.Errorf("reschedule Subject = %q, want %q", secondEmail.Subject, wantReschedSubject)
			}
			if secondEmail.CreatedBy != 99 {
				t.Errorf("reschedule CreatedBy = %d, want 99", secondEmail.CreatedBy)
			}
			for _, want := range []string{"Executive Health Package", "Lipid Profile", "Liver Function Test", wantReschedDate} {
				if !strings.Contains(secondEmail.BodyContent, want) {
					t.Errorf("reschedule email body missing %q", want)
				}
			}
		})
	}
}

func TestUpdateLead_SkipsAppointmentEmail_NonMedLyfeSchema(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })
	persistencemodels.SetSchema("MediAdmin")

	leadRepo := &mockLeadRepoForApptEmail{
		leads: map[int64]*domain.Lead{
			10: {
				LeadID:         10,
				PatientName:    "Asha Nair",
				Emailid:        "asha.nair@example.com",
				PackageID:      100,
				CollectionType: domain.LeadCollectionCenter,
				LeadStatusID:   1,
			},
		},
	}
	pkgRepo := &mockPackageRepoForApptEmail{
		packages: map[int64]*domain.Package{100: {PackageID: 100, PackageName: "Basic"}},
	}
	emailSink := &fakeEmailEnqueuer{}
	svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)

	appt := time.Now().UTC().Add(24 * time.Hour)
	if _, err := svc.UpdateLead(10, &dto.LeadUpdateRequest{AppointmentAt: &appt}, 1); err != nil {
		t.Fatalf("UpdateLead failed: %v", err)
	}
	if len(emailSink.queued) != 0 {
		t.Fatalf("expected 0 queued emails on MediAdmin schema, got %d", len(emailSink.queued))
	}
}

func TestUpdateLead_SkipsAppointmentEmail_InvalidCandidateEmail(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })
	persistencemodels.SetSchema("MedLyfeDB")

	invalidEmails := []string{"", "   ", "-", "NA", "not-an-email", "a@b\r\nBcc:evil@example.com"}
	for _, badEmail := range invalidEmails {
		leadRepo := &mockLeadRepoForApptEmail{
			leads: map[int64]*domain.Lead{
				10: {
					LeadID:         10,
					PatientName:    "Asha Nair",
					Emailid:        badEmail,
					PackageID:      100,
					CollectionType: domain.LeadCollectionCenter,
					LeadStatusID:   1,
				},
			},
		}
		pkgRepo := &mockPackageRepoForApptEmail{
			packages: map[int64]*domain.Package{100: {PackageID: 100, PackageName: "Basic"}},
		}
		emailSink := &fakeEmailEnqueuer{}
		svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)

		appt := time.Now().UTC().Add(24 * time.Hour)
		if _, err := svc.UpdateLead(10, &dto.LeadUpdateRequest{AppointmentAt: &appt}, 1); err != nil {
			t.Fatalf("UpdateLead for email %q failed: %v", badEmail, err)
		}
		if len(emailSink.queued) != 0 {
			t.Errorf("expected 0 queued emails for invalid candidate email %q, got %d", badEmail, len(emailSink.queued))
		}
	}
}

func TestBulkUpdateLeadStatus_QueuesAppointmentEmail_MedLyfeDB(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })
	persistencemodels.SetSchema("MedLyfeDB")

	newAppt := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Minute)
	oldAppt := timeutil.StoredFromTime(newAppt.Add(-24 * time.Hour))
	sameAppt := timeutil.StoredFromTime(newAppt)

	leadRepo := &mockLeadRepoForApptEmail{
		leads: map[int64]*domain.Lead{
			1: {LeadID: 1, PatientName: "First Candidate", Emailid: "first@example.com", PackageID: 100, CollectionType: domain.LeadCollectionCenter, AppointmentAt: nil},
			2: {LeadID: 2, PatientName: "Rescheduled Candidate", Emailid: "second@example.com", PackageID: 100, CollectionType: domain.LeadCollectionCenter, AppointmentAt: &oldAppt},
			3: {LeadID: 3, PatientName: "Unchanged Candidate", Emailid: "third@example.com", PackageID: 100, CollectionType: domain.LeadCollectionCenter, AppointmentAt: &sameAppt},
		},
	}
	pkgRepo := &mockPackageRepoForApptEmail{
		packages: map[int64]*domain.Package{100: {PackageID: 100, PackageName: "Annual Checkup"}},
		tests:    map[int64][]string{100: {"CBC", "ECG"}},
	}
	emailSink := &fakeEmailEnqueuer{}
	svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)

	_, err := svc.BulkUpdateLeadStatus([]int64{1, 2, 3}, 4, 7, nil, &newAppt)
	if err != nil {
		t.Fatalf("BulkUpdateLeadStatus failed: %v", err)
	}
	if len(emailSink.queued) != 2 {
		t.Fatalf("expected 2 queued emails (initial + rescheduled, skipping unchanged), got %d", len(emailSink.queued))
	}
	if emailSink.queued[0].ToAddress != "first@example.com" || emailSink.queued[1].ToAddress != "second@example.com" {
		t.Errorf("unexpected recipients: %q, %q", emailSink.queued[0].ToAddress, emailSink.queued[1].ToAddress)
	}
	if emailSink.queued[0].CreatedBy != 7 || emailSink.queued[1].CreatedBy != 7 {
		t.Errorf("expected CreatedBy=7 on bulk queued emails")
	}
}

func TestCreateLead_QueuesAppointmentEmailOnlyWhenAppointmentAtProvided(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })
	persistencemodels.SetSchema("MedLyfeDB")

	leadRepo := &mockLeadRepoForApptEmail{}
	pkgRepo := &mockPackageRepoForApptEmail{
		packages: map[int64]*domain.Package{100: {PackageID: 100, PackageName: "Wellness Plus"}},
		tests:    map[int64][]string{100: {"CBC"}},
	}
	emailSink := &fakeEmailEnqueuer{}
	svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)

	// Without AppointmentAt -> no email
	if err := svc.CreateLead(&domain.Lead{
		ClientID:       1,
		PatientName:    "No Appt",
		ContactNumber:  "9876543210",
		Emailid:        "noappt@example.com",
		PackageID:      100,
		CollectionType: domain.LeadCollectionCenter,
	}, 5); err != nil {
		t.Fatalf("CreateLead without AppointmentAt failed: %v", err)
	}
	if len(emailSink.queued) != 0 {
		t.Fatalf("expected 0 queued emails when AppointmentAt is nil, got %d", len(emailSink.queued))
	}

	// With AppointmentAt -> email queued
	appt := timeutil.StoredFromTime(time.Now().UTC().Add(48 * time.Hour))
	if err := svc.CreateLead(&domain.Lead{
		ClientID:       1,
		PatientName:    "With Appt",
		ContactNumber:  "9876543211",
		Emailid:        "withappt@example.com",
		PackageID:      100,
		CollectionType: domain.LeadCollectionCenter,
		AppointmentAt:  &appt,
	}, 5); err != nil {
		t.Fatalf("CreateLead with AppointmentAt failed: %v", err)
	}
	if len(emailSink.queued) != 1 {
		t.Fatalf("expected 1 queued email when AppointmentAt is set on CreateLead, got %d", len(emailSink.queued))
	}
	if emailSink.queued[0].ToAddress != "withappt@example.com" {
		t.Errorf("ToAddress = %q, want withappt@example.com", emailSink.queued[0].ToAddress)
	}
}

func TestIsAppointmentTodayIST_Boundaries(t *testing.T) {
	ist := timeutil.ISTLocation()
	// Server clock in UTC is 2026-12-02 20:50 UTC -> 2026-12-03 02:20 IST (already Dec 3 in IST).
	nowUTC := time.Date(2026, 12, 2, 20, 50, 0, 0, time.UTC)

	cases := []struct {
		name string
		appt time.Time
		want bool
	}{
		{
			name: "same day IST stored as UTC wall-clock morning",
			appt: time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC),
			want: true,
		},
		{
			name: "same day IST stored as UTC wall-clock evening (must not roll over to next day)",
			appt: time.Date(2026, 12, 3, 19, 30, 0, 0, time.UTC),
			want: true,
		},
		{
			name: "same day explicit IST offset",
			appt: time.Date(2026, 12, 3, 14, 0, 0, 0, ist),
			want: true,
		},
		{
			name: "yesterday IST even though UTC calendar day is still Dec 2",
			appt: time.Date(2026, 12, 2, 23, 59, 0, 0, time.UTC),
			want: false,
		},
		{
			name: "future date tomorrow UTC wall-clock",
			appt: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC),
			want: false,
		},
		{
			name: "future date tomorrow explicit IST offset",
			appt: time.Date(2026, 12, 4, 9, 0, 0, 0, ist),
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := timeutil.StoredFromTime(tc.appt)
			if got := isAppointmentTodayIST(&st, nowUTC); got != tc.want {
				t.Errorf("isAppointmentTodayIST(%v, %v) = %v, want %v", tc.appt, nowUTC, got, tc.want)
			}
		})
	}
}

func TestUpdateLead_LabSameDayAppointmentEmail_MedLyfeDB(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })
	persistencemodels.SetSchema("MedLyfeDB")

	nowIST := time.Now().In(timeutil.ISTLocation())
	todayAppt := time.Date(nowIST.Year(), nowIST.Month(), nowIST.Day(), 15, 30, 0, 0, time.UTC)
	tomorrowAppt := todayAppt.AddDate(0, 0, 1)

	leadRepo := &mockLeadRepoForApptEmail{
		leads: map[int64]*domain.Lead{
			11: {
				LeadID:         11,
				ClientID:       1,
				PatientName:    "Vikram Mehta",
				ContactNumber:  "9876543210",
				Emailid:        "vikram@example.com",
				PackageID:      100,
				CollectionType: domain.LeadCollectionCamp, // avoids time-of-day past validation flakiness
				LeadStatusID:   1,
				LabID:          int64Ptr(50),
			},
			12: {
				LeadID:         12,
				ClientID:       1,
				PatientName:    "Neha Gupta",
				ContactNumber:  "9876543211",
				Emailid:        "neha@example.com",
				PackageID:      100,
				CollectionType: domain.LeadCollectionCamp,
				LeadStatusID:   1,
				LabID:          nil, // lab assigned in a second step
			},
		},
	}
	pkgRepo := &mockPackageRepoForApptEmail{
		packages: map[int64]*domain.Package{
			100: {PackageID: 100, PackageName: "Comprehensive Wellness"},
		},
		tests: map[int64][]string{
			100: {"CBC", "Thyroid Profile"},
		},
	}
	labRepo := &mockLabRepoForApptEmail{
		labs: map[int64]*domain.Lab{
			50: {
				LabID:                 50,
				LabName:               "MedLyfe Diagnostics Hub",
				ContactPerson1EmailID: strPtr("lab.primary@diagnostics.com"),
				MapLocationURL:        strPtr("https://maps.google.com/?q=19.0760,72.8777"),
			},
			51: {
				LabID:                 51,
				LabName:               "Lab With Unsafe Link",
				ContactPerson1EmailID: strPtr("lab51@diagnostics.com"),
				MapLocationURL:        strPtr("javascript:alert(1)"),
			},
		},
	}
	emailSink := &fakeEmailEnqueuer{}
	svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)
	svc.labRepo = labRepo

	// 1. Scheduling for TODAY (IST) with Lab assigned queues BOTH patient email AND lab same-day email
	if _, err := svc.UpdateLead(11, &dto.LeadUpdateRequest{AppointmentAt: &todayAppt}, 88); err != nil {
		t.Fatalf("same-day UpdateLead failed: %v", err)
	}
	if len(emailSink.queued) != 2 {
		t.Fatalf("expected 2 queued emails (patient + lab same-day), got %d", len(emailSink.queued))
	}
	if emailSink.queued[0].EmailType != emailTypeAppointmentScheduled {
		t.Errorf("first email type = %q, want %q", emailSink.queued[0].EmailType, emailTypeAppointmentScheduled)
	}
	labEmail := emailSink.queued[1]
	if labEmail.EmailType != emailTypeLabAppointmentToday {
		t.Errorf("lab email type = %q, want %q", labEmail.EmailType, emailTypeLabAppointmentToday)
	}
	if labEmail.ToAddress != "lab.primary@diagnostics.com" {
		t.Errorf("lab ToAddress = %q, want lab.primary@diagnostics.com", labEmail.ToAddress)
	}
	if labEmail.Subject != "Appointment Scheduled for Sample Collection – Vikram Mehta" {
		t.Errorf("lab Subject = %q", labEmail.Subject)
	}
	if labEmail.CreatedBy != 88 {
		t.Errorf("lab CreatedBy = %d, want 88", labEmail.CreatedBy)
	}
	for _, want := range []string{
		"Dear <strong>Team</strong>,",
		"Vikram Mehta",
		todayAppt.Format("02-01-2006"),
		todayAppt.Format("03:04 PM"),
		"https://maps.google.com/?q=19.0760,72.8777",
		"Comprehensive Wellness",
		"CBC",
		"Thyroid Profile",
		"9082040325",
		"Operation.team@medlyfehealth.com",
	} {
		if !strings.Contains(labEmail.BodyContent, want) {
			t.Errorf("lab email body missing %q", want)
		}
	}

	// 2. Rescheduling to TOMORROW (IST) queues ONLY patient email, NOT lab same-day email
	emailSink.queued = nil
	if _, err := svc.UpdateLead(11, &dto.LeadUpdateRequest{AppointmentAt: &tomorrowAppt}, 88); err != nil {
		t.Fatalf("future-date UpdateLead failed: %v", err)
	}
	if len(emailSink.queued) != 1 || emailSink.queued[0].EmailType != emailTypeAppointmentScheduled {
		t.Fatalf("expected only patient email for future date, got %d emails", len(emailSink.queued))
	}

	// 3. Lead 12: first set today's appointment without LabID -> patient email only;
	//    then assign LabID=51 (without changing AppointmentAt) -> lab same-day email only, and unsafe MapLocationURL stripped.
	emailSink.queued = nil
	if _, err := svc.UpdateLead(12, &dto.LeadUpdateRequest{AppointmentAt: &todayAppt}, 12); err != nil {
		t.Fatalf("lead 12 set today appt failed: %v", err)
	}
	if len(emailSink.queued) != 1 || emailSink.queued[0].EmailType != emailTypeAppointmentScheduled {
		t.Fatalf("expected only patient email before lab assigned, got %d", len(emailSink.queued))
	}
	emailSink.queued = nil
	if _, err := svc.UpdateLead(12, &dto.LeadUpdateRequest{LabID: int64Ptr(51)}, 12); err != nil {
		t.Fatalf("lead 12 assign lab failed: %v", err)
	}
	if len(emailSink.queued) != 1 || emailSink.queued[0].EmailType != emailTypeLabAppointmentToday {
		t.Fatalf("expected only lab same-day email when lab assigned to today's lead, got %d", len(emailSink.queued))
	}
	if strings.Contains(emailSink.queued[0].BodyContent, "javascript:") {
		t.Error("unsafe javascript: MapLocationURL must be stripped")
	}

	// 4. Updating unrelated field on Lead 12 (already has today's appt + lab 51) must NOT re-queue
	emailSink.queued = nil
	newAddr := "Updated Street"
	if _, err := svc.UpdateLead(12, &dto.LeadUpdateRequest{Address: &newAddr}, 12); err != nil {
		t.Fatalf("lead 12 address update failed: %v", err)
	}
	if len(emailSink.queued) != 0 {
		t.Fatalf("expected 0 emails on unrelated field update, got %d", len(emailSink.queued))
	}
}

func TestBulkUpdateLeadStatus_LabSameDayAppointmentEmail_MedLyfeDB(t *testing.T) {
	prevSchema := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prevSchema) })
	persistencemodels.SetSchema("MedLyfeDB")

	nowIST := time.Now().In(timeutil.ISTLocation())
	todayAppt := time.Date(nowIST.Year(), nowIST.Month(), nowIST.Day(), 16, 0, 0, 0, time.UTC)
	tomorrowAppt := todayAppt.AddDate(0, 0, 1)
	todayStored := timeutil.StoredFromTime(todayAppt)

	leadRepo := &mockLeadRepoForApptEmail{
		leads: map[int64]*domain.Lead{
			1: {LeadID: 1, PatientName: "Same Day Bulk", Emailid: "p1@example.com", PackageID: 100, CollectionType: domain.LeadCollectionCamp, LabID: int64Ptr(50)},
			2: {LeadID: 2, PatientName: "Already Today No Lab", Emailid: "p2@example.com", PackageID: 100, CollectionType: domain.LeadCollectionCamp, AppointmentAt: &todayStored, LabID: nil},
		},
	}
	pkgRepo := &mockPackageRepoForApptEmail{
		packages: map[int64]*domain.Package{100: {PackageID: 100, PackageName: "Annual Checkup"}},
		tests:    map[int64][]string{100: {"CBC"}},
	}
	labRepo := &mockLabRepoForApptEmail{
		labs: map[int64]*domain.Lab{
			50: {LabID: 50, LabName: "Central Lab", ContactPerson1EmailID: strPtr("central.lab@example.com")},
		},
	}
	emailSink := &fakeEmailEnqueuer{}
	svc := newTestLeadServiceForApptEmail(leadRepo, pkgRepo, emailSink)
	svc.labRepo = labRepo

	// Bulk schedule lead 1 for TODAY -> patient + lab same-day email
	if _, err := svc.BulkUpdateLeadStatus([]int64{1}, 4, 7, nil, &todayAppt); err != nil {
		t.Fatalf("bulk same-day failed: %v", err)
	}
	if len(emailSink.queued) != 2 {
		t.Fatalf("expected 2 emails (patient + lab) for bulk same-day, got %d", len(emailSink.queued))
	}
	if emailSink.queued[1].EmailType != emailTypeLabAppointmentToday || emailSink.queued[1].ToAddress != "central.lab@example.com" {
		t.Errorf("unexpected lab email: type=%q to=%q", emailSink.queued[1].EmailType, emailSink.queued[1].ToAddress)
	}

	// Bulk assign LabID=50 ONLY (no appointmentAt) to lead 2 which already has today's appointment -> lab same-day email only
	emailSink.queued = nil
	if _, err := svc.BulkUpdateLeadStatus([]int64{2}, 4, 7, int64Ptr(50), nil); err != nil {
		t.Fatalf("bulk lab-only failed: %v", err)
	}
	if len(emailSink.queued) != 1 || emailSink.queued[0].EmailType != emailTypeLabAppointmentToday {
		t.Fatalf("expected 1 lab same-day email on lab-only bulk assign, got %d", len(emailSink.queued))
	}

	// Bulk schedule lead 1 for TOMORROW -> patient email only (no lab same-day email)
	emailSink.queued = nil
	if _, err := svc.BulkUpdateLeadStatus([]int64{1}, 4, 7, nil, &tomorrowAppt); err != nil {
		t.Fatalf("bulk tomorrow failed: %v", err)
	}
	if len(emailSink.queued) != 1 || emailSink.queued[0].EmailType != emailTypeAppointmentScheduled {
		t.Fatalf("expected only patient email for tomorrow bulk schedule, got %d", len(emailSink.queued))
	}
}
