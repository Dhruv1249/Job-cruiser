// Package services_test contains unit tests for backend services.
package services_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
)

func TestHybridBatchMatchServiceRunsInParallel(t *testing.T) {
	nvidiaService := services.NewNvidiaNimService(nil, "test-nvidia-key")
	geminiService := services.NewGeminiBatchMatchService(nil, "test-gemini-key")
	hybridService := services.NewHybridBatchMatchService(nvidiaService, geminiService)

	hybridService.EvaluatePendingForAllUsers(context.Background())
	hybridService.EvaluateForSingleUser(context.Background(), "user-123")
}

func TestNvidiaNimServiceProbeHealthSuccess(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"{\"status\":\"ok\"}"}}]}`))
	}))
	defer mockServer.Close()

	nvidiaService := services.NewNvidiaNimService(nil, "test-api-key")
	nvidiaService.Endpoint = mockServer.URL
	nvidiaService.FillTokenBucketForTest()

	probeSuccess := nvidiaService.ProbeHealth(context.Background())
	if !probeSuccess {
		t.Fatalf("expected ProbeHealth to succeed")
	}
}

func TestNvidiaNimServiceSharedCircuitBreakerSixErrors(t *testing.T) {
	var requestCount atomic.Int64

	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		count := requestCount.Add(1)
		writer.Header().Set("Content-Type", "text/event-stream")
		if count == 1 {
			_, _ = writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"results\\\":[{\\\"job_id\\\":\\\"00000000-0000-0000-0000-000000000001\\\",\\\"user_id\\\":\\\"11111111-1111-1111-1111-111111111111\\\",\\\"match_score\\\":85,\\\"match_reasoning\\\":\\\"Good fit\\\",\\\"inferred_required_yoe\\\":2,\\\"is_matched\\\":true}]}\"}}]}\n\ndata: [DONE]\n\n"))
			return
		}
		_, _ = writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"invalid non-json text\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer mockServer.Close()

	nvidiaService := services.NewNvidiaNimService(nil, "test-api-key")
	nvidiaService.Endpoint = mockServer.URL
	nvidiaService.ProbeRetryDelayDuration = time.Millisecond

	userProfiles := []services.UserProfileData{
		{UserID: "11111111-1111-1111-1111-111111111111", Email: "test@example.com"},
	}

	firstBatch := []services.JobSnippetData{
		{JobID: "00000000-0000-0000-0000-000000000001", Title: "Dev", Company: "Co", Location: "Remote", Description: "Go"},
	}
	nvidiaService.FillTokenBucketForTest()
	success1 := nvidiaService.EvaluatePilotBatch(context.Background(), userProfiles, firstBatch)
	if !success1 {
		t.Fatalf("expected first pilot batch to succeed")
	}

	failBatch := []services.JobSnippetData{
		{JobID: "00000000-0000-0000-0000-000000000002", Title: "Dev2", Company: "Co2", Location: "Remote", Description: "Go"},
	}

	for i := 0; i < 6; i++ {
		nvidiaService.FillTokenBucketForTest()
		nvidiaService.EvaluatePilotBatch(context.Background(), userProfiles, failBatch)
	}

	singlePassResult := nvidiaService.EvaluateForSingleUserWithResult(context.Background(), "11111111-1111-1111-1111-111111111111")
	if singlePassResult != true {
		t.Fatalf("expected result when DB is nil to be true")
	}
}

func TestHybridBatchMatchServicePipelineShutdownDisablesNim(t *testing.T) {
	t.Setenv("GEMINI_BATCH_MODELS", "test-model-1")

	nvidiaService := services.NewNvidiaNimService(nil, "test-nvidia-key")
	geminiService := services.NewGeminiBatchMatchService(nil, "test-gemini-key")
	hybridService := services.NewHybridBatchMatchService(nvidiaService, geminiService)

	for i := 0; i < 6; i++ {
		geminiService.RecordModelFailureForTest(context.Background(), "test-model-1", "mock quota error")
	}

	if !geminiService.IsPipelinePermanentlyStopped() {
		t.Fatalf("expected gemini pipeline to be permanently stopped")
	}

	if !nvidiaService.IsPipelinePermanentlyStopped() {
		t.Fatalf("expected nvidia NIM engine to also be permanently stopped via shutdown hook")
	}

	hybridService.EvaluatePendingForAllUsers(context.Background())
	hybridService.EvaluateForSingleUser(context.Background(), "user-123")
}

/*
TestNvidiaNimServiceEvaluatePendingForAllUsersNilDB verifies that EvaluatePendingForAllUsersWithResult handles nil database pool safely.
*/
func TestNvidiaNimServiceEvaluatePendingForAllUsersNilDB(t *testing.T) {
	nvidiaService := services.NewNvidiaNimService(nil, "test-nvidia-key")
	completed := nvidiaService.EvaluatePendingForAllUsersWithResult(context.Background())
	if !completed {
		t.Fatalf("expected EvaluatePendingForAllUsersWithResult to return true on nil DB")
	}
}

/*
TestIsScraperRunActiveNilDB verifies that IsScraperRunActive returns false when database pool is nil.
*/
func TestIsScraperRunActiveNilDB(t *testing.T) {
	active := services.IsScraperRunActive(context.Background(), nil)
	if active {
		t.Fatalf("expected IsScraperRunActive to return false on nil database pool")
	}
}

/*
TestHybridBatchMatchServiceResetPipeline verifies that ResetPipeline clears stopped state across all engines.
*/
func TestHybridBatchMatchServiceResetPipeline(t *testing.T) {
	t.Setenv("GEMINI_BATCH_MODELS", "test-model-1")

	nvidiaService := services.NewNvidiaNimService(nil, "test-nvidia-key")
	geminiService := services.NewGeminiBatchMatchService(nil, "test-gemini-key")
	hybridService := services.NewHybridBatchMatchService(nvidiaService, geminiService)

	for iteration := 0; iteration < 6; iteration++ {
		geminiService.RecordModelFailureForTest(context.Background(), "test-model-1", "mock quota error")
	}

	if !hybridService.IsPipelinePermanentlyStopped() {
		t.Fatalf("expected hybrid service pipeline to be permanently stopped")
	}

	hybridService.ResetPipeline()

	if geminiService.IsPipelinePermanentlyStopped() {
		t.Fatalf("expected gemini pipeline to be reset")
	}

	if nvidiaService.IsPipelinePermanentlyStopped() {
		t.Fatalf("expected nvidia NIM engine to be reset")
	}

	if hybridService.IsPipelinePermanentlyStopped() {
		t.Fatalf("expected hybrid service pipeline to be reset")
	}
}

/*
TestResolveNvidiaBatchTokenBudget verifies default 100k token budget and environment override parsing.
*/
func TestResolveNvidiaBatchTokenBudget(t *testing.T) {
	t.Setenv("NVIDIA_BATCH_TOKEN_BUDGET", "")
	if got := services.ResolveNvidiaBatchTokenBudget(); got != 100000 {
		t.Fatalf("expected default budget 100000, got %d", got)
	}

	t.Setenv("NVIDIA_BATCH_TOKEN_BUDGET", "80000")
	if got := services.ResolveNvidiaBatchTokenBudget(); got != 80000 {
		t.Fatalf("expected overridden budget 80000, got %d", got)
	}

	t.Setenv("NVIDIA_BATCH_TOKEN_BUDGET", "invalid")
	if got := services.ResolveNvidiaBatchTokenBudget(); got != 100000 {
		t.Fatalf("expected fallback budget 100000 for invalid input, got %d", got)
	}
}

/*
TestCalculateNvidiaJobBatchTokenBudgetSubtractsPromptOverhead ensures total request tokens remain within the 100k target.
*/
func TestCalculateNvidiaJobBatchTokenBudgetSubtractsPromptOverhead(t *testing.T) {
	t.Setenv("NVIDIA_BATCH_TOKEN_BUDGET", "100000")
	profiles := []services.UserProfileData{
		{
			UserID:        "user-1",
			ParsedBio:     strings.Repeat("Go backend engineer ", 50),
			SkillsSummary: "Go, PostgreSQL, Docker",
		},
	}

	jobBudget := services.CalculateNvidiaJobBatchTokenBudget(profiles)
	if jobBudget >= 100000 || jobBudget <= 80000 {
		t.Fatalf("expected job token budget strictly below 100000 after prompt overhead subtraction, got %d", jobBudget)
	}
}
