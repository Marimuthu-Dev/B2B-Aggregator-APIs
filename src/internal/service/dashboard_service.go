package service

import (
	"sort"

	"b2b-diagnostic-aggregator/apis/internal/domain"
	"b2b-diagnostic-aggregator/apis/internal/dto"
	"b2b-diagnostic-aggregator/apis/internal/repository"
)

type DashboardService interface {
	GetLabTrackingSummary(filter domain.LabTrackingFilter) (*dto.LabTrackingSummaryResponse, error)
	GetLabTrackingFilterOptions() (*dto.LabTrackingFilterOptionsResponse, error)
	GetCandidateSummary(filter repository.LeadListFilter) (*dto.CandidateSummaryResponse, error)
	GetCandidateSummaryFilters(filter repository.LeadListFilter) (*dto.CandidateSummaryFiltersResponse, error)
}

type dashboardService struct {
	repo repository.DashboardRepository
}

func NewDashboardService(repo repository.DashboardRepository) DashboardService {
	return &dashboardService{repo: repo}
}

func toLabTrackingCountsResponse(c domain.LabTrackingCounts) dto.LabTrackingCountsResponse {
	return dto.LabTrackingCountsResponse{
		TotalAppointments:      c.TotalAppointments,
		PendingSchedule:        c.PendingSchedule,
		AppointmentsScheduled:  c.AppointmentsScheduled,
		SamplePending:          c.SamplePending,
		ReportsPendingUpload:   c.ReportsPendingUpload,
		ReportsUploaded:        c.ReportsUploaded,
		ReportsPendingApproval: c.ReportsPendingApproval,
		ReportsApproved:        c.ReportsApproved,
	}
}

func toDashboardOptionResponses(opts []domain.DashboardOption) []dto.DashboardOptionResponse {
	out := make([]dto.DashboardOptionResponse, 0, len(opts))
	for _, o := range opts {
		out = append(out, dto.DashboardOptionResponse{ID: o.ID, Name: o.Name, ClientTypeID: o.ClientTypeID})
	}
	return out
}

func (s *dashboardService) GetLabTrackingSummary(filter domain.LabTrackingFilter) (*dto.LabTrackingSummaryResponse, error) {
	summary, err := s.repo.LabTrackingSummary(filter)
	if err != nil {
		return nil, err
	}
	res := &dto.LabTrackingSummaryResponse{
		Counts: toLabTrackingCountsResponse(summary.Counts),
		Labs:   make([]dto.LabTrackingLabResponse, 0, len(summary.Labs)),
	}
	for _, lab := range summary.Labs {
		name := lab.LabName
		if lab.LabID == nil {
			name = "Lab Not Assigned"
		}
		res.Labs = append(res.Labs, dto.LabTrackingLabResponse{
			LabID:                     lab.LabID,
			LabName:                   name,
			LabTrackingCountsResponse: toLabTrackingCountsResponse(lab.LabTrackingCounts),
		})
	}
	return res, nil
}

func (s *dashboardService) GetLabTrackingFilterOptions() (*dto.LabTrackingFilterOptionsResponse, error) {
	opts, err := s.repo.LabTrackingFilterOptions()
	if err != nil {
		return nil, err
	}
	return &dto.LabTrackingFilterOptionsResponse{
		Cities:  toDashboardOptionResponses(opts.Cities),
		Labs:    toDashboardOptionResponses(opts.Labs),
		Clients: toDashboardOptionResponses(opts.Clients),
	}, nil
}

// GetCandidateSummary returns the Candidates Health Dashboard numbers. All counting is done in SQL; no candidate rows are loaded.
func (s *dashboardService) GetCandidateSummary(filter repository.LeadListFilter) (*dto.CandidateSummaryResponse, error) {
	groups, err := s.repo.CandidateGroups(filter)
	if err != nil {
		return nil, err
	}
	packages, err := s.repo.CandidatePackageCounts(filter)
	if err != nil {
		return nil, err
	}
	return buildCandidateSummary(groups, packages), nil
}

func buildCandidateSummary(groups []domain.CandidateGroup, packages []domain.CandidatePackageCount) *dto.CandidateSummaryResponse {
	var overall, newEmp, existingEmp domain.CandidateCounts
	statusCounts := make(map[int8]int64)
	typeCounts := make(map[string]int64)
	for _, g := range groups {
		overall.Add(g)
		if g.IsExistingEmployee() {
			existingEmp.Add(g)
		} else {
			newEmp.Add(g)
		}
		statusCounts[g.LeadStatusID] += g.Count
		typeCounts[g.EmploymentTypeLabel()] += g.Count
	}

	res := &dto.CandidateSummaryResponse{
		Overall:         dto.CandidateCountsResponse(overall),
		New:             dto.CandidateCountsResponse(newEmp),
		Existing:        dto.CandidateCountsResponse(existingEmp),
		Statuses:        make([]dto.CandidateStatusCountResponse, 0, len(statusCounts)),
		EmploymentTypes: make([]dto.CandidateNamedCountResponse, 0, len(typeCounts)),
		Packages:        make([]dto.CandidatePackageCountResponse, 0, len(packages)),
	}
	for id, n := range statusCounts {
		res.Statuses = append(res.Statuses, dto.CandidateStatusCountResponse{LeadStatusID: id, Count: n})
	}
	sort.Slice(res.Statuses, func(i, j int) bool { return res.Statuses[i].LeadStatusID < res.Statuses[j].LeadStatusID })
	for name, n := range typeCounts {
		res.EmploymentTypes = append(res.EmploymentTypes, dto.CandidateNamedCountResponse{Name: name, Count: n})
	}
	sort.Slice(res.EmploymentTypes, func(i, j int) bool { return res.EmploymentTypes[i].Name < res.EmploymentTypes[j].Name })
	for _, p := range packages {
		res.Packages = append(res.Packages, dto.CandidatePackageCountResponse(p))
	}
	return res
}

// GetCandidateSummaryFilters returns the state/city options for candidates in scope.
func (s *dashboardService) GetCandidateSummaryFilters(filter repository.LeadListFilter) (*dto.CandidateSummaryFiltersResponse, error) {
	locations, err := s.repo.CandidateLocations(filter)
	if err != nil {
		return nil, err
	}
	res := &dto.CandidateSummaryFiltersResponse{Locations: make([]dto.CandidateLocationResponse, 0, len(locations))}
	for _, l := range locations {
		res.Locations = append(res.Locations, dto.CandidateLocationResponse(l))
	}
	return res, nil
}
