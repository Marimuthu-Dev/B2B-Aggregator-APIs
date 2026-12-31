package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"b2b-diagnostic-aggregator/apis/internal/repository"
	"b2b-diagnostic-aggregator/apis/internal/timeutil"
	"b2b-diagnostic-aggregator/apis/pkg/utils"

	"github.com/gin-gonic/gin"
)

func TestParseLabTrackingFilter_DatesAndFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("valid custom date range in IST", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/dashboard/lab-tracking?fromDate=2026-10-24&toDate=2026-10-25&cityId=2&labId=3&clientId=4&clientTypeId=1", nil)

		filter, err := parseLabTrackingFilter(c)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if filter.From == nil || filter.To == nil {
			t.Fatalf("expected From and To to be set, got From=%v, To=%v", filter.From, filter.To)
		}

		loc := timeutil.ISTLocation()
		expectedFrom := time.Date(2026, 10, 24, 0, 0, 0, 0, loc)
		expectedTo := time.Date(2026, 10, 25, 23, 59, 59, 999999999, loc)

		if !filter.From.Equal(expectedFrom) {
			t.Errorf("From = %v, want %v", filter.From, expectedFrom)
		}
		if !filter.To.Equal(expectedTo) {
			t.Errorf("To = %v, want %v", filter.To, expectedTo)
		}
		if filter.CityID == nil || *filter.CityID != 2 {
			t.Errorf("CityID = %v, want 2", filter.CityID)
		}
		if filter.LabID == nil || *filter.LabID != 3 {
			t.Errorf("LabID = %v, want 3", filter.LabID)
		}
		if filter.ClientID == nil || *filter.ClientID != 4 {
			t.Errorf("ClientID = %v, want 4", filter.ClientID)
		}
		if filter.ClientTypeID == nil || *filter.ClientTypeID != 1 {
			t.Errorf("ClientTypeID = %v, want 1", filter.ClientTypeID)
		}
	})

	t.Run("empty filters allow all", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/dashboard/lab-tracking", nil)

		filter, err := parseLabTrackingFilter(c)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if filter.From != nil || filter.To != nil {
			t.Errorf("expected From and To nil, got From=%v, To=%v", filter.From, filter.To)
		}
	})

	t.Run("invalid date format returns error", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/dashboard/lab-tracking?fromDate=24-10-2026", nil)

		_, err := parseLabTrackingFilter(c)
		if err == nil {
			t.Fatal("expected error for non YYYY-MM-DD date")
		}
	})

	t.Run("fromDate after toDate returns error", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/dashboard/lab-tracking?fromDate=2026-10-26&toDate=2026-10-25", nil)

		_, err := parseLabTrackingFilter(c)
		if err == nil {
			t.Fatal("expected error when fromDate > toDate")
		}
	})
}

func TestCandidateSummaryFilter_Scope(t *testing.T) {
	gin.SetMode(gin.TestMode)

	newCtx := func(query string, userID int64, userType int) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/dashboard/candidate-summary"+query, nil)
		c.Set("userId", userID)
		c.Set("userType", userType)
		return c
	}

	t.Run("ops user filters are passed through", func(t *testing.T) {
		f, ok := candidateSummaryFilter(newCtx("?clientId=4&storeMasterId=5&stateId=6&cityId=7", 1, utils.UserTypeEmployee))
		if !ok || f.ClientID == nil || *f.ClientID != 4 || f.StoreMasterID == nil || *f.StoreMasterID != 5 ||
			f.StateID == nil || *f.StateID != 6 || f.CityID == nil || *f.CityID != 7 {
			t.Fatalf("ok=%v filter=%+v", ok, f)
		}
	})
	t.Run("ops user without filters counts everything", func(t *testing.T) {
		f, ok := candidateSummaryFilter(newCtx("", 1, utils.UserTypeEmployee))
		if !ok || f != (repository.LeadListFilter{}) {
			t.Fatalf("ok=%v filter=%+v", ok, f)
		}
	})
	t.Run("client cannot read another client", func(t *testing.T) {
		f, ok := candidateSummaryFilter(newCtx("?clientId=4", 99, utils.UserTypeClient))
		if !ok || f.ClientID == nil || *f.ClientID != 99 {
			t.Fatalf("ok=%v filter=%+v", ok, f)
		}
	})
	t.Run("lab is scoped to itself", func(t *testing.T) {
		f, ok := candidateSummaryFilter(newCtx("?labId=4", 77, utils.UserTypeLab))
		if !ok || f.LabID == nil || *f.LabID != 77 {
			t.Fatalf("ok=%v filter=%+v", ok, f)
		}
	})
	t.Run("store is scoped to itself", func(t *testing.T) {
		f, ok := candidateSummaryFilter(newCtx("?storeMasterId=4&clientId=4", 55, utils.UserTypeStore))
		if !ok || f.ClientID != nil || f.StoreMasterID == nil || *f.StoreMasterID != 55 {
			t.Fatalf("ok=%v filter=%+v", ok, f)
		}
	})
	t.Run("client without a user id is rejected", func(t *testing.T) {
		if _, ok := candidateSummaryFilter(newCtx("", 0, utils.UserTypeClient)); ok {
			t.Fatal("expected rejection")
		}
	})
	t.Run("invalid id is rejected", func(t *testing.T) {
		if _, ok := candidateSummaryFilter(newCtx("?stateId=abc", 1, utils.UserTypeEmployee)); ok {
			t.Fatal("expected rejection")
		}
	})
}
