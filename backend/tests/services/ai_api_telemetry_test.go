package services_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
	"google.golang.org/genai"
)

/*
TestClassifyAIErrorCode verifies HTTP status extraction, genai.APIError handling, timeout classification, and fallback labels.
*/
func TestClassifyAIErrorCode(t *testing.T) {
	testCases := []struct {
		name         string
		statusCode   int
		err          error
		expectedCode string
	}{
		{
			name:         "nil error with 200 OK returns empty code",
			statusCode:   http.StatusOK,
			err:          nil,
			expectedCode: "",
		},
		{
			name:         "explicit HTTP 429 status takes priority",
			statusCode:   http.StatusTooManyRequests,
			err:          errors.New("rate limit exceeded"),
			expectedCode: "429",
		},
		{
			name:         "explicit HTTP 404 status",
			statusCode:   http.StatusNotFound,
			err:          errors.New("page not found"),
			expectedCode: "404",
		},
		{
			name:         "genai APIError extracts numeric code",
			statusCode:   0,
			err:          genai.APIError{Code: 503, Status: "UNAVAILABLE", Message: "high demand"},
			expectedCode: "503",
		},
		{
			name:         "wrapped genai APIError extracts numeric code",
			statusCode:   0,
			err:          fmt.Errorf("gemini generation failed: %w", genai.APIError{Code: 429, Status: "RESOURCE_EXHAUSTED"}),
			expectedCode: "429",
		},
		{
			name:         "deadline exceeded classifies as TIMEOUT",
			statusCode:   0,
			err:          fmt.Errorf("request aborted: %w", context.DeadlineExceeded),
			expectedCode: "TIMEOUT",
		},
		{
			name:         "message containing HTTP 502 classifies as 502",
			statusCode:   0,
			err:          errors.New("NVIDIA API error HTTP 502: bad gateway"),
			expectedCode: "502",
		},
		{
			name:         "message containing RESOURCE_EXHAUSTED classifies as 429",
			statusCode:   0,
			err:          errors.New("Error 429, Status: RESOURCE_EXHAUSTED"),
			expectedCode: "429",
		},
		{
			name:         "generic connection failure classifies as NETWORK_ERROR",
			statusCode:   0,
			err:          errors.New("dial tcp: connection refused"),
			expectedCode: "NETWORK_ERROR",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualCode := services.ClassifyAIErrorCode(testCase.statusCode, testCase.err)
			if actualCode != testCase.expectedCode {
				t.Fatalf("ClassifyAIErrorCode(%d, %v) = %q; expected %q",
					testCase.statusCode, testCase.err, actualCode, testCase.expectedCode)
			}
		})
	}
}

/*
TestBuildAIAPITelemetrySummary verifies daily grouping, per-model call aggregation, error code attachment, and 7d/today rollups.
*/
func TestBuildAIAPITelemetrySummary(t *testing.T) {
	istLocation := time.FixedZone("IST", 5*3600+30*60)
	referenceNow := time.Date(2026, 12, 20, 23, 30, 0, 0, istLocation)

	dailyRecords := []services.AIAPIDailyMetricRow{
		{
			MetricDate:   "2026-12-20",
			Provider:     "gemini",
			ModelName:    "gemini-3.5-flash-lite",
			TotalCalls:   25,
			SuccessCalls: 22,
			FailedCalls:  3,
		},
		{
			MetricDate:   "2026-12-20",
			Provider:     "nvidia_nim",
			ModelName:    "minimaxai/minimax-m3.1-flash",
			TotalCalls:   4,
			SuccessCalls: 0,
			FailedCalls:  4,
		},
		{
			MetricDate:   "2026-12-18",
			Provider:     "nvidia_nim",
			ModelName:    "minimaxai/minimax-m3.1-flash",
			TotalCalls:   40,
			SuccessCalls: 39,
			FailedCalls:  1,
		},
		{
			MetricDate:   "2026-12-01",
			Provider:     "gemini",
			ModelName:    "gemini-3.1-flash-lite",
			TotalCalls:   10,
			SuccessCalls: 10,
			FailedCalls:  0,
		},
	}

	errorRecords := []services.AIAPIDailyErrorRow{
		{
			MetricDate:       "2026-12-20",
			Provider:         "gemini",
			ModelName:        "gemini-3.5-flash-lite",
			ErrorCode:        "429",
			ErrorCount:       2,
			LastErrorMessage: "quota exceeded",
		},
		{
			MetricDate:       "2026-12-20",
			Provider:         "gemini",
			ModelName:        "gemini-3.5-flash-lite",
			ErrorCode:        "503",
			ErrorCount:       1,
			LastErrorMessage: "high demand",
		},
		{
			MetricDate:       "2026-12-20",
			Provider:         "nvidia_nim",
			ModelName:        "minimaxai/minimax-m3.1-flash",
			ErrorCode:        "TIMEOUT",
			ErrorCount:       4,
			LastErrorMessage: "context deadline exceeded",
		},
		{
			MetricDate:       "2026-12-18",
			Provider:         "nvidia_nim",
			ModelName:        "minimaxai/minimax-m3.1-flash",
			ErrorCode:        "429",
			ErrorCount:       1,
			LastErrorMessage: "too many requests",
		},
	}

	summary := services.BuildAIAPITelemetrySummary(dailyRecords, errorRecords, referenceNow)

	if summary.TotalCallsToday != 29 {
		t.Fatalf("expected TotalCallsToday=29, got %d", summary.TotalCallsToday)
	}
	if summary.TotalErrorsToday != 7 {
		t.Fatalf("expected TotalErrorsToday=7, got %d", summary.TotalErrorsToday)
	}
	if summary.TotalCalls7d != 69 {
		t.Fatalf("expected TotalCalls7d=69, got %d", summary.TotalCalls7d)
	}
	if summary.TotalCalls30d != 79 {
		t.Fatalf("expected TotalCalls30d=79, got %d", summary.TotalCalls30d)
	}

	if len(summary.DailySummary) != 3 {
		t.Fatalf("expected 3 daily entries, got %d", len(summary.DailySummary))
	}
	if summary.DailySummary[0].Date != "2026-12-20" || summary.DailySummary[0].TotalCalls != 29 {
		t.Fatalf("expected most recent day 2026-12-20 first with 29 calls, got %+v", summary.DailySummary[0])
	}
	if len(summary.DailySummary[0].Models) != 2 {
		t.Fatalf("expected 2 models on 2026-12-20, got %d", len(summary.DailySummary[0].Models))
	}
	if len(summary.DailySummary[0].Models[0].ErrorCodes) != 2 {
		t.Fatalf("expected 2 error codes for gemini-3.5-flash-lite on 2026-12-20, got %+v", summary.DailySummary[0].Models[0].ErrorCodes)
	}
	if len(summary.ModelTotals) != 3 {
		t.Fatalf("expected 3 model totals, got %d", len(summary.ModelTotals))
	}
	if summary.ModelTotals[0].ModelName != "minimaxai/minimax-m3.1-flash" || summary.ModelTotals[0].TotalCalls != 44 {
		t.Fatalf("expected top model minimaxai/minimax-m3.1-flash with 44 calls, got %+v", summary.ModelTotals[0])
	}
	if len(summary.ModelTotals[0].ErrorCodes) != 2 {
		t.Fatalf("expected aggregated TIMEOUT and 429 error codes on minimax model total, got %+v", summary.ModelTotals[0].ErrorCodes)
	}
}

/*
TestRecordAIAPICallNilDatabaseNoOp ensures telemetry recording safely no-ops when no database pool is configured.
*/
func TestRecordAIAPICallNilDatabaseNoOp(t *testing.T) {
	services.RecordAIAPICall(context.Background(), nil, "gemini", "gemini-3.5-flash-lite", 0, nil)
	services.RecordAIAPICall(context.Background(), nil, "nvidia_nim", "minimaxai/minimax-m3.1-flash", 429, errors.New("rate limited"))
}
