package repository

import (
	"database/sql"

	"b2b-diagnostic-aggregator/apis/internal/domain"
	persistencemodels "b2b-diagnostic-aggregator/apis/internal/persistence/models"

	"gorm.io/gorm"
)

// DashboardRepository runs read-only aggregate queries for dashboards.
// All table names are resolved through persistencemodels.Table(), so queries follow DB_SCHEMA.
type DashboardRepository interface {
	LabTrackingSummary(filter domain.LabTrackingFilter) (*domain.LabTrackingSummary, error)
	LabTrackingFilterOptions() (*domain.LabTrackingFilterOptions, error)
	CandidateGroups(filter LeadListFilter) ([]domain.CandidateGroup, error)
	CandidatePackageCounts(filter LeadListFilter) ([]domain.CandidatePackageCount, error)
	CandidateLocations(filter LeadListFilter) ([]domain.CandidateLocation, error)
}

type dashboardRepository struct {
	db *gorm.DB
}

func NewDashboardRepository(db *gorm.DB) DashboardRepository {
	return &dashboardRepository{db: db}
}

// labTrackingCountsSelect buckets leads by LeadStatusID (see domain.LabTrackingCounts for the mapping).
const labTrackingCountsSelect = `COUNT(1) AS TotalAppointments,
	COALESCE(SUM(CASE WHEN l.LeadStatusID BETWEEN 1 AND 3 THEN 1 ELSE 0 END), 0) AS PendingSchedule,
	COALESCE(SUM(CASE WHEN l.LeadStatusID >= 4 THEN 1 ELSE 0 END), 0) AS AppointmentsScheduled,
	COALESCE(SUM(CASE WHEN l.LeadStatusID BETWEEN 4 AND 5 THEN 1 ELSE 0 END), 0) AS SamplePending,
	COALESCE(SUM(CASE WHEN l.LeadStatusID BETWEEN 6 AND 7 THEN 1 ELSE 0 END), 0) AS ReportsPendingUpload,
	COALESCE(SUM(CASE WHEN l.LeadStatusID >= 8 THEN 1 ELSE 0 END), 0) AS ReportsUploaded,
	COALESCE(SUM(CASE WHEN l.LeadStatusID = 8 THEN 1 ELSE 0 END), 0) AS ReportsPendingApproval,
	COALESCE(SUM(CASE WHEN l.LeadStatusID >= 9 THEN 1 ELSE 0 END), 0) AS ReportsApproved`

type LabTrackingCountsRow struct {
	TotalAppointments      int64 `gorm:"column:TotalAppointments"`
	PendingSchedule        int64 `gorm:"column:PendingSchedule"`
	AppointmentsScheduled  int64 `gorm:"column:AppointmentsScheduled"`
	SamplePending          int64 `gorm:"column:SamplePending"`
	ReportsPendingUpload   int64 `gorm:"column:ReportsPendingUpload"`
	ReportsUploaded        int64 `gorm:"column:ReportsUploaded"`
	ReportsPendingApproval int64 `gorm:"column:ReportsPendingApproval"`
	ReportsApproved        int64 `gorm:"column:ReportsApproved"`
}

func (s LabTrackingCountsRow) toDomain() domain.LabTrackingCounts {
	return domain.LabTrackingCounts{
		TotalAppointments:      s.TotalAppointments,
		PendingSchedule:        s.PendingSchedule,
		AppointmentsScheduled:  s.AppointmentsScheduled,
		SamplePending:          s.SamplePending,
		ReportsPendingUpload:   s.ReportsPendingUpload,
		ReportsUploaded:        s.ReportsUploaded,
		ReportsPendingApproval: s.ReportsPendingApproval,
		ReportsApproved:        s.ReportsApproved,
	}
}

type labTrackingLabScan struct {
	LabID   sql.NullInt64  `gorm:"column:LabID"`
	LabName sql.NullString `gorm:"column:LabName"`
	LabTrackingCountsRow
}

// labTrackingBaseQuery builds FROM/JOIN/WHERE shared by the summary and per-lab queries.
// All filter values are bound as parameters.
func (r *dashboardRepository) labTrackingBaseQuery(filter domain.LabTrackingFilter) *gorm.DB {
	leadTable := persistencemodels.Lead{}.TableName()
	clientTable := persistencemodels.Client{}.TableName()
	labTable := persistencemodels.Lab{}.TableName()

	q := r.db.Table(leadTable + " AS l").
		Joins("LEFT JOIN " + clientTable + " AS cm ON l.ClientID = cm.ClientID").
		Joins("LEFT JOIN " + labTable + " AS lm ON l.LabID = lm.LabID").
		Where("l.IsDeleted = ?", false)

	if filter.From != nil {
		q = q.Where("l.AppointmentAt IS NOT NULL AND l.AppointmentAt >= ?", *filter.From)
	}
	if filter.To != nil {
		q = q.Where("l.AppointmentAt IS NOT NULL AND l.AppointmentAt <= ?", *filter.To)
	}
	if filter.CityID != nil {
		q = q.Where("l.CityID = ?", *filter.CityID)
	}
	if filter.LabID != nil {
		q = q.Where("l.LabID = ?", *filter.LabID)
	}
	if filter.ClientID != nil {
		q = q.Where("l.ClientID = ?", *filter.ClientID)
	}
	if filter.ClientTypeID != nil {
		q = q.Where("cm.ClientTypeID = ?", *filter.ClientTypeID)
	}
	return q
}

func (r *dashboardRepository) LabTrackingSummary(filter domain.LabTrackingFilter) (*domain.LabTrackingSummary, error) {
	var totals LabTrackingCountsRow
	if err := r.labTrackingBaseQuery(filter).
		Select(labTrackingCountsSelect).
		Scan(&totals).Error; err != nil {
		return nil, err
	}

	var labRows []labTrackingLabScan
	if err := r.labTrackingBaseQuery(filter).
		Select("l.LabID AS LabID, MAX(lm.LabName) AS LabName, " + labTrackingCountsSelect).
		Group("l.LabID").
		Order("TotalAppointments DESC").
		Scan(&labRows).Error; err != nil {
		return nil, err
	}

	out := &domain.LabTrackingSummary{
		Counts: totals.toDomain(),
		Labs:   make([]domain.LabTrackingLabRow, 0, len(labRows)),
	}
	for _, row := range labRows {
		item := domain.LabTrackingLabRow{LabTrackingCounts: row.LabTrackingCountsRow.toDomain()}
		if row.LabID.Valid {
			id := row.LabID.Int64
			item.LabID = &id
		}
		if row.LabName.Valid {
			item.LabName = row.LabName.String
		}
		out.Labs = append(out.Labs, item)
	}
	return out, nil
}

type dashboardOptionScan struct {
	ID           int64         `gorm:"column:ID"`
	Name         string        `gorm:"column:Name"`
	ClientTypeID sql.NullInt64 `gorm:"column:ClientTypeID"`
}

func mapDashboardOptions(rows []dashboardOptionScan) []domain.DashboardOption {
	out := make([]domain.DashboardOption, 0, len(rows))
	for _, row := range rows {
		opt := domain.DashboardOption{ID: row.ID, Name: row.Name}
		if row.ClientTypeID.Valid {
			v := row.ClientTypeID.Int64
			opt.ClientTypeID = &v
		}
		out = append(out, opt)
	}
	return out
}

func (r *dashboardRepository) LabTrackingFilterOptions() (*domain.LabTrackingFilterOptions, error) {
	leadTable := persistencemodels.Lead{}.TableName()
	cityTable := persistencemodels.CityMaster{}.TableName()
	labTable := persistencemodels.Lab{}.TableName()
	clientTable := persistencemodels.Client{}.TableName()

	// Only cities that actually have leads, so the dropdown stays relevant.
	var cities []dashboardOptionScan
	if err := r.db.Table(cityTable + " AS ctm").
		Select("ctm.CityID AS ID, ctm.CityName AS Name").
		Where("EXISTS (SELECT 1 FROM " + leadTable + " AS l WHERE l.CityID = ctm.CityID AND l.IsDeleted = 0)").
		Order("ctm.CityName ASC").
		Scan(&cities).Error; err != nil {
		return nil, err
	}

	var labs []dashboardOptionScan
	if err := r.db.Table(labTable).
		Select("LabID AS ID, LabName AS Name").
		Order("LabName ASC").
		Scan(&labs).Error; err != nil {
		return nil, err
	}

	var clients []dashboardOptionScan
	if err := r.db.Table(clientTable).
		Select("ClientID AS ID, ClientName AS Name, ClientTypeID AS ClientTypeID").
		Order("ClientName ASC").
		Scan(&clients).Error; err != nil {
		return nil, err
	}

	return &domain.LabTrackingFilterOptions{
		Cities:  mapDashboardOptions(cities),
		Labs:    mapDashboardOptions(labs),
		Clients: mapDashboardOptions(clients),
	}, nil
}

// candidateBaseQuery reuses the candidates list query (joins, IsDeleted and every filter),
// so dashboard counts always match the candidates grid total.
func (r *dashboardRepository) candidateBaseQuery(filter LeadListFilter) *gorm.DB {
	return (&leadRepository{db: r.db}).leadListJoinedQuery(filter)
}

type candidateGroupScan struct {
	LeadStatusID          int8           `gorm:"column:LeadStatusID"`
	IsFit                 *int8          `gorm:"column:IsFit"`
	EmploymentTypeID      *int64         `gorm:"column:EmploymentTypeID"`
	EmploymentTypeName    sql.NullString `gorm:"column:EmploymentTypeName"`
	CandidateCount        int64          `gorm:"column:CandidateCount"`
	CertificatesGenerated int64          `gorm:"column:CertificatesGenerated"`
}

// CandidateGroups counts candidates per status / fitness / employment type. Paging and sorting in filter are ignored.
func (r *dashboardRepository) CandidateGroups(filter LeadListFilter) ([]domain.CandidateGroup, error) {
	groupCols := "l.LeadStatusID, l.IsFit"
	if persistencemodels.HasLeadEmploymentTypeIDColumn() {
		groupCols += ", l.EmploymentTypeID, et.EmploymentTypeName"
	}
	var rows []candidateGroupScan
	if err := r.candidateBaseQuery(filter).
		Select(groupCols + ", COUNT(1) AS CandidateCount, SUM(CASE WHEN l.IsFitCertifiedGenerated = 1 THEN 1 ELSE 0 END) AS CertificatesGenerated").
		Group(groupCols).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.CandidateGroup, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.CandidateGroup{
			LeadStatusID:          row.LeadStatusID,
			IsFit:                 row.IsFit,
			EmploymentTypeID:      row.EmploymentTypeID,
			EmploymentTypeName:    row.EmploymentTypeName.String,
			Count:                 row.CandidateCount,
			CertificatesGenerated: row.CertificatesGenerated,
		})
	}
	return out, nil
}

type candidatePackageScan struct {
	PackageID      int64          `gorm:"column:PackageID"`
	PackageName    sql.NullString `gorm:"column:PackageName"`
	CandidateCount int64          `gorm:"column:CandidateCount"`
}

// CandidatePackageCounts counts candidates per package, largest first.
func (r *dashboardRepository) CandidatePackageCounts(filter LeadListFilter) ([]domain.CandidatePackageCount, error) {
	var rows []candidatePackageScan
	if err := r.candidateBaseQuery(filter).
		Select("l.PackageID, pm.PackageName, COUNT(1) AS CandidateCount").
		Group("l.PackageID, pm.PackageName").
		Order("CandidateCount DESC, l.PackageID ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.CandidatePackageCount, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.CandidatePackageCount{PackageID: row.PackageID, PackageName: row.PackageName.String, Count: row.CandidateCount})
	}
	return out, nil
}

// CandidateLocations lists the state/city pairs that have candidates, for the filter dropdowns.
func (r *dashboardRepository) CandidateLocations(filter LeadListFilter) ([]domain.CandidateLocation, error) {
	var rows []struct {
		StateID   int64  `gorm:"column:StateID"`
		StateName string `gorm:"column:StateName"`
		CityID    int64  `gorm:"column:CityID"`
		CityName  string `gorm:"column:CityName"`
	}
	if err := r.candidateBaseQuery(filter).
		Select("l.StateID, stm.StateName, l.CityID, ctm.CityName").
		Where("stm.StateName IS NOT NULL AND ctm.CityName IS NOT NULL").
		Group("l.StateID, stm.StateName, l.CityID, ctm.CityName").
		Order("stm.StateName ASC, ctm.CityName ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.CandidateLocation, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.CandidateLocation(row))
	}
	return out, nil
}
