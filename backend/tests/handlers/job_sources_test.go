package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/handlers"
	"github.com/gin-gonic/gin"
)

/*
TestFormatJobSourceLabel verifies display formatting for known and newly discovered source keys.
*/
func TestFormatJobSourceLabel(t *testing.T) {
	testCases := []struct {
		raw      string
		expected string
	}{
		{raw: "linkedin", expected: "LinkedIn"},
		{raw: "  LINKEDIN  ", expected: "LinkedIn"},
		{raw: "oracle_cloud", expected: "Oracle Cloud HCM"},
		{raw: "google_careers", expected: "Google Careers"},
		{raw: "yc_startup", expected: "YC Startups"},
		{raw: "hn_hiring", expected: "Hacker News"},
		{raw: "remoteok", expected: "RemoteOK"},
		{raw: "weworkremotely", expected: "WeWorkRemotely"},
		{raw: "smartrecruiters", expected: "SmartRecruiters"},
		{raw: "icims", expected: "iCIMS"},
		{raw: "successfactors", expected: "SAP SuccessFactors"},
		{raw: "breezy", expected: "BreezyHR"},
		{raw: "microsoft", expected: "Microsoft"},
		{raw: "workable", expected: "Workable"},
		{raw: "rippling", expected: "Rippling"},
		{raw: "remotive", expected: "Remotive"},
		{raw: "arbeitnow", expected: "Arbeitnow"},
		{raw: "jobicy", expected: "Jobicy"},
		{raw: "working_nomads", expected: "Working Nomads"},
		{raw: "direct_careers", expected: "Direct Careers"},
		{raw: "wellfound", expected: "Wellfound"},
		{raw: "builtin_nyc", expected: "Builtin Nyc"},
		{raw: "levels-fyi", expected: "Levels Fyi"},
		{raw: "", expected: "Unknown"},
	}

	for _, tc := range testCases {
		t.Run(tc.raw, func(t *testing.T) {
			actual := handlers.FormatJobSourceLabel(tc.raw)
			if actual != tc.expected {
				t.Errorf("FormatJobSourceLabel(%q) = %q, want %q", tc.raw, actual, tc.expected)
			}
		})
	}
}

/*
TestBuildJobSourceUpsertArgs verifies source key normalization, case-folding, and deterministic ordering for bulk upserts.
*/
func TestBuildJobSourceUpsertArgs(t *testing.T) {
	testCases := []struct {
		name           string
		input          map[string]int
		expectedKeys   []string
		expectedCounts []int64
	}{
		{
			name:           "nil map returns empty slices",
			input:          nil,
			expectedKeys:   []string{},
			expectedCounts: []int64{},
		},
		{
			name: "filters empty and zero-count entries while merging case variants",
			input: map[string]int{
				"Greenhouse": 12,
				"greenhouse": 8,
				" lever ":    5,
				"ashby":      0,
				"":           4,
				"   ":        3,
				"microsoft":  -2,
				"workable":   7,
			},
			expectedKeys:   []string{"greenhouse", "lever", "workable"},
			expectedCounts: []int64{20, 5, 7},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			keys, counts := handlers.BuildJobSourceUpsertArgs(tc.input)
			if len(keys) != len(tc.expectedKeys) || len(counts) != len(tc.expectedCounts) {
				t.Fatalf("got (%v, %v), want (%v, %v)", keys, counts, tc.expectedKeys, tc.expectedCounts)
			}
			for i := range keys {
				if keys[i] != tc.expectedKeys[i] || counts[i] != tc.expectedCounts[i] {
					t.Errorf("index %d: got (%q, %d), want (%q, %d)", i, keys[i], counts[i], tc.expectedKeys[i], tc.expectedCounts[i])
				}
			}
		})
	}
}

/*
TestGetJobSourcesEndpoint verifies JSON response shape, label enrichment, empty handling, and error responses.
*/
func TestGetJobSourcesEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns formatted sources sorted from store", func(t *testing.T) {
		handler := &handlers.JobHandler{
			FetchSources: func(ctx context.Context) ([]handlers.JobSourceOption, error) {
				return []handlers.JobSourceOption{
					{Key: "linkedin", TotalJobs: 3500},
					{Key: "new_ai_board", TotalJobs: 42},
					{Key: "all", TotalJobs: 9999},
					{Key: "", TotalJobs: 10},
				}, nil
			},
		}

		router := gin.New()
		router.GET("/api/jobs/sources", handler.GetJobSources)

		req := httptest.NewRequest(http.MethodGet, "/api/jobs/sources", nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)

		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", recorder.Code)
		}

		var body struct {
			Sources []handlers.JobSourceOption `json:"sources"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to parse response: %v", err)
		}

		if len(body.Sources) != 2 {
			t.Fatalf("expected 2 filtered sources, got %d: %+v", len(body.Sources), body.Sources)
		}
		if body.Sources[0].Key != "linkedin" || body.Sources[0].Label != "LinkedIn" || body.Sources[0].TotalJobs != 3500 {
			t.Errorf("unexpected first source: %+v", body.Sources[0])
		}
		if body.Sources[1].Key != "new_ai_board" || body.Sources[1].Label != "New Ai Board" || body.Sources[1].TotalJobs != 42 {
			t.Errorf("unexpected second source: %+v", body.Sources[1])
		}
	})

	t.Run("returns empty array when no sources exist", func(t *testing.T) {
		handler := &handlers.JobHandler{
			FetchSources: func(ctx context.Context) ([]handlers.JobSourceOption, error) {
				return nil, nil
			},
		}

		router := gin.New()
		router.GET("/api/jobs/sources", handler.GetJobSources)

		req := httptest.NewRequest(http.MethodGet, "/api/jobs/sources", nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)

		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", recorder.Code)
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
			t.Fatalf("failed to parse response: %v", err)
		}
		sourcesList, ok := raw["sources"].([]interface{})
		if !ok || len(sourcesList) != 0 {
			t.Fatalf("expected empty sources array, got %v", raw["sources"])
		}
	})

	t.Run("returns 500 when source lookup fails", func(t *testing.T) {
		handler := &handlers.JobHandler{
			FetchSources: func(ctx context.Context) ([]handlers.JobSourceOption, error) {
				return nil, errors.New("db unavailable")
			},
		}

		router := gin.New()
		router.GET("/api/jobs/sources", handler.GetJobSources)

		req := httptest.NewRequest(http.MethodGet, "/api/jobs/sources", nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)

		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", recorder.Code)
		}
	})
}
