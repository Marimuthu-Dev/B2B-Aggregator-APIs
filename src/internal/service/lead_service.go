package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"strconv"
	"strings"
	"time"

	"b2b-diagnostic-aggregator/apis/internal/apperrors"
	"b2b-diagnostic-aggregator/apis/internal/config"
	"b2b-diagnostic-aggregator/apis/internal/domain"
	"b2b-diagnostic-aggregator/apis/internal/dto"
	persistencemodels "b2b-diagnostic-aggregator/apis/internal/persistence/models"
	"b2b-diagnostic-aggregator/apis/internal/repository"
	"b2b-diagnostic-aggregator/apis/internal/timeutil"
	"b2b-diagnostic-aggregator/apis/internal/utility"
	"b2b-diagnostic-aggregator/apis/pkg/utils"
	"os"

	"gorm.io/gorm"
)

type LeadService interface {
	ListLeads(filter repository.LeadListFilter) ([]domain.Lead, int64, error)
	GetLeadByID(id int64) (*domain.LeadDetail, error)
	CreateLead(l *domain.Lead, createdBy int64) error
	UpdateLead(id int64, update *dto.LeadUpdateRequest, lastUpdatedBy int64) (*domain.Lead, error)
	DeleteLead(id int64, actorID int64) error
	BulkUpdateLeadStatus(leadIDs []int64, statusID int8, lastUpdatedBy int64, labID *int64, appointmentAt *time.Time) (int64, error)
	BulkImportFromCSV(csvContent []byte, clientID int64, packageID int, storeMasterID *int64, createdBy int64) (int, error)
	// UploadBloodTestReport validates a PDF, uploads to blob storage, then updates lead + history in one DB transaction.
	// When the lead is already in Report Uploaded status (or already had a report), the report is overwritten.
	UploadBloodTestReport(ctx context.Context, leadID int64, uploadedBy int64, fh *multipart.FileHeader) (reportURL string, overwritten bool, err error)
	// GetLeadReportDownloadURL returns a time-limited SAS URL for the lead's stored ReportURL blob.
	// Requires LeadStatusID >= LeadStatusIDReportUploaded (8) for all callers. For client JWTs (userType 2) with
	// LeadStatusID < LeadStatusIDClientDownloadNoFitGate (10): FIT may download; ON HOLD (IsFit=0) only if
	// IsReportDownloadable; UNFIT (IsFit=2) cannot download via IsReportDownloadable. At status >= 10, clients skip those checks.
	// jwtUserID scopes client (2) and lab (3) users to their own leads; employees ignore this value.
	GetLeadReportDownloadURL(ctx context.Context, leadID int64, jwtUserType int, jwtUserID int64) (downloadURL string, expiresAt time.Time, err error)
	// ApproveLeadReport sets tri-state IsFit, download flag, and approval remarks (see domain.LeadFit*).
	ApproveLeadReport(leadID int64, req *dto.ApproveLeadRequest, userID int64) error
}

type leadService struct {
	repo                 repository.LeadRepository
	uow                  repository.LeadUnitOfWork
	clientRepo           repository.ClientRepository
	packageRepo          repository.PackageRepository
	labRepo              repository.LabRepository
	storeRepo            repository.StoreRepository
	blobs                BlobService
	whatsappRepo         *repository.WhatsAppRepository
	whatsappTemplateRepo *repository.WhatsAppTemplateRepository
	emails               emailEnqueuer
	emailCfg             config.OutboundEmailConfig
	nowFunc              func() time.Time
}

func NewLeadService(repo repository.LeadRepository, uow repository.LeadUnitOfWork, clientRepo repository.ClientRepository, packageRepo repository.PackageRepository, labRepo repository.LabRepository, storeRepo repository.StoreRepository, blobs BlobService, whatsappRepo *repository.WhatsAppRepository, whatsappTemplateRepo *repository.WhatsAppTemplateRepository, emails *repository.EmailOutboxRepository, emailCfg config.OutboundEmailConfig) LeadService {
	var emailSink emailEnqueuer
	if emails != nil {
		emailSink = emails
	}
	return &leadService{
		repo:                 repo,
		uow:                  uow,
		clientRepo:           clientRepo,
		packageRepo:          packageRepo,
		labRepo:              labRepo,
		storeRepo:            storeRepo,
		blobs:                blobs,
		whatsappRepo:         whatsappRepo,
		whatsappTemplateRepo: whatsappTemplateRepo,
		emails:               emailSink,
		emailCfg:             emailCfg,
	}
}

func (s *leadService) ListLeads(filter repository.LeadListFilter) ([]domain.Lead, int64, error) {
	leads, total, err := s.repo.List(filter)
	if err != nil {
		return nil, 0, err
	}
	if len(leads) > 0 {
		pkgIDsMap := make(map[int64]bool)
		for _, l := range leads {
			if l.PackageID > 0 {
				pkgIDsMap[int64(l.PackageID)] = true
			}
		}
		var testsMap map[int64][]string
		if len(pkgIDsMap) > 0 {
			pkgIDs := make([]int64, 0, len(pkgIDsMap))
			for pid := range pkgIDsMap {
				pkgIDs = append(pkgIDs, pid)
			}
			testsMap, _ = s.packageRepo.FindActiveTestNamesByPackageIDs(pkgIDs)
		}
		for i := range leads {
			if testsMap != nil {
				if t, ok := testsMap[int64(leads[i].PackageID)]; ok && t != nil {
					leads[i].Tests = t
					continue
				}
			}
			leads[i].Tests = []string{}
		}
	}
	return leads, total, nil
}

func (s *leadService) GetLeadByID(id int64) (*domain.LeadDetail, error) {
	lead, err := s.repo.FindByID(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.NewNotFound("Lead not found", err)
	}
	if err != nil {
		return nil, err
	}
	detail := &domain.LeadDetail{Lead: *lead}
	if lead.ClientID != 0 && detail.ClientName == "" {
		if client, _ := s.clientRepo.FindByID(lead.ClientID); client != nil {
			detail.ClientName = client.ClientName
		}
	}
	if lead.PackageID != 0 {
		if detail.PackageName == "" {
			if pkg, _ := s.packageRepo.FindByID(int64(lead.PackageID)); pkg != nil {
				detail.PackageName = pkg.PackageName
			}
		}
		if testsMap, _ := s.packageRepo.FindActiveTestNamesByPackageIDs([]int64{int64(lead.PackageID)}); testsMap != nil {
			if t, ok := testsMap[int64(lead.PackageID)]; ok && t != nil {
				detail.Tests = t
			}
		}
	}
	if detail.Tests == nil {
		detail.Tests = []string{}
	}
	if lead.LabID != nil && *lead.LabID != 0 && detail.LabName == "" {
		if lab, err := s.labRepo.FindByID(*lead.LabID); err == nil && lab != nil {
			detail.LabName = lab.LabName
		}
	}
	return detail, nil
}

func (s *leadService) CreateLead(l *domain.Lead, createdBy int64) error {
	now := time.Now()
	l.CreatedBy = createdBy
	l.CreatedOn = timeutil.FromTime(now)
	l.LastUpdatedBy = createdBy
	l.LastUpdatedOn = timeutil.FromTime(now)
	// IsFit omitted → persisted NULL until report approval; create payload does not send approval fields.
	l.IsReportDownloadable = false
	l.IsFitCertificateTobeGenerated = false
	l.PatientID = s.GeneratePatientID(l.PatientName, l.ContactNumber)
	if l.LeadStatusID == 0 {
		l.LeadStatusID = domain.LeadStatusIDDefault
	}
	ct, err := domain.ParseLeadCollectionType(l.CollectionType)
	if err != nil {
		return apperrors.NewBadRequest(err.Error(), err)
	}
	l.CollectionType = ct
	l.EmpID = strings.TrimSpace(l.EmpID)
	if err := domain.ValidateLeadEmpID(l.EmpID); err != nil {
		return apperrors.NewBadRequest(err.Error(), err)
	}
	l.StoreID = strings.TrimSpace(l.StoreID)
	if err := domain.ValidateLeadStoreID(l.StoreID); err != nil {
		return apperrors.NewBadRequest(err.Error(), err)
	}
	if !persistencemodels.HasLeadStoreMasterIDColumn() {
		l.StoreMasterID = nil
	} else if err := s.validateLeadStoreMasterID(l.ClientID, l.StoreMasterID); err != nil {
		return err
	}
	if !persistencemodels.HasLeadEmploymentTypeIDColumn() {
		l.EmploymentTypeID = nil
	}
	if !persistencemodels.HasLeadRequestedAppointmentAtColumn() {
		l.RequestedAppointmentAt = nil
	}

	if l.LeadStatusID > 5 && l.LabID == nil {
		return apperrors.NewBadRequest("Lab is not assigned, so it may not be able to update..!", nil)
	}

	err = s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
		if err := leadRepo.Create(l); err != nil {
			return err
		}

		statusName, err := leadRepo.FindLeadStatusNameByID(l.LeadStatusID)
		if err != nil {
			return err
		}

		history := &domain.LeadHistory{
			LeadID:    l.LeadID,
			Action:    statusName,
			CreatedBy: createdBy,
		}

		if err := historyRepo.LogAction(history); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return err
	}
	if l.AppointmentAt != nil && !l.AppointmentAt.IsZero() {
		ctx := context.Background()
		s.queueAppointmentScheduledEmail(ctx, l)
		s.queueLabSameDayAppointmentEmail(ctx, l)
	}
	return nil
}

func (s *leadService) UpdateLead(id int64, update *dto.LeadUpdateRequest, lastUpdatedBy int64) (*domain.Lead, error) {
	existing, err := s.repo.FindByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.NewNotFound("Lead not found", err)
		}
		return nil, err
	}

	// Merge: only overwrite when payload field is provided (ISNULL(input, existing))
	l := *existing
	if update.ClientID != nil {
		l.ClientID = *update.ClientID
	}
	if update.PatientName != nil {
		l.PatientName = *update.PatientName
	}
	if update.Age != nil {
		l.Age = *update.Age
	}
	if update.Gender != nil {
		l.Gender = *update.Gender
	}
	if update.PackageID != nil {
		l.PackageID = *update.PackageID
	}
	if update.ContactNumber != nil {
		l.ContactNumber = *update.ContactNumber
	}
	if update.Emailid != nil {
		l.Emailid = *update.Emailid
	}
	if update.Address != nil {
		l.Address = *update.Address
	}
	if update.CityID != nil {
		l.CityID = *update.CityID
	}
	if update.StateID != nil {
		l.StateID = *update.StateID
	}
	if update.Pincode != nil {
		l.Pincode = *update.Pincode
	}
	if update.EmpID != nil {
		empID := strings.TrimSpace(*update.EmpID)
		if err := domain.ValidateLeadEmpID(empID); err != nil {
			return nil, apperrors.NewBadRequest(err.Error(), err)
		}
		l.EmpID = empID
	}
	if update.LeadStatusID != nil {
		if domain.LeadStatusIDDowngradeForbiddenForPUTLead(existing.LeadStatusID, *update.LeadStatusID) {
			return nil, apperrors.NewBadRequest(
				"This lead is already in the report workflow. LeadStatusID cannot be changed to a value below report workflow.",
				nil,
			)
		}
		if domain.LeadStatusIDForbiddenForPUTLead(*update.LeadStatusID) {
			return nil, apperrors.NewBadRequest(
				"LeadStatusID cannot be set to 8 or higher via this endpoint; use the workflow APIs for report-related statuses",
				nil,
			)
		}
		l.LeadStatusID = *update.LeadStatusID
	}
	if update.CollectionType != nil {
		ct, err := domain.ParseLeadCollectionType(*update.CollectionType)
		if err != nil {
			return nil, apperrors.NewBadRequest(err.Error(), err)
		}
		l.CollectionType = ct
	}
	if update.AppointmentAt != nil {
		appt := *update.AppointmentAt
		unchangedAppt := existing.AppointmentAt != nil && existing.AppointmentAt.Time.Unix() == appt.Unix()
		if !unchangedAppt {
			if err := validateLeadAppointmentAt(appt, l.CollectionType); err != nil {
				return nil, err
			}
		}
		at := timeutil.StoredFromTime(appt)
		l.AppointmentAt = &at
	}
	if persistencemodels.HasLeadRequestedAppointmentAtColumn() {
		if update.RequestedAppointmentAt != nil {
			rawReq := update.RequestedAppointmentAt.RawTimePtr()
			if rawReq == nil || rawReq.IsZero() {
				l.RequestedAppointmentAt = nil
			} else {
				rat := timeutil.StoredFromTime(*rawReq)
				l.RequestedAppointmentAt = &rat
			}
		}
	} else {
		l.RequestedAppointmentAt = nil
	}
	if update.LabID != nil {
		l.LabID = update.LabID
	}
	if persistencemodels.HasLeadStoreMasterIDColumn() {
		if update.StoreMasterID != nil {
			if *update.StoreMasterID <= 0 {
				l.StoreMasterID = nil
			} else {
				l.StoreMasterID = update.StoreMasterID
			}
		}
		if err := s.validateLeadStoreMasterID(l.ClientID, l.StoreMasterID); err != nil {
			return nil, err
		}
	} else {
		l.StoreMasterID = nil
	}
	if persistencemodels.HasLeadEmploymentTypeIDColumn() {
		if update.EmploymentTypeID != nil {
			if *update.EmploymentTypeID == 0 {
				l.EmploymentTypeID = nil
			} else {
				l.EmploymentTypeID = update.EmploymentTypeID
			}
		}
	} else {
		l.EmploymentTypeID = nil
	}

	l.LeadID = id
	l.LastUpdatedBy = lastUpdatedBy
	l.LastUpdatedOn = timeutil.FromTime(time.Now())
	l.PatientID = s.GeneratePatientID(l.PatientName, l.ContactNumber)

	if l.LeadStatusID > 5 && l.LabID == nil {
		return nil, apperrors.NewBadRequest("Lab is not assigned, so it may not be able to update..!", nil)
	}

	err = s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
		if err := leadRepo.Update(&l); err != nil {
			return err
		}

		statusName, err := leadRepo.FindLeadStatusNameByID(l.LeadStatusID)
		if err != nil {
			return err
		}

		history := &domain.LeadHistory{
			LeadID:    l.LeadID,
			Action:    statusName,
			CreatedBy: lastUpdatedBy,
		}

		if err := historyRepo.LogAction(history); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	
	appointmentChanged := update.AppointmentAt != nil &&
		(existing.AppointmentAt == nil || existing.AppointmentAt.Unix() != update.AppointmentAt.Unix())
	labChanged := labIDChanged(existing.LabID, l.LabID)

	if appointmentChanged {
		ctx := context.Background()
		s.queueAppointmentScheduledEmail(ctx, &l)

		// WhatsApp Notification Logic
		if l.LabID != nil {
			eventType := "lab_appointment_confirmation"
			if existing.AppointmentAt != nil {
				eventType = "appointment_rescheduled"
			}
			leadCopy := l
			labCopy := l.LabID
			go s.queueWhatsAppMessage(ctx, &leadCopy, eventType, labCopy)
		}
	}
	if (appointmentChanged || labChanged) && l.AppointmentAt != nil && l.LabID != nil {
		s.queueLabSameDayAppointmentEmail(context.Background(), &l)
	}

	return &l, nil
}

func (s *leadService) DeleteLead(id int64, actorID int64) error {
	exists, err := s.repo.ExistsByID(id)
	if err != nil {
		return err
	}
	if !exists {
		return apperrors.NewNotFound("Lead not found", gorm.ErrRecordNotFound)
	}
	return s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
		if err := leadRepo.Delete(id); err != nil {
			return err
		}

		history := &domain.LeadHistory{
			LeadID:    id,
			Action:    domain.LeadActionDelete,
			CreatedBy: actorID,
		}

		if err := historyRepo.LogAction(history); err != nil {
			return err
		}

		return nil
	})
}

const campAppointmentPastDaysAllowed = 3

func validateLeadAppointmentAt(appt time.Time, collectionType string) error {
	now := time.Now()
	if strings.EqualFold(strings.TrimSpace(collectionType), domain.LeadCollectionCamp) {
		nowIST := now.In(timeutil.ISTLocation())
		var minAllowed time.Time
		if appt.Location() == time.UTC {
			minAllowed = time.Date(nowIST.Year(), nowIST.Month(), nowIST.Day(), 0, 0, 0, 0, time.UTC).
				AddDate(0, 0, -campAppointmentPastDaysAllowed)
		} else {
			minAllowed = time.Date(nowIST.Year(), nowIST.Month(), nowIST.Day(), 0, 0, 0, 0, timeutil.ISTLocation()).
				AddDate(0, 0, -campAppointmentPastDaysAllowed)
		}
		if appt.Before(minAllowed) {
			return apperrors.NewBadRequest(
				"AppointmentAt for Camp collection type must be within the last 3 days or at/after the current time (India Standard Time)",
				nil,
			)
		}
		return nil
	}
	if appt.Before(now) {
		return apperrors.NewBadRequest(
			"AppointmentAt must be at or after the current time (India Standard Time)",
			nil,
		)
	}
	return nil
}

func (s *leadService) BulkUpdateLeadStatus(leadIDs []int64, statusID int8, lastUpdatedBy int64, labID *int64, appointmentAt *time.Time) (int64, error) {
	var existingLeads []domain.Lead
	if appointmentAt != nil || labID != nil || statusID == domain.LeadStatusIDReportReadyForDownload {
		for _, id := range leadIDs {
			if l, err := s.repo.FindByID(id); err == nil && l != nil {
				existingLeads = append(existingLeads, *l)
			}
		}
	}

	var appointmentPersist *time.Time
	if appointmentAt != nil {
		appt := *appointmentAt
		bulkCollectionType := domain.LeadCollectionCenter
		if len(existingLeads) > 0 {
			allCamp := true
			for _, l := range existingLeads {
				if !strings.EqualFold(strings.TrimSpace(l.CollectionType), domain.LeadCollectionCamp) {
					allCamp = false
					break
				}
			}
			if allCamp {
				bulkCollectionType = domain.LeadCollectionCamp
			}
		}
		if err := validateLeadAppointmentAt(appt, bulkCollectionType); err != nil {
			return 0, err
		}
		st := timeutil.StoredFromTime(appt)
		appointmentPersist = timeutil.StoredToTimePtr(&st)
	}

	var affected int64
	err := s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
		n, err := leadRepo.UpdateStatusForIDs(leadIDs, statusID, lastUpdatedBy, labID, appointmentPersist)
		if err != nil {
			return err
		}
		affected = n

		histories := make([]domain.LeadHistory, len(leadIDs))
		for i, id := range leadIDs {
			histories[i] = domain.LeadHistory{
				LeadID:    id,
				Action:    domain.LeadActionStatusUpdate,
				CreatedBy: lastUpdatedBy,
			}
		}

		if err := historyRepo.BulkLogActions(histories); err != nil {
			return err
		}

		return nil
	})
	
	if err == nil {
		ctx := context.Background()
		if statusID == domain.LeadStatusIDReportReadyForDownload {
			for _, l := range existingLeads {
				if l.LeadStatusID != domain.LeadStatusIDReportReadyForDownload {
					leadCopy := l
					leadCopy.LastUpdatedBy = lastUpdatedBy
					leadCopy.LeadStatusID = statusID
					go QueueReportReadyWhatsApp(ctx, s.whatsappRepo, s.whatsappTemplateRepo, &leadCopy)
				}
			}
		}
		if appointmentAt != nil || labID != nil {
			for _, l := range existingLeads {
				appointmentChanged := appointmentPersist != nil &&
					(l.AppointmentAt == nil || l.AppointmentAt.Unix() != appointmentPersist.Unix())
				nextLabID := l.LabID
				if labID != nil {
					nextLabID = labID
				}
				labChanged := labIDChanged(l.LabID, nextLabID)
				if !appointmentChanged && !labChanged {
					continue
				}

				updatedLead := l
				updatedLead.LastUpdatedBy = lastUpdatedBy
				updatedLead.LabID = nextLabID
				if appointmentPersist != nil {
					ap := timeutil.StoredFromTime(*appointmentPersist)
					updatedLead.AppointmentAt = &ap
				}

				if appointmentChanged {
					s.queueAppointmentScheduledEmail(ctx, &updatedLead)

					if updatedLead.LabID != nil {
						eventType := "lab_appointment_confirmation"
						if l.AppointmentAt != nil {
							eventType = "appointment_rescheduled"
						}
						leadForWA := updatedLead
						labForWA := updatedLead.LabID
						go s.queueWhatsAppMessage(ctx, &leadForWA, eventType, labForWA)
					}
				}

				if updatedLead.AppointmentAt != nil && updatedLead.LabID != nil {
					s.queueLabSameDayAppointmentEmail(ctx, &updatedLead)
				}
			}
		}
	}
	
	return affected, err
}

func (s *leadService) GeneratePatientID(patientName, contactNumber string) string {
	parts := strings.Fields(patientName)
	var initials strings.Builder
	for _, part := range parts {
		if len(part) > 0 {
			initials.WriteByte(strings.ToUpper(string(part[0]))[0])
		}
	}
	return fmt.Sprintf("%s%s", initials.String(), contactNumber)
}

func (s *leadService) BulkImportFromCSV(csvContent []byte, clientID int64, packageID int, selectedStoreMasterID *int64, createdBy int64) (int, error) {
	if len(csvContent) == 0 {
		return 0, apperrors.NewBadRequest("CSV file is required", nil)
	}
	if createdBy == 0 {
		createdBy = 1
	}
	if clientID == 0 || packageID == 0 {
		return 0, apperrors.NewBadRequest("ClientID and PackageID are required", nil)
	}

	if !persistencemodels.HasLeadStoreMasterIDColumn() {
		selectedStoreMasterID = nil
	} else if selectedStoreMasterID != nil {
		if err := s.validateLeadStoreMasterID(clientID, selectedStoreMasterID); err != nil {
			return 0, err
		}
	}

	clientRequiresStore := false
	if persistencemodels.HasLeadStoreMasterIDColumn() && selectedStoreMasterID == nil && s.storeRepo != nil {
		activeTrue := true
		if _, activeStoreCount, stErr := s.storeRepo.List(repository.StoreListFilter{
			Page:     1,
			PageSize: 1,
			ClientID: &clientID,
			IsActive: &activeTrue,
		}); stErr == nil && activeStoreCount > 0 {
			clientRequiresStore = true
		}
	}

	csvStr := strings.TrimPrefix(string(csvContent), "\uFEFF")
	reader := csv.NewReader(strings.NewReader(csvStr))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return 0, apperrors.NewBadRequest("Invalid CSV: "+err.Error(), err)
	}
	if len(rows) < 2 {
		return 0, apperrors.NewBadRequest("CSV contains no data rows", nil)
	}

	headers := rows[0]
	normHeader := func(h string) string {
		s := strings.TrimPrefix(h, "\uFEFF")
		s = strings.TrimSpace(strings.ToLower(s))
		s = strings.ReplaceAll(s, " ", "")
		s = strings.ReplaceAll(s, "_", "")
		return s
	}
	colIndex := func(name string) int {
		want := normHeader(name)
		for i, h := range headers {
			if normHeader(h) == want {
				return i
			}
		}
		return -1
	}
	at := func(row []string, name string) string {
		if i := colIndex(name); i >= 0 && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	atAny := func(row []string, names ...string) string {
		for _, n := range names {
			if i := colIndex(n); i >= 0 && i < len(row) {
				return strings.TrimSpace(row[i])
			}
		}
		return ""
	}
	hasAnyCol := func(names ...string) bool {
		for _, n := range names {
			if colIndex(n) >= 0 {
				return true
			}
		}
		return false
	}
	atInt8 := func(row []string, name string) int8 {
		s := at(row, name)
		if s == "" {
			return 0
		}
		n, _ := strconv.ParseInt(s, 10, 8)
		return int8(n)
	}
	atInt32 := func(row []string, name string) int32 {
		s := at(row, name)
		if s == "" {
			return 0
		}
		n, _ := strconv.ParseInt(s, 10, 32)
		return int32(n)
	}

	requiredCols := []string{"PatientName", "Age", "Gender", "Address", "CityID", "StateID", "Pincode"}
	for _, name := range requiredCols {
		if colIndex(name) < 0 {
			return 0, apperrors.NewBadRequest("CSV missing required column: "+name, nil)
		}
	}
	if !hasAnyCol("ContactNumber", "ContactNo", "Mobile", "MobileNumber") {
		return 0, apperrors.NewBadRequest("CSV missing required column: ContactNumber", nil)
	}
	if !hasAnyCol("Emailid", "Email") {
		return 0, apperrors.NewBadRequest("CSV missing required column: Emailid", nil)
	}

	isMedLyfe := persistencemodels.IsMedLyfeSchema()

	inserted := 0
	for rowIdx := 1; rowIdx < len(rows); rowIdx++ {
		row := rows[rowIdx]
		if len(row) == 0 {
			continue
		}
		allBlank := true
		for _, cell := range row {
			if strings.TrimSpace(cell) != "" {
				allBlank = false
				break
			}
		}
		if allBlank {
			continue
		}
		patientName := at(row, "PatientName")
		contactNumber := atAny(row, "ContactNumber", "ContactNo", "Mobile", "MobileNumber")
		if patientName == "" || contactNumber == "" {
			return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: PatientName and ContactNumber are required", rowIdx+1), nil)
		}

		leadStatusID := atInt8(row, "LeadStatusID")
		if leadStatusID == 0 {
			leadStatusID = domain.LeadStatusIDDefault
		}

		ctRaw := at(row, "CollectionType")
		if ctRaw == "" {
			ctRaw = domain.LeadCollectionCenter
		}
		collectionType, errParse := domain.ParseLeadCollectionType(ctRaw)
		if errParse != nil {
			return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: %s", rowIdx+1, errParse.Error()), errParse)
		}

		empID := atAny(row, "EmpID", "EmployeeID")
		if err := domain.ValidateLeadEmpID(empID); err != nil {
			return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: %s", rowIdx+1, err.Error()), err)
		}
		empID = strings.TrimSpace(empID)

		// StoreID column in bulk CSV applies only when schema is NOT MedLyfe / MedLyfeDB.
		var storeID string
		if !isMedLyfe {
			storeID = at(row, "StoreID")
			if err := domain.ValidateLeadStoreID(storeID); err != nil {
				return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: %s", rowIdx+1, err.Error()), err)
			}
			storeID = strings.TrimSpace(storeID)
		}

		var storeMasterID *int64
		if persistencemodels.HasLeadStoreMasterIDColumn() {
			if selectedStoreMasterID != nil {
				sid := *selectedStoreMasterID
				storeMasterID = &sid
			} else if raw := strings.TrimSpace(atAny(row, "StoreMasterID", "MasterStoreID")); raw != "" {
				id, parseErr := strconv.ParseInt(raw, 10, 64)
				if parseErr != nil || id < 1 {
					return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: StoreMasterID must be a positive integer", rowIdx+1), parseErr)
				}
				if err := s.validateLeadStoreMasterID(clientID, &id); err != nil {
					return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: %s", rowIdx+1, err.Error()), err)
				}
				storeMasterID = &id
			}
			if clientRequiresStore && storeMasterID == nil {
				return inserted, apperrors.NewBadRequest("Please select a Store for this client before uploading candidates", nil)
			}
		}

		// EmploymentType column in bulk CSV applies only when schema is MedLyfe / MedLyfeDB.
		var employmentTypeID *uint8
		if persistencemodels.HasLeadEmploymentTypeIDColumn() {
			etRaw := strings.TrimSpace(atAny(row, "EmploymentType", "EmploymentTypeID"))
			if etRaw != "" {
				switch strings.ToLower(etRaw) {
				case "new", "1":
					val := uint8(1)
					employmentTypeID = &val
				case "existing", "2":
					val := uint8(2)
					employmentTypeID = &val
				default:
					return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: Invalid EmploymentType %q (must be 'New' or 'Existing')", rowIdx+1, etRaw), nil)
				}
			}
		}

		// RequestedAppointmentAt column in bulk CSV applies only when schema is MedLyfe / MedLyfeDB.
		var requestedApptAt *timeutil.StoredTime
		if persistencemodels.HasLeadRequestedAppointmentAtColumn() {
			reqApptRaw := strings.TrimSpace(atAny(row,
				"RequestedAppointmentAt",
				"RequestedAppointmentDateTime",
				"RequestedAppointment",
				"PreferredAppointmentAt",
				"PreferredAppointmentDateTime",
				"AppointmentRequestedAt",
				"RequestedDateTime",
			))
			if reqApptRaw == "" {
				reqDatePart := strings.TrimSpace(atAny(row, "RequestedAppointmentDate", "PreferredAppointmentDate"))
				reqTimePart := strings.TrimSpace(atAny(row, "RequestedAppointmentTime", "PreferredAppointmentTime"))
				if reqDatePart != "" && reqTimePart != "" {
					reqApptRaw = reqDatePart + " " + reqTimePart
				} else if reqDatePart != "" {
					reqApptRaw = reqDatePart
				}
			}
			if reqApptRaw != "" {
				parsedReqAppt, parseReqErr := parseBulkCSVRequestedAppointmentAt(reqApptRaw)
				if parseReqErr != nil {
					return inserted, apperrors.NewBadRequest(fmt.Sprintf("Row %d: Invalid RequestedAppointmentAt %q (use YYYY-MM-DD HH:MM or DD-MM-YYYY HH:MM AM/PM)", rowIdx+1, reqApptRaw), parseReqErr)
				}
				requestedApptAt = parsedReqAppt
			}
		}

		now := time.Now()
		lead := &domain.Lead{
			ClientID:               clientID,
			PatientID:              s.GeneratePatientID(patientName, contactNumber),
			PatientName:            patientName,
			Age:                    atInt8(row, "Age"),
			Gender:                 at(row, "Gender"),
			PackageID:              int(packageID),
			ContactNumber:          contactNumber,
			Emailid:                atAny(row, "Emailid", "Email"),
			Address:                at(row, "Address"),
			CityID:                 atInt32(row, "CityID"),
			StateID:                atInt32(row, "StateID"),
			Pincode:                at(row, "Pincode"),
			EmpID:                  empID,
			StoreID:                storeID,
			StoreMasterID:          storeMasterID,
			EmploymentTypeID:       employmentTypeID,
			CollectionType:         collectionType,
			LeadStatusID:           leadStatusID,
			RequestedAppointmentAt: requestedApptAt,
			CreatedBy:              createdBy,
			CreatedOn:              timeutil.FromTime(now),
			LastUpdatedBy:          createdBy,
			LastUpdatedOn:          timeutil.FromTime(now),
		}

		err := s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
			if err := leadRepo.Create(lead); err != nil {
				return err
			}
			return historyRepo.LogAction(&domain.LeadHistory{
				LeadID:    lead.LeadID,
				Action:    domain.LeadActionCsvImport,
				CreatedBy: createdBy,
			})
		})
		if err != nil {
			return inserted, err
		}
		inserted++
	}

	return inserted, nil
}

// parseBulkCSVRequestedAppointmentAt parses a requested appointment date/time string from CSV
// and returns it wrapped as a wall-clock StoredTime (UTC location, matching AppointmentAt storage).
func parseBulkCSVRequestedAppointmentAt(raw string) (*timeutil.StoredTime, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	switch strings.ToLower(s) {
	case "-", "na", "n/a", "null", "nil", "none":
		return nil, nil
	}
	// Normalize multiple internal spaces to single space
	s = strings.Join(strings.Fields(s), " ")

	if t, err := time.Parse(time.RFC3339, s); err == nil {
		wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
		st := timeutil.StoredFromTime(wall)
		return &st, nil
	}

	layouts := []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02 03:04:05 PM",
		"2006-01-02 3:04:05 PM",
		"2006-01-02 03:04 PM",
		"2006-01-02 3:04 PM",
		"02-01-2006 15:04:05",
		"02-01-2006 15:04",
		"02-01-2006 03:04:05 PM",
		"02-01-2006 3:04:05 PM",
		"02-01-2006 03:04 PM",
		"02-01-2006 3:04 PM",
		"2-1-2006 15:04:05",
		"2-1-2006 15:04",
		"2-1-2006 03:04 PM",
		"2-1-2006 3:04 PM",
		"02/01/2006 15:04:05",
		"02/01/2006 15:04",
		"02/01/2006 03:04:05 PM",
		"02/01/2006 3:04:05 PM",
		"02/01/2006 03:04 PM",
		"02/01/2006 3:04 PM",
		"2/1/2006 15:04:05",
		"2/1/2006 15:04",
		"2/1/2006 03:04 PM",
		"2/1/2006 3:04 PM",
		"01/02/2006 15:04:05",
		"01/02/2006 15:04",
		"01/02/2006 03:04:05 PM",
		"01/02/2006 3:04:05 PM",
		"01/02/2006 03:04 PM",
		"01/02/2006 3:04 PM",
		"1/2/2006 15:04:05",
		"1/2/2006 15:04",
		"1/2/2006 03:04 PM",
		"1/2/2006 3:04 PM",
		"02-Jan-2006 15:04:05",
		"02-Jan-2006 15:04",
		"02-Jan-2006 03:04 PM",
		"02-Jan-2006 3:04 PM",
		"2-Jan-2006 15:04",
		"2-Jan-2006 3:04 PM",
		"2006-01-02",
		"02-01-2006",
		"2-1-2006",
		"02/01/2006",
		"2/1/2006",
		"02-Jan-2006",
		"2-Jan-2006",
	}

	// Normalize lowercase am/pm to uppercase AM/PM for layout matching
	sNorm := s
	lower := strings.ToLower(sNorm)
	if strings.HasSuffix(lower, " am") {
		sNorm = sNorm[:len(sNorm)-3] + " AM"
	} else if strings.HasSuffix(lower, " pm") {
		sNorm = sNorm[:len(sNorm)-3] + " PM"
	} else if strings.HasSuffix(lower, "am") && len(sNorm) > 2 {
		sNorm = strings.TrimSpace(sNorm[:len(sNorm)-2]) + " AM"
	} else if strings.HasSuffix(lower, "pm") && len(sNorm) > 2 {
		sNorm = strings.TrimSpace(sNorm[:len(sNorm)-2]) + " PM"
	}

	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, sNorm, time.UTC); err == nil {
			st := timeutil.StoredFromTime(t)
			return &st, nil
		}
	}

	return nil, fmt.Errorf("unsupported date-time format %q", raw)
}

func (s *leadService) UploadBloodTestReport(ctx context.Context, leadID int64, uploadedBy int64, fh *multipart.FileHeader) (string, bool, error) {
	if fh == nil {
		return "", false, apperrors.NewBadRequest("PDF file is required", nil)
	}
	if s.blobs == nil {
		return "", false, apperrors.NewInternal("Report storage is not configured", nil)
	}
	if err := s.blobs.ValidateDiagnosticReportPDF(fh); err != nil {
		return "", false, apperrors.NewBadRequest(err.Error(), err)
	}

	lead, err := s.repo.FindByID(leadID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, apperrors.NewNotFound("Lead not found", err)
		}
		return "", false, err
	}

	// Re-uploading / overwriting the report is allowed as long as the lead is currently in "Report Uploaded" status (8).
	// Once the lead progresses past Report Uploaded (e.g. Report Approved, Ready for Download), report upload is forbidden.
	hasExistingReport := strings.TrimSpace(lead.ReportURL) != ""
	if hasExistingReport && lead.LeadStatusID != domain.LeadStatusIDReportUploaded {
		return "", false, apperrors.NewConflict("A report is already uploaded for this lead", nil)
	}
	if lead.LeadStatusID > domain.LeadStatusIDReportUploaded {
		return "", false, apperrors.NewConflict("A report is already uploaded for this lead", nil)
	}
	overwritten := hasExistingReport || lead.LeadStatusID == domain.LeadStatusIDReportUploaded

	rc, err := fh.Open()
	if err != nil {
		return "", false, apperrors.NewBadRequest("Failed to read file", err)
	}
	defer func() { _ = rc.Close() }()

	reportURL, err := s.blobs.UploadDiagnosticReportPDF(ctx, rc, leadID, fh.Filename)
	if err != nil {
		slog.Error("UploadBloodTestReport: blob upload failed", slog.Int64("leadID", leadID), slog.Any("err", err))
		return "", false, apperrors.NewInternal("Failed to upload report", err)
	}
	if len(reportURL) > 500 {
		slog.Error("UploadBloodTestReport: report URL exceeds column length", slog.Int64("leadID", leadID), slog.Int("len", len(reportURL)))
		return "", false, apperrors.NewInternal("Report URL is too long", nil)
	}

	err = s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
		// Resolve status at commit time — never hardcode LeadStatusID.
		statusID, err := leadRepo.FindActiveLeadStatusIDByName(domain.LeadActionReportUploaded)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.NewInternal("Lead status '"+domain.LeadActionReportUploaded+"' is not configured", err)
			}
			return err
		}
		if err := leadRepo.UpdateLeadReportURLAndStatus(leadID, reportURL, statusID, uploadedBy); err != nil {
			return err
		}
		return historyRepo.LogAction(&domain.LeadHistory{
			LeadID:    leadID,
			Action:    domain.LeadActionReportUploaded,
			CreatedBy: uploadedBy,
		})
	})
	if err != nil {
		slog.Error("UploadBloodTestReport: DB failed after successful blob upload; blob may be orphaned",
			slog.Int64("leadID", leadID),
			slog.String("reportURL", reportURL),
			slog.Any("err", err),
		)
		return "", false, err
	}
	return reportURL, overwritten, nil
}

func (s *leadService) GetLeadReportDownloadURL(ctx context.Context, leadID int64, jwtUserType int, jwtUserID int64) (string, time.Time, error) {
	if s.blobs == nil {
		return "", time.Time{}, apperrors.NewInternal("Report storage is not configured", nil)
	}
	lead, err := s.repo.FindByID(leadID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", time.Time{}, apperrors.NewNotFound("Lead not found", err)
		}
		return "", time.Time{}, err
	}
	if lead.LeadStatusID < domain.LeadStatusIDReportUploaded {
		return "", time.Time{}, apperrors.NewBadRequest("Report download is only allowed when lead status is report uploaded or later", nil)
	}
	if jwtUserType == utils.UserTypeClient {
		if jwtUserID <= 0 {
			return "", time.Time{}, apperrors.NewUnauthorized("Authentication required", nil)
		}
		if lead.ClientID != jwtUserID {
			return "", time.Time{}, apperrors.NewNotFound("Lead not found", nil)
		}
	}
	if jwtUserType == utils.UserTypeLab {
		if jwtUserID <= 0 {
			return "", time.Time{}, apperrors.NewUnauthorized("Authentication required", nil)
		}
		if lead.LabID == nil || *lead.LabID != jwtUserID {
			return "", time.Time{}, apperrors.NewNotFound("Lead not found", nil)
		}
	}
	if jwtUserType == utils.UserTypeStore {
		if jwtUserID <= 0 {
			return "", time.Time{}, apperrors.NewUnauthorized("Authentication required", nil)
		}
		if !domain.LeadBelongsToStore(jwtUserID, lead.StoreMasterID, lead.StoreID) {
			return "", time.Time{}, apperrors.NewNotFound("Lead not found", nil)
		}
	}
	// Client portal: below status 10, FIT may download; HOLD (IsFit=0) only if IsReportDownloadable; UNFIT (IsFit=2) never via flag; NULL / not assessed same as forbidden until approved.
	if (jwtUserType == utils.UserTypeClient || jwtUserType == utils.UserTypeStore) && lead.LeadStatusID < domain.LeadStatusIDClientDownloadNoFitGate {
		if lead.IsFit == nil {
			return "", time.Time{}, apperrors.NewForbidden("Report download is not allowed for this lead", nil)
		}
		switch *lead.IsFit {
		case domain.LeadFitFit:
			// ok
		case domain.LeadFitHold:
			if !lead.IsReportDownloadable {
				return "", time.Time{}, apperrors.NewForbidden("Report download is not allowed for this lead", nil)
			}
		case domain.LeadFitUnfit:
			return "", time.Time{}, apperrors.NewForbidden("Report download is not allowed for this lead", nil)
		default:
			return "", time.Time{}, apperrors.NewForbidden("Report download is not allowed for this lead", nil)
		}
	}
	raw := strings.TrimSpace(lead.ReportURL)
	if raw == "" {
		return "", time.Time{}, apperrors.NewNotFound("No report uploaded for this lead", gorm.ErrRecordNotFound)
	}
	u, exp, err := s.blobs.DiagnosticReportDownloadSASFromStoredURL(ctx, raw)
	if err != nil {
		return "", time.Time{}, apperrors.NewInternal("Failed to generate report download link", err)
	}
	return u, exp, nil
}

func parseLeadApprovalStatus(s string) (int8, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "fit":
		return domain.LeadFitFit, nil
	case "unfit":
		return domain.LeadFitUnfit, nil
	case "hold":
		return domain.LeadFitHold, nil
	default:
		return 0, apperrors.NewBadRequest(`status must be "fit", "unfit", or "hold"`, nil)
	}
}

// leadBrandIDUnchanged is true when the request does not ask to change BrandID, or the value matches the lead row.
func leadBrandIDUnchanged(leadBrandID, reqBrandID *int64) bool {
	if reqBrandID == nil {
		return true
	}
	if leadBrandID == nil {
		return false
	}
	return *leadBrandID == *reqBrandID
}

func truncateLeadApprovalRemarks(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func (s *leadService) ApproveLeadReport(leadID int64, req *dto.ApproveLeadRequest, userID int64) error {
	if req == nil {
		return apperrors.NewBadRequest("Request body is required", nil)
	}
	isFit, err := parseLeadApprovalStatus(req.Status)
	if err != nil {
		return err
	}
	lead, err := s.repo.FindByID(leadID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewNotFound("Lead not found", err)
		}
		return err
	}
	if lead.LeadStatusID != domain.LeadStatusIDReportApproval {
		return apperrors.NewBadRequest("Report approval is only allowed when lead status ID is 8", nil)
	}
	remarksNorm := truncateLeadApprovalRemarks(req.Remarks, 250)
	var remarksPtr *string
	if remarksNorm != "" {
		remarksPtr = &remarksNorm
	}
	certTobe := *req.IsFitCertificateToBeGenerated
	// Skip DB only when nothing changes; if status is still "uploaded" (8) but decision is FIT, we must run once to set LeadStatusID = 9.
	isFitMatches := lead.IsFit != nil && *lead.IsFit == isFit
	same := isFitMatches && lead.IsReportDownloadable == req.AllowDownload && lead.IsFitCertificateTobeGenerated == certTobe && strings.TrimSpace(lead.ApprovalRemarks) == remarksNorm && leadBrandIDUnchanged(lead.BrandID, req.BrandID)
	if same && !(isFit == domain.LeadFitFit && lead.LeadStatusID == domain.LeadStatusIDReportUploaded) {
		return nil
	}
	err = s.uow.WithinTransaction(func(leadRepo repository.LeadRepository, historyRepo repository.LeadHistoryRepository) error {
		n, err := leadRepo.UpdateLeadReportApproval(leadID, userID, isFit, req.AllowDownload, certTobe, remarksPtr, req.BrandID)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperrors.NewConflict("Lead could not be updated; it may no longer be in status 8", nil)
		}
		return historyRepo.LogAction(&domain.LeadHistory{
			LeadID:    leadID,
			Action:    domain.LeadActionReportApproval,
			CreatedBy: userID,
		})
	})

	return err
}

func (s *leadService) validateLeadStoreMasterID(clientID int64, storeMasterID *int64) error {
	if !persistencemodels.HasLeadStoreMasterIDColumn() {
		return nil
	}
	if storeMasterID == nil {
		return nil
	}
	if *storeMasterID < 1 {
		return apperrors.NewBadRequest("StoreMasterID must be a positive integer", nil)
	}
	if s.storeRepo == nil {
		return apperrors.NewInternal("Store lookup is not configured", nil)
	}
	store, err := s.storeRepo.FindByID(*storeMasterID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBadRequest("StoreMasterID does not match an existing store", err)
		}
		return err
	}
	if store.ClientID != clientID {
		return apperrors.NewBadRequest("StoreMasterID does not belong to this client", nil)
	}
	return nil
}

func (s *leadService) queueWhatsAppMessage(ctx context.Context, lead *domain.Lead, templateName string, labID *int64) {
	if s.whatsappRepo == nil || s.whatsappTemplateRepo == nil {
		slog.Warn("WhatsApp repos not configured, skipping notification", slog.Int64("leadID", lead.LeadID))
		return
	}
	if lead.ContactNumber == "" {
		slog.Warn("Lead has no contact number, skipping WhatsApp", slog.Int64("leadID", lead.LeadID))
		return
	}
	
	var labAddress, mapURL, packageName string
	if labID != nil {
		labAddress, mapURL, _ = s.labRepo.GetLabFullAddressAndMap(*labID)
	}
	if lead.PackageID != 0 {
		if pkg, err := s.packageRepo.FindByID(int64(lead.PackageID)); err == nil && pkg != nil {
			packageName = pkg.PackageName
		}
	}
	
	appointmentDate := ""
	appointmentTime := ""
	if lead.AppointmentAt != nil {
		appointmentDate = lead.AppointmentAt.Format("02-01-2006")
		appointmentTime = lead.AppointmentAt.Format("03:04 PM")
	}

	hasMap := strings.TrimSpace(mapURL) != ""
	
	// Format text based on template and map presence
	var text string
	var resolvedTemplateName string

	switch templateName {
	case "lab_appointment_confirmation", "appointment_confirmed":
		if hasMap {
			resolvedTemplateName = "appointment_confirmed_with_map_2"
			text = fmt.Sprintf("%s|%s|%s|%s|%s|%s",
				lead.PatientName,
				appointmentDate,
				appointmentTime,
				labAddress,
				strings.TrimSpace(mapURL),
				packageName)
		} else {
			resolvedTemplateName = "appointment_confirmed_without_map_2"
			text = fmt.Sprintf("%s|%s|%s|%s|%s",
				lead.PatientName,
				appointmentDate,
				appointmentTime,
				labAddress,
				packageName)
		}

	case "appointment_rescheduled":
		if hasMap {
			resolvedTemplateName = "appointment_rescheduled_with_map_2"
			text = fmt.Sprintf("%s|%s|%s|%s|%s|%s",
				lead.PatientName,
				appointmentDate,
				appointmentTime,
				labAddress,
				strings.TrimSpace(mapURL),
				packageName)
		} else {
			resolvedTemplateName = "appointment_rescheduled_without_map_2"
			text = fmt.Sprintf("%s|%s|%s|%s|%s",
				lead.PatientName,
				appointmentDate,
				appointmentTime,
				labAddress,
				packageName)
		}

	case "lab_report_completed", "lab_report_ready", "lab_report_ready_2":
		QueueReportReadyWhatsApp(ctx, s.whatsappRepo, s.whatsappTemplateRepo, lead)
		return

	case "appointment_confirmed_with_map", "appointment_confirmed_with_map_2":
		resolvedTemplateName = "appointment_confirmed_with_map_2"
		text = fmt.Sprintf("%s|%s|%s|%s|%s|%s",
			lead.PatientName,
			appointmentDate,
			appointmentTime,
			labAddress,
			strings.TrimSpace(mapURL),
			packageName)

	case "appointment_confirmed_without_map", "appointment_confirmed_without_map_2":
		resolvedTemplateName = "appointment_confirmed_without_map_2"
		text = fmt.Sprintf("%s|%s|%s|%s|%s",
			lead.PatientName,
			appointmentDate,
			appointmentTime,
			labAddress,
			packageName)

	case "appointment_rescheduled_with_map", "appointment_rescheduled_with_map_2":
		resolvedTemplateName = "appointment_rescheduled_with_map_2"
		text = fmt.Sprintf("%s|%s|%s|%s|%s|%s",
			lead.PatientName,
			appointmentDate,
			appointmentTime,
			labAddress,
			strings.TrimSpace(mapURL),
			packageName)

	case "appointment_rescheduled_without_map", "appointment_rescheduled_without_map_2":
		resolvedTemplateName = "appointment_rescheduled_without_map_2"
		text = fmt.Sprintf("%s|%s|%s|%s|%s",
			lead.PatientName,
			appointmentDate,
			appointmentTime,
			labAddress,
			packageName)

	default:
		slog.Error("Unknown WhatsApp template", slog.String("templateName", templateName))
		return
	}

	toMobile := strings.TrimSpace(lead.ContactNumber)
	digitsOnly := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, toMobile)
	if len(digitsOnly) >= 10 {
		toMobile = digitsOnly[len(digitsOnly)-10:]
	} else if len(digitsOnly) > 0 {
		toMobile = digitsOnly
	}

	createdBy := lead.LastUpdatedBy
	if createdBy <= 0 {
		createdBy = 1
	}

	msg := domain.QueuedWhatsApp{
		ClientID:     lead.ClientID,
		FromMobile:   "System", // Default fallback if not available
		ToMobile:     toMobile,
		WhatsAppText: text,
		TemplateName: resolvedTemplateName,
		CreatedBy:    createdBy,
	}
	
	err := s.whatsappRepo.EnqueueWithTemplate(ctx, msg, s.whatsappTemplateRepo)
	if err != nil {
		slog.Error("Failed to queue WhatsApp message", slog.Any("err", err), slog.Int64("leadID", lead.LeadID))
	}
}

// QueueReportReadyWhatsApp enqueues the WhatsApp report download template message for a lead.
func QueueReportReadyWhatsApp(ctx context.Context, whatsappRepo *repository.WhatsAppRepository, templateRepo *repository.WhatsAppTemplateRepository, lead *domain.Lead) {
	if lead == nil {
		return
	}
	if whatsappRepo == nil || templateRepo == nil {
		slog.Warn("WhatsApp repos not configured, skipping report ready notification", slog.Int64("leadID", lead.LeadID))
		return
	}
	if strings.TrimSpace(lead.ContactNumber) == "" {
		slog.Warn("Lead has no contact number, skipping report ready WhatsApp", slog.Int64("leadID", lead.LeadID))
		return
	}

	encryptedLeadId := utility.BaseEncryptUrlSafe(strconv.FormatInt(lead.LeadID, 10))
	reportDomain := os.Getenv("REPORT_URL_DOMAIN")
	if reportDomain == "" {
		if os.Getenv("DB_SCHEMA") == "MedLyfe" {
			reportDomain = "https://client.medlyfehealth.com"
		} else {
			reportDomain = "https://client.urmediconnect.com"
		}
	}
	reportDomain = strings.TrimRight(strings.TrimSpace(reportDomain), "/")
	downloadUrl := fmt.Sprintf("%s/public/download-report/%s", reportDomain, encryptedLeadId)

	patientName := strings.TrimSpace(lead.PatientName)
	if patientName == "" {
		patientName = "Customer"
	}

	text := fmt.Sprintf("%s|%s",
		patientName,
		downloadUrl)

	toMobile := strings.TrimSpace(lead.ContactNumber)
	digitsOnly := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, toMobile)
	if len(digitsOnly) >= 10 {
		toMobile = digitsOnly[len(digitsOnly)-10:]
	} else if len(digitsOnly) > 0 {
		toMobile = digitsOnly
	}

	createdBy := lead.LastUpdatedBy
	if createdBy <= 0 {
		createdBy = 1
	}

	msg := domain.QueuedWhatsApp{
		ClientID:     lead.ClientID,
		FromMobile:   "System",
		ToMobile:     toMobile,
		WhatsAppText: text,
		TemplateName: "lab_report_ready_2",
		CreatedBy:    createdBy,
	}

	err := whatsappRepo.EnqueueWithTemplate(ctx, msg, templateRepo)
	if err != nil {
		slog.Error("Failed to queue report ready WhatsApp message", slog.Any("err", err), slog.Int64("leadID", lead.LeadID))
	} else {
		slog.Info("Successfully queued report ready WhatsApp message", slog.Int64("leadID", lead.LeadID), slog.String("toMobile", toMobile))
	}
}
