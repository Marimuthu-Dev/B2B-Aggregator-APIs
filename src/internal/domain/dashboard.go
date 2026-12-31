package domain

import (
	"strings"
	"time"
)

// LeadStatusIDAppointmentScheduled is the first LeadStatusID at which an appointment counts as scheduled.
const LeadStatusIDAppointmentScheduled int8 = 4

// LabTrackingFilter narrows the Ops "Appointment & Report Tracking" dashboard.
// All fields are optional; nil means "no filter". From/To apply to tbl_Leads.AppointmentAt (appointment date).
type LabTrackingFilter struct {
	From         *time.Time
	To           *time.Time
	CityID       *int64
	LabID        *int64
	ClientID     *int64
	ClientTypeID *int64 // tbl_ClientMaster.ClientTypeID (1=Food, 2=Corporate, 3=PPMC)
}

// LabTrackingCounts are lead counts bucketed by LeadStatusID.
//
//	1-3  New / Accepted / Lab Assigned          -> PendingSchedule
//	>=4  Appointment Scheduled onwards          -> AppointmentsScheduled
//	4-5  Scheduled / Confirmed (no sample yet)  -> SamplePending
//	6-7  Sample Collected / In-Progress         -> ReportsPendingUpload
//	>=8  Report Uploaded onwards                -> ReportsUploaded
//	8    Report Uploaded (awaiting approval)    -> ReportsPendingApproval
//	>=9  Report Approved onwards                -> ReportsApproved
type LabTrackingCounts struct {
	TotalAppointments      int64
	PendingSchedule        int64
	AppointmentsScheduled  int64
	SamplePending          int64
	ReportsPendingUpload   int64
	ReportsUploaded        int64
	ReportsPendingApproval int64
	ReportsApproved        int64
}

// LabTrackingLabRow is the per-lab breakdown (LabID nil = lab not yet assigned).
type LabTrackingLabRow struct {
	LabID   *int64
	LabName string
	LabTrackingCounts
}

// LabTrackingSummary is the full dashboard payload.
type LabTrackingSummary struct {
	Counts LabTrackingCounts
	Labs   []LabTrackingLabRow
}

// DashboardOption is a simple id/name pair for dashboard filter dropdowns.
type DashboardOption struct {
	ID           int64
	Name         string
	ClientTypeID *int64
}

// LabTrackingFilterOptions holds dropdown data for the dashboard filter bar.
type LabTrackingFilterOptions struct {
	Cities  []DashboardOption
	Labs    []DashboardOption
	Clients []DashboardOption
}

// EmploymentTypeIDExisting is tbl_EmploymentTypeMaster.EmploymentTypeID for "Existing" employees (MedLyfe only).
const EmploymentTypeIDExisting int64 = 2

// CandidateGroup is one GROUP BY bucket of tbl_Leads: Count candidates sharing the same status, fitness and employment type.
type CandidateGroup struct {
	LeadStatusID          int8
	IsFit                 *int8
	EmploymentTypeID      *int64 // MedLyfe only
	EmploymentTypeName    string // MedLyfe only
	Count                 int64
	CertificatesGenerated int64
}

// IsExistingEmployee is true for "Existing" employees; everyone else (including unset) counts as New.
func (g CandidateGroup) IsExistingEmployee() bool {
	return (g.EmploymentTypeID != nil && *g.EmploymentTypeID == EmploymentTypeIDExisting) ||
		strings.Contains(strings.ToLower(g.EmploymentTypeName), "existing")
}

// EmploymentTypeLabel is the display name of the employment type, defaulting to New / Existing.
func (g CandidateGroup) EmploymentTypeLabel() string {
	if name := strings.TrimSpace(g.EmploymentTypeName); name != "" {
		return name
	}
	if g.IsExistingEmployee() {
		return "Existing"
	}
	return "New"
}

// CandidateCounts are the KPI numbers of the Candidates Health Dashboard.
// Scheduled + Pending = Total, and Fit + OnHold + Unfit + YetToReport = Total.
type CandidateCounts struct {
	Total                 int64
	Scheduled             int64 // LeadStatusID >= 4
	Pending               int64 // LeadStatusID < 4
	Fit                   int64
	OnHold                int64
	Unfit                 int64
	YetToReport           int64
	CertificatesGenerated int64
}

// Add accumulates a group, using the same fitness rules as the candidates list (FitnessStatusFromLead).
func (c *CandidateCounts) Add(g CandidateGroup) {
	c.Total += g.Count
	c.CertificatesGenerated += g.CertificatesGenerated
	if g.LeadStatusID >= LeadStatusIDAppointmentScheduled {
		c.Scheduled += g.Count
	} else {
		c.Pending += g.Count
	}
	switch FitnessStatusFromLead(g.IsFit, g.LeadStatusID) {
	case "Fit":
		c.Fit += g.Count
	case "UnFit":
		c.Unfit += g.Count
	case "On Hold":
		c.OnHold += g.Count
	default:
		c.YetToReport += g.Count
	}
}

// CandidatePackageCount is the number of candidates on one package.
type CandidatePackageCount struct {
	PackageID   int64
	PackageName string
	Count       int64
}

// CandidateLocation is a state/city pair that has at least one candidate.
type CandidateLocation struct {
	StateID   int64
	StateName string
	CityID    int64
	CityName  string
}
