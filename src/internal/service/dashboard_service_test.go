package service

import (
	"testing"

	"b2b-diagnostic-aggregator/apis/internal/domain"
	"b2b-diagnostic-aggregator/apis/internal/dto"
)

func TestBuildCandidateSummary(t *testing.T) {
	i8 := func(v int8) *int8 { return &v }
	i64 := func(v int64) *int64 { return &v }

	groups := []domain.CandidateGroup{
		{LeadStatusID: 1, Count: 2000},                                                   // new, pending, yet to report
		{LeadStatusID: 4, IsFit: i8(0), Count: 100},                                      // scheduled; hold only applies from status 8
		{LeadStatusID: 8, Count: 7, EmploymentTypeID: i64(1), EmploymentTypeName: "New"}, // on hold
		{LeadStatusID: 10, IsFit: i8(1), Count: 1500, CertificatesGenerated: 40, EmploymentTypeID: i64(1), EmploymentTypeName: "New"},
		{LeadStatusID: 10, IsFit: i8(1), Count: 100, EmploymentTypeID: i64(2), EmploymentTypeName: "Existing"},
		{LeadStatusID: 8, IsFit: i8(2), Count: 49, EmploymentTypeID: i64(2)}, // existing by ID, name missing
	}
	res := buildCandidateSummary(groups, []domain.CandidatePackageCount{{PackageID: 9, PackageName: "Basic", Count: 3756}})

	wantOverall := dto.CandidateCountsResponse{Total: 3756, Scheduled: 1756, Pending: 2000, Fit: 1600, OnHold: 7, Unfit: 49, YetToReport: 2100, CertificatesGenerated: 40}
	if res.Overall != wantOverall {
		t.Errorf("Overall = %+v, want %+v", res.Overall, wantOverall)
	}
	wantExisting := dto.CandidateCountsResponse{Total: 149, Scheduled: 149, Fit: 100, Unfit: 49}
	if res.Existing != wantExisting {
		t.Errorf("Existing = %+v, want %+v", res.Existing, wantExisting)
	}
	if res.New.Total+res.Existing.Total != res.Overall.Total {
		t.Errorf("New %d + Existing %d != Overall %d", res.New.Total, res.Existing.Total, res.Overall.Total)
	}
	wantStatuses := []dto.CandidateStatusCountResponse{{LeadStatusID: 1, Count: 2000}, {LeadStatusID: 4, Count: 100}, {LeadStatusID: 8, Count: 56}, {LeadStatusID: 10, Count: 1600}}
	if len(res.Statuses) != len(wantStatuses) {
		t.Fatalf("Statuses = %+v", res.Statuses)
	}
	for i, w := range wantStatuses {
		if res.Statuses[i] != w {
			t.Errorf("Statuses[%d] = %+v, want %+v", i, res.Statuses[i], w)
		}
	}
	if len(res.EmploymentTypes) != 2 || res.EmploymentTypes[0] != (dto.CandidateNamedCountResponse{Name: "Existing", Count: 149}) || res.EmploymentTypes[1] != (dto.CandidateNamedCountResponse{Name: "New", Count: 3607}) {
		t.Errorf("EmploymentTypes = %+v", res.EmploymentTypes)
	}
	if len(res.Packages) != 1 || res.Packages[0].Count != 3756 {
		t.Errorf("Packages = %+v", res.Packages)
	}
}

func TestBuildCandidateSummary_EmptyListsNotNil(t *testing.T) {
	res := buildCandidateSummary(nil, nil)
	if res.Statuses == nil || res.EmploymentTypes == nil || res.Packages == nil {
		t.Error("lists must encode as [] rather than null")
	}
}
