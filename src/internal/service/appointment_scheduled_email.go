package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"b2b-diagnostic-aggregator/apis/internal/domain"
	"b2b-diagnostic-aggregator/apis/internal/emailtemplates"
	persistencemodels "b2b-diagnostic-aggregator/apis/internal/persistence/models"
)

const emailTypeAppointmentScheduled = "AppointmentScheduled"

type emailEnqueuer interface {
	Enqueue(ctx context.Context, e domain.QueuedEmail) error
}

func appointmentScheduledSubject(packageName, appointmentDate string) string {
	pkg := sanitizeEmailHeaderText(packageName)
	date := sanitizeEmailHeaderText(appointmentDate)
	switch {
	case pkg != "" && date != "":
		return fmt.Sprintf("Appointment Confirmation – %s | %s", pkg, date)
	case pkg != "":
		return fmt.Sprintf("Appointment Confirmation – %s", pkg)
	case date != "":
		return fmt.Sprintf("Appointment Confirmation – %s", date)
	default:
		return "Appointment Confirmation"
	}
}

func sanitizeEmailHeaderText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func validateCandidateEmail(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n") {
		return "", false
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr == nil {
		return "", false
	}
	if !strings.EqualFold(addr.Address, trimmed) {
		return "", false
	}
	atIdx := strings.LastIndex(addr.Address, "@")
	if atIdx <= 0 || atIdx >= len(addr.Address)-1 {
		return "", false
	}
	domainPart := addr.Address[atIdx+1:]
	if !strings.Contains(domainPart, ".") || strings.HasPrefix(domainPart, ".") || strings.HasSuffix(domainPart, ".") {
		return "", false
	}
	return addr.Address, true
}

func (s *leadService) queueAppointmentScheduledEmail(ctx context.Context, lead *domain.Lead) {
	if s == nil || s.emails == nil || lead == nil {
		return
	}
	if !persistencemodels.IsMedLyfeSchema() {
		return
	}
	if lead.AppointmentAt == nil || lead.AppointmentAt.IsZero() {
		return
	}
	if err := s.emailCfg.Validate(); err != nil {
		slog.Warn("appointment scheduled email: outbound email config incomplete",
			slog.Int64("leadID", lead.LeadID),
			slog.Any("err", err))
	}
	if ctx == nil {
		ctx = context.Background()
	}

	to, ok := validateCandidateEmail(lead.Emailid)
	if !ok {
		slog.Warn("appointment scheduled email skipped: candidate Emailid is empty or invalid",
			slog.Int64("leadID", lead.LeadID))
		return
	}

	candidateName := strings.TrimSpace(lead.PatientName)
	if candidateName == "" {
		candidateName = "Candidate"
	}

	appointmentDate := lead.AppointmentAt.Format("02-01-2006")
	appointmentTime := lead.AppointmentAt.Format("03:04 PM")

	var packageName string
	var tests []string
	if lead.PackageID != 0 && s.packageRepo != nil {
		if pkg, err := s.packageRepo.FindByID(int64(lead.PackageID)); err == nil && pkg != nil {
			packageName = strings.TrimSpace(pkg.PackageName)
		} else if err != nil {
			slog.Warn("appointment scheduled email: package lookup failed",
				slog.Int64("leadID", lead.LeadID),
				slog.Int("packageID", lead.PackageID),
				slog.Any("err", err))
		}
		if testsMap, err := s.packageRepo.FindActiveTestNamesByPackageIDs([]int64{int64(lead.PackageID)}); err == nil && testsMap != nil {
			for _, name := range testsMap[int64(lead.PackageID)] {
				if trimmed := strings.TrimSpace(name); trimmed != "" {
					tests = append(tests, trimmed)
				}
			}
		} else if err != nil {
			slog.Warn("appointment scheduled email: package tests lookup failed",
				slog.Int64("leadID", lead.LeadID),
				slog.Int("packageID", lead.PackageID),
				slog.Any("err", err))
		}
	}
	if packageName == "" {
		packageName = strings.TrimSpace(lead.PackageName)
	}
	if len(tests) == 0 && len(lead.Tests) > 0 {
		for _, name := range lead.Tests {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				tests = append(tests, trimmed)
			}
		}
	}

	schema := persistencemodels.Schema()
	body, err := emailtemplates.RenderAppointmentScheduled(schema, emailtemplates.AppointmentScheduledData{
		CandidateName:   candidateName,
		AppointmentDate: appointmentDate,
		AppointmentTime: appointmentTime,
		PackageName:     packageName,
		Tests:           tests,
		SupportPhone:    s.emailCfg.SupportPhone,
		SupportEmail:    s.emailCfg.SupportEmail,
		LogoURL:         s.emailCfg.LogoURL,
		Year:            time.Now().Year(),
	})
	if err != nil {
		slog.Error("appointment scheduled email: render failed",
			slog.Int64("leadID", lead.LeadID),
			slog.Any("err", err))
		return
	}

	createdBy := lead.LastUpdatedBy
	if createdBy <= 0 {
		createdBy = lead.CreatedBy
	}

	err = s.emails.Enqueue(ctx, domain.QueuedEmail{
		Subject:     appointmentScheduledSubject(packageName, appointmentDate),
		FromAddress: s.emailCfg.FromAddress,
		ToAddress:   to,
		CC:          joinEmailAddresses(s.emailCfg.CCAddress),
		BCC:         s.emailCfg.BCCAddress,
		BodyContent: body,
		EmailType:   emailTypeAppointmentScheduled,
		CreatedBy:   createdBy,
	})
	if err != nil {
		slog.Error("appointment scheduled email: insert into tbl_Emails failed",
			slog.Int64("leadID", lead.LeadID),
			slog.Any("err", err))
		return
	}
	slog.Info("appointment scheduled email queued",
		slog.Int64("leadID", lead.LeadID),
		slog.String("schema", schema),
		slog.String("emailType", emailTypeAppointmentScheduled))
}
