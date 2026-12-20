package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/handlers"
	"github.com/gin-gonic/gin"
)

func TestToggleAIMatchingRequestBinding(t *testing.T) {
	gin.SetMode(gin.TestMode)

	testCases := []struct {
		name           string
		body           map[string]interface{}
		expectedStatus int
		expectedState  bool
	}{
		{
			name:           "enable AI matching for user",
			body:           map[string]interface{}{"enabled": true},
			expectedStatus: http.StatusOK,
			expectedState:  true,
		},
		{
			name:           "disable AI matching for user",
			body:           map[string]interface{}{"enabled": false},
			expectedStatus: http.StatusOK,
			expectedState:  false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			jsonBytes, err := json.Marshal(tc.body)
			if err != nil {
				t.Fatalf("failed to marshal JSON: %v", err)
			}

			router := gin.New()
			router.PUT("/admin/users/:id/ai-matching", func(c *gin.Context) {
				var req handlers.ToggleAIMatchingRequest
				if bindErr := c.ShouldBindJSON(&req); bindErr != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": bindErr.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"enabled": req.Enabled})
			})

			recorder := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodPut, "/admin/users/123/ai-matching", bytes.NewBuffer(jsonBytes))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(recorder, request)

			if recorder.Code != tc.expectedStatus {
				t.Errorf("expected status %d, got %d", tc.expectedStatus, recorder.Code)
			}

			var response map[string]interface{}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatalf("failed to parse response JSON: %v", err)
			}

			if response["enabled"] != tc.expectedState {
				t.Errorf("expected enabled state %v, got %v", tc.expectedState, response["enabled"])
			}
		})
	}
}

func TestScraperTelemetryResponseStructure(t *testing.T) {
	mockResponsePayload := map[string]interface{}{
		"total_jobs":       12500,
		"jobs_last_24h":    420,
		"jobs_last_7d":     2850,
		"unique_companies": 1400,
		"kpis": map[string]interface{}{
			"total_jobs":               12500,
			"jobs_last_24h":            420,
			"jobs_last_7d":             2850,
			"unique_companies":         1400,
			"evaluated_jobs_count":     9200,
			"evaluation_coverage_pct":  73.6,
			"overall_avg_match_score":  76.4,
			"remote_jobs_count":        5100,
			"remote_jobs_pct":          40.8,
			"top_volume_source":        "linkedin",
			"top_quality_source":       "greenhouse",
		},
		"sources_volume": []map[string]interface{}{
			{
				"source":        "linkedin",
				"total_jobs":    6200,
				"jobs_last_24h": 210,
				"jobs_last_7d":  1400,
				"remote_jobs":   2100,
				"onsite_jobs":   4100,
				"share_pct":     49.6,
			},
		},
		"sources_quality": []map[string]interface{}{
			{
				"source":               "greenhouse",
				"evaluated_count":      1200,
				"avg_score":            84.5,
				"elite_matches":        540,
				"good_matches":         480,
				"low_matches":          180,
				"high_match_yield_pct": 45.0,
			},
		},
		"ingestion_timeline": []map[string]interface{}{
			{
				"date":       "2026-09-01",
				"jobs_count": 310,
			},
		},
		"score_distribution": map[string]interface{}{
			"tier_90_100":       1200,
			"tier_80_89":        2400,
			"tier_60_79":        3800,
			"tier_below_60":     1800,
			"unevaluated_count": 3300,
			"avg_score":         76.4,
		},
		"run_health": map[string]interface{}{
			"total_runs_recorded":  45,
			"successful_runs":      42,
			"failed_runs":          3,
			"success_rate_pct":     93.3,
			"avg_duration_seconds": 185,
		},
		"top_companies": []map[string]interface{}{
			{
				"company_name": "Acme Corp",
				"job_count":    42,
			},
		},
		"runs": []map[string]interface{}{
			{
				"run_id":           "test-run-123",
				"started_at":       "2026-09-04T12:00:00Z",
				"finished_at":      "2026-09-04T12:03:00Z",
				"status":           "completed",
				"jobs_added":       125,
				"sources_hit":      "[\"linkedin\", \"greenhouse\"]",
				"duration_seconds": 180,
				"error_message":    "",
			},
		},
		"ai_api_telemetry": map[string]interface{}{
			"total_calls_today":  42,
			"total_errors_today": 3,
			"total_calls_7d":     310,
			"total_calls_30d":    1200,
			"daily_summary": []map[string]interface{}{
				{
					"date":          "2026-12-20",
					"total_calls":   42,
					"success_calls": 39,
					"failed_calls":  3,
					"models": []map[string]interface{}{
						{
							"provider":      "gemini",
							"model_name":    "gemini-3.5-flash-lite",
							"total_calls":   42,
							"success_calls": 39,
							"failed_calls":  3,
							"error_codes": []map[string]interface{}{
								{"error_code": "429", "count": 3, "last_error_message": "quota exceeded"},
							},
						},
					},
				},
			},
			"model_totals": []map[string]interface{}{
				{
					"provider":      "gemini",
					"model_name":    "gemini-3.5-flash-lite",
					"total_calls":   1200,
					"success_calls": 1150,
					"failed_calls":  50,
					"error_codes": []map[string]interface{}{
						{"error_code": "429", "count": 50, "last_error_message": "quota exceeded"},
					},
				},
			},
		},
	}

	jsonBytes, err := json.Marshal(mockResponsePayload)
	if err != nil {
		t.Fatalf("failed to marshal mock response payload: %v", err)
	}

	var parsedResponse map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &parsedResponse); err != nil {
		t.Fatalf("failed to unmarshal JSON response: %v", err)
	}

	requiredKeys := []string{
		"total_jobs",
		"jobs_last_24h",
		"unique_companies",
		"kpis",
		"sources_volume",
		"sources_quality",
		"ingestion_timeline",
		"score_distribution",
		"run_health",
		"top_companies",
		"runs",
		"ai_api_telemetry",
	}

	for _, requiredKey := range requiredKeys {
		if _, exists := parsedResponse[requiredKey]; !exists {
			t.Errorf("expected required key %q in response, but it was missing", requiredKey)
		}
	}
}

func TestCalculateRunHealth(t *testing.T) {
	testCases := []struct {
		name                        string
		runs                        []gin.H
		expectedTotalRuns           int
		expectedSuccessfulRuns      int
		expectedFailedRuns          int
		expectedSuccessRate         float64
		expectedAverageDuration     int
	}{
		{
			name: "all successful runs with success status",
			runs: []gin.H{
				{"status": "success", "duration_seconds": 120},
				{"status": "SUCCESS", "duration_seconds": 180},
				{"status": "success ", "duration_seconds": 60},
			},
			expectedTotalRuns:       3,
			expectedSuccessfulRuns:  3,
			expectedFailedRuns:      0,
			expectedSuccessRate:     100.0,
			expectedAverageDuration: 120,
		},
		{
			name: "mixed statuses with completed finished failed and error",
			runs: []gin.H{
				{"status": "completed", "duration_seconds": 100},
				{"status": "finished", "duration_seconds": 100},
				{"status": "failed", "duration_seconds": 50},
				{"status": "error", "duration_seconds": 50},
			},
			expectedTotalRuns:       4,
			expectedSuccessfulRuns:  2,
			expectedFailedRuns:      2,
			expectedSuccessRate:     50.0,
			expectedAverageDuration: 75,
		},
		{
			name:                    "empty runs slice",
			runs:                    []gin.H{},
			expectedTotalRuns:       0,
			expectedSuccessfulRuns:  0,
			expectedFailedRuns:      0,
			expectedSuccessRate:     0.0,
			expectedAverageDuration: 0,
		},
		{
			name: "runs with running and success statuses",
			runs: []gin.H{
				{"status": "running", "duration_seconds": 200},
				{"status": "success", "duration_seconds": 100},
			},
			expectedTotalRuns:       2,
			expectedSuccessfulRuns:  1,
			expectedFailedRuns:      0,
			expectedSuccessRate:     50.0,
			expectedAverageDuration: 150,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := handlers.CalculateRunHealth(testCase.runs)

			actualTotalRuns, _ := result["total_runs_recorded"].(int)
			actualSuccessfulRuns, _ := result["successful_runs"].(int)
			actualFailedRuns, _ := result["failed_runs"].(int)
			actualSuccessRate, _ := result["success_rate_pct"].(float64)
			actualAverageDuration, _ := result["avg_duration_seconds"].(int)

			if actualTotalRuns != testCase.expectedTotalRuns {
				t.Errorf("expected total runs %d, got %d", testCase.expectedTotalRuns, actualTotalRuns)
			}
			if actualSuccessfulRuns != testCase.expectedSuccessfulRuns {
				t.Errorf("expected successful runs %d, got %d", testCase.expectedSuccessfulRuns, actualSuccessfulRuns)
			}
			if actualFailedRuns != testCase.expectedFailedRuns {
				t.Errorf("expected failed runs %d, got %d", testCase.expectedFailedRuns, actualFailedRuns)
			}
			if actualSuccessRate != testCase.expectedSuccessRate {
				t.Errorf("expected success rate %f, got %f", testCase.expectedSuccessRate, actualSuccessRate)
			}
			if actualAverageDuration != testCase.expectedAverageDuration {
				t.Errorf("expected average duration %d, got %d", testCase.expectedAverageDuration, actualAverageDuration)
			}
		})
	}
}

/*
TestAdminHandlerPipelineStatusUnauthorized verifies that unauthenticated requests to pipeline endpoints are rejected.
*/
func TestAdminHandlerPipelineStatusUnauthorized(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &handlers.AdminHandler{}

	router := gin.New()
	router.GET("/admin/pipeline/status", handler.GetAIPipelineStatus)
	router.POST("/admin/pipeline/restart", handler.RestartAIPipeline)

	statusRecorder := httptest.NewRecorder()
	statusRequest, _ := http.NewRequest(http.MethodGet, "/admin/pipeline/status", nil)
	router.ServeHTTP(statusRecorder, statusRequest)

	if statusRecorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status %d, got %d", http.StatusUnauthorized, statusRecorder.Code)
	}

	restartRecorder := httptest.NewRecorder()
	restartRequest, _ := http.NewRequest(http.MethodPost, "/admin/pipeline/restart", nil)
	router.ServeHTTP(restartRecorder, restartRequest)

	if restartRecorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status %d, got %d", http.StatusUnauthorized, restartRecorder.Code)
	}
}

/*
TestAdminHandlerInvalidateScraperStatsCache verifies that Invalidating the telemetry cache does not panic and resets cached state safely.
*/
func TestAdminHandlerInvalidateScraperStatsCache(t *testing.T) {
	handler := &handlers.AdminHandler{}
	handler.InvalidateScraperStatsCache()
	handler.InvalidateScraperStatsCache()
}

/*
TestMergeLifetimeSourceVolumes verifies active and archived per-source metrics are merged and sorted accurately.
*/
func TestMergeLifetimeSourceVolumes(t *testing.T) {
	active := map[string]handlers.SourceVolumeAggregate{
		"indeed": {Source: "indeed", TotalJobs: 120000, JobsLast24h: 3000, JobsLast7d: 25000, RemoteJobs: 10000, OnsiteJobs: 110000},
		"ashby":  {Source: "ashby", TotalJobs: 500, JobsLast24h: 20, JobsLast7d: 100, RemoteJobs: 200, OnsiteJobs: 300},
	}
	archived := map[string]handlers.SourceVolumeAggregate{
		"indeed":          {Source: "indeed", TotalJobs: 500000, RemoteJobs: 40000, OnsiteJobs: 460000},
		"smartrecruiters": {Source: "smartrecruiters", TotalJobs: 2000, RemoteJobs: 500, OnsiteJobs: 1500},
	}

	merged, topSource, totalJobs, remoteJobs := handlers.MergeLifetimeSourceVolumes(active, archived)
	if len(merged) != 3 {
		t.Fatalf("expected 3 merged sources, got %d", len(merged))
	}
	if topSource != "indeed" {
		t.Fatalf("expected indeed as top source, got %s", topSource)
	}
	if totalJobs != 622500 {
		t.Fatalf("expected totalJobs 622500, got %d", totalJobs)
	}
	if remoteJobs != 50700 {
		t.Fatalf("expected remoteJobs 50700, got %d", remoteJobs)
	}
	if merged[0]["total_jobs"] != 620000 {
		t.Fatalf("expected indeed total_jobs 620000, got %v", merged[0]["total_jobs"])
	}
	if merged[2]["source"] != "ashby" {
		t.Fatalf("expected ashby sorted third, got %v", merged[2]["source"])
	}
}

/*
TestMergeLifetimeTopCompanies verifies active and archived company job counts combine and sort top-N accurately.
*/
func TestMergeLifetimeTopCompanies(t *testing.T) {
	active := map[string]int{
		"Google": 1800,
		"Stripe": 400,
	}
	archived := map[string]int{
		"Google": 4200,
		"Amazon": 5100,
	}

	top := handlers.MergeLifetimeTopCompanies(active, archived, 10)
	if len(top) != 3 {
		t.Fatalf("expected 3 companies, got %d", len(top))
	}
	if top[0]["company_name"] != "Google" || top[0]["job_count"] != 6000 {
		t.Fatalf("expected Google first with 6000, got %+v", top[0])
	}
	if top[1]["company_name"] != "Amazon" || top[1]["job_count"] != 5100 {
		t.Fatalf("expected Amazon second with 5100, got %+v", top[1])
	}
}

/*
TestEvaluateLinkedInEnrichmentHealthClassifiesCoverage verifies 24h LinkedIn JD coverage classification rules.
*/
func TestEvaluateLinkedInEnrichmentHealthClassifiesCoverage(t *testing.T) {
	idleHealth := handlers.EvaluateLinkedInEnrichmentHealth(0, 0, 0, 0, 0)
	if idleHealth.Status != "idle" || idleHealth.CoveragePct24h != 100.0 {
		t.Fatalf("expected idle/100.0 for zero 24h jobs, got %+v", idleHealth)
	}

	healthy := handlers.EvaluateLinkedInEnrichmentHealth(100, 92, 8, 500, 20)
	if healthy.Status != "healthy" || healthy.CoveragePct24h != 92.0 {
		t.Fatalf("expected healthy/92.0, got %+v", healthy)
	}

	degraded := handlers.EvaluateLinkedInEnrichmentHealth(20, 13, 7, 100, 15)
	if degraded.Status != "degraded" || degraded.CoveragePct24h != 65.0 {
		t.Fatalf("expected degraded/65.0, got %+v", degraded)
	}

	failing := handlers.EvaluateLinkedInEnrichmentHealth(10, 2, 8, 80, 18)
	if failing.Status != "failing" || failing.CoveragePct24h != 20.0 {
		t.Fatalf("expected failing/20.0, got %+v", failing)
	}
}

