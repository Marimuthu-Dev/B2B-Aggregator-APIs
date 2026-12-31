package repository

import (
	"strings"
	"testing"

	persistencemodels "b2b-diagnostic-aggregator/apis/internal/persistence/models"

	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Every dashboard query must share the grid's WHERE clause, return aggregates, and never page (the 1,000-row cap bug).
func TestCandidateSummaryQueries_SQL(t *testing.T) {
	prev := persistencemodels.Schema()
	t.Cleanup(func() { persistencemodels.SetSchema(prev) })

	for _, schema := range []string{"MediAdmin", "MedLyfe"} {
		t.Run(schema, func(t *testing.T) {
			persistencemodels.SetSchema(schema)
			db, err := gorm.Open(sqlserver.New(sqlserver.Config{DSN: "sqlserver://x:x@127.0.0.1:1?database=x"}),
				&gorm.Config{DryRun: true, DisableAutomaticPing: true, Logger: logger.Discard})
			if err != nil {
				t.Fatal(err)
			}
			var queries []string
			if err := db.Callback().Query().After("gorm:query").Register("capture_query", func(tx *gorm.DB) {
				queries = append(queries, tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...))
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Row().After("gorm:row").Register("capture_row", func(tx *gorm.DB) {
				queries = append(queries, tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...))
			}); err != nil {
				t.Fatal(err)
			}

			repo := &dashboardRepository{db: db}
			clientID, stateID, cityID := int64(4), int32(6), int32(7)
			filter := LeadListFilter{ClientID: &clientID, StateID: &stateID, CityID: &cityID}
			// DryRun has no rows to scan, so only the generated SQL is checked.
			_, _ = repo.CandidateGroups(filter)
			_, _ = repo.CandidatePackageCounts(filter)
			_, _ = repo.CandidateLocations(filter)

			if len(queries) != 3 {
				t.Fatalf("captured %d queries, want 3: %v", len(queries), queries)
			}
			for _, q := range queries {
				for _, want := range []string{schema + ".tbl_Leads AS l", "l.IsDeleted = 0", "l.ClientID = 4", "l.StateID = 6", "l.CityID = 7", "GROUP BY"} {
					if !strings.Contains(q, want) {
						t.Errorf("missing %q in: %s", want, q)
					}
				}
				for _, bad := range []string{"OFFSET", "FETCH NEXT", "TOP ", "l.*"} {
					if strings.Contains(q, bad) {
						t.Errorf("unexpected %q in: %s", bad, q)
					}
				}
			}
			if got := strings.Contains(queries[0], "EmploymentTypeID"); got != (schema == "MedLyfe") {
				t.Errorf("EmploymentTypeID present = %v for schema %s", got, schema)
			}
		})
	}
}
