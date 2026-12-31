package dto

// LabTrackingCountsResponse is the KPI block of the Ops lab tracking dashboard.
type LabTrackingCountsResponse struct {
	TotalAppointments      int64 `json:"TotalAppointments"`
	PendingSchedule        int64 `json:"PendingSchedule"`
	AppointmentsScheduled  int64 `json:"AppointmentsScheduled"`
	SamplePending          int64 `json:"SamplePending"`
	ReportsPendingUpload   int64 `json:"ReportsPendingUpload"`
	ReportsUploaded        int64 `json:"ReportsUploaded"`
	ReportsPendingApproval int64 `json:"ReportsPendingApproval"`
	ReportsApproved        int64 `json:"ReportsApproved"`
}

// LabTrackingLabResponse is one row of the per-lab breakdown. LabID is null for leads without a lab.
type LabTrackingLabResponse struct {
	LabID   *int64 `json:"LabID"`
	LabName string `json:"LabName"`
	LabTrackingCountsResponse
}

// LabTrackingSummaryResponse is returned by GET /api/v1/dashboard/lab-tracking.
type LabTrackingSummaryResponse struct {
	Counts LabTrackingCountsResponse `json:"Counts"`
	Labs   []LabTrackingLabResponse  `json:"Labs"`
}

// DashboardOptionResponse is an id/name pair for dashboard filter dropdowns.
type DashboardOptionResponse struct {
	ID           int64  `json:"ID"`
	Name         string `json:"Name"`
	ClientTypeID *int64 `json:"ClientTypeID,omitempty"`
}

// LabTrackingFilterOptionsResponse is returned by GET /api/v1/dashboard/lab-tracking/filters.
type LabTrackingFilterOptionsResponse struct {
	Cities  []DashboardOptionResponse `json:"Cities"`
	Labs    []DashboardOptionResponse `json:"Labs"`
	Clients []DashboardOptionResponse `json:"Clients"`
}

// CandidateCountsResponse is a KPI block of the Candidates Health Dashboard.
type CandidateCountsResponse struct {
	Total                 int64 `json:"Total"`
	Scheduled             int64 `json:"Scheduled"`
	Pending               int64 `json:"Pending"`
	Fit                   int64 `json:"Fit"`
	OnHold                int64 `json:"OnHold"`
	Unfit                 int64 `json:"Unfit"`
	YetToReport           int64 `json:"YetToReport"`
	CertificatesGenerated int64 `json:"CertificatesGenerated"`
}

// CandidateStatusCountResponse is the number of candidates at one LeadStatusID.
type CandidateStatusCountResponse struct {
	LeadStatusID int8  `json:"LeadStatusID"`
	Count        int64 `json:"Count"`
}

// CandidateNamedCountResponse is the number of candidates per employment type.
type CandidateNamedCountResponse struct {
	Name  string `json:"Name"`
	Count int64  `json:"Count"`
}

// CandidatePackageCountResponse is the number of candidates on one package.
type CandidatePackageCountResponse struct {
	PackageID   int64  `json:"PackageID"`
	PackageName string `json:"PackageName"`
	Count       int64  `json:"Count"`
}

// CandidateSummaryResponse is returned by GET /api/v1/dashboard/candidate-summary. It holds counts only, never candidate rows.
type CandidateSummaryResponse struct {
	Overall         CandidateCountsResponse         `json:"Overall"`
	New             CandidateCountsResponse         `json:"New"`
	Existing        CandidateCountsResponse         `json:"Existing"`
	Statuses        []CandidateStatusCountResponse  `json:"Statuses"`
	EmploymentTypes []CandidateNamedCountResponse   `json:"EmploymentTypes"`
	Packages        []CandidatePackageCountResponse `json:"Packages"`
}

// CandidateLocationResponse is a state/city pair for the dashboard filter dropdowns.
type CandidateLocationResponse struct {
	StateID   int64  `json:"StateID"`
	StateName string `json:"StateName"`
	CityID    int64  `json:"CityID"`
	CityName  string `json:"CityName"`
}

// CandidateSummaryFiltersResponse is returned by GET /api/v1/dashboard/candidate-summary/filters.
type CandidateSummaryFiltersResponse struct {
	Locations []CandidateLocationResponse `json:"Locations"`
}
