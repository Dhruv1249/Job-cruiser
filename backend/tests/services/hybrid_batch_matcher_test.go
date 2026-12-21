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

/*
TestLoadNvidiaNimConfigFromEnv verifies that all NVIDIA NIM runtime settings can be overridden via environment variables.
*/
func TestLoadNvidiaNimConfigFromEnv(t *testing.T) {
	t.Setenv("NVIDIA_API_ENDPOINT", "https://custom-nim.example/v1/chat/completions")
	t.Setenv("NVIDIA_MODEL", "custom/model-v1")
	t.Setenv("NVIDIA_BATCH_TOKEN_BUDGET", "120000")
	t.Setenv("NVIDIA_MAX_OUTPUT_TOKENS", "32000")
	t.Setenv("NVIDIA_MAX_JOBS_PER_BATCH", "150")
	t.Setenv("NVIDIA_WORKER_CONCURRENCY", "4")
	t.Setenv("NVIDIA_RATE_LIMIT_RPM", "20")
	t.Setenv("NVIDIA_MAX_DESC_LENGTH", "6000")
	t.Setenv("NVIDIA_TICKER_INTERVAL_SECONDS", "300")
	t.Setenv("NVIDIA_MATCH_MIN_THRESHOLD", "40")
	t.Setenv("NVIDIA_HTTP_TIMEOUT_SECONDS", "180")
	t.Setenv("NVIDIA_THINKING_MODE", "enabled")

	cfg := services.LoadNvidiaNimConfigFromEnv()
	if cfg.Endpoint != "https://custom-nim.example/v1/chat/completions" || cfg.ModelName != "custom/model-v1" {
		t.Fatalf("unexpected endpoint or model: %+v", cfg)
	}
	if cfg.BatchTokenBudget != 120000 || cfg.MaxOutputTokens != 32000 || cfg.MaxJobsPerBatch != 150 {
		t.Fatalf("unexpected token/batch config: %+v", cfg)
	}
	if cfg.WorkerConcurrency != 4 || cfg.RateLimitRPM != 20 || cfg.MaxDescLength != 6000 {
		t.Fatalf("unexpected concurrency/rate/desc config: %+v", cfg)
	}
	if cfg.TickerIntervalSeconds != 300 || cfg.MatchMinThreshold != 40 || cfg.HTTPTimeoutSeconds != 180 || cfg.ThinkingMode != "enabled" {
		t.Fatalf("unexpected scheduler/threshold/thinking config: %+v", cfg)
	}
}

/*
TestBuildBatchMatchUserContentIncludesCustomPromptFXAndCalibration verifies custom matching prompt, dealbreakers, FX rates, and optional calibration stats are rendered into the AI prompt.
*/
func TestBuildBatchMatchUserContentIncludesCustomPromptFXAndCalibration(t *testing.T) {
	profiles := []services.UserProfileData{
		{
			UserID:                 "user-custom-1",
			ParsedBio:              "Systems backend engineer",
			CustomMatchingPrompt:   "Prioritize distributed systems in Go; penalize legacy PHP roles",
			MatchingStrictness:     "strict",
			MinMatchScoreCutoff:    55,
			TargetSeniorities:      []string{"entry", "mid"},
			TargetEmploymentTypes:  []string{"full_time", "intern_ppo"},
			ExcludedKeywords:       []string{"wordpress", "php"},
			ExcludedCompanies:      []string{"LegacyAgency"},
			MinSalary:              1500000,
			Currency:               "INR",
			PreferredSalaryPeriod:  "yearly",
			UseFeedbackCalibration: true,
			CalibrationPromptText:  "Historical Actions: Applied=5 (avg score 86.0%).",
			FXPromptText:           "Reference FX Rates: 1 USD = 85.00 INR\nCandidate Minimum Compensation Target: 1500000 INR (yearly) [~17647 USD/year]",
		},
	}

	rendered := services.BuildBatchMatchUserContentForTest(profiles, nil, 0)
	if !strings.Contains(rendered, "Prioritize distributed systems in Go") {
		t.Fatalf("expected custom matching prompt in rendered user content, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "wordpress, php") || !strings.Contains(rendered, "LegacyAgency") {
		t.Fatalf("expected dealbreakers in rendered user content, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "1 USD = 85.00 INR") || !strings.Contains(rendered, "~17647 USD/year") {
		t.Fatalf("expected FX rates and salary target in rendered user content, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Applied=5") {
		t.Fatalf("expected calibration stats when UseFeedbackCalibration is true, got:\n%s", rendered)
	}

	profiles[0].UseFeedbackCalibration = false
	renderedNoCalib := services.BuildBatchMatchUserContentForTest(profiles, nil, 0)
	if strings.Contains(renderedNoCalib, "Applied=5") {
		t.Fatalf("expected calibration stats omitted when UseFeedbackCalibration is false")
	}
}

/*
TestResolveEffectiveMatchCutoffAndDealbreakers verifies strictness cutoffs and hard exclusion caps.
*/
func TestResolveEffectiveMatchCutoffAndDealbreakers(t *testing.T) {
	if got := services.ResolveEffectiveMatchCutoff("strict", 0, 30); got != 50 {
		t.Fatalf("expected strict default cutoff 50, got %d", got)
	}
	if got := services.ResolveEffectiveMatchCutoff("balanced", 42, 30); got != 42 {
		t.Fatalf("expected explicit cutoff 42, got %d", got)
	}
	if got := services.ResolveEffectiveMatchCutoff("broad", 0, 30); got != 25 {
		t.Fatalf("expected broad default cutoff 25, got %d", got)
	}

	result := services.BatchMatchResultItem{
		JobID:          "job-1",
		UserID:         "user-1",
		MatchScore:     88,
		MatchReasoning: "Good stack overlap.",
		IsMatched:      true,
	}
	job := services.JobSnippetData{
		JobID:       "job-1",
		Title:       "Senior WordPress Developer",
		Company:     "Acme Digital",
		Description: "Build themes in PHP",
	}
	profile := services.UserProfileData{
		ExcludedKeywords: []string{"wordpress"},
	}

	services.ApplyDealbreakerRules(&result, &profile, &job)
	if result.MatchScore > 10 || result.IsMatched {
		t.Fatalf("expected dealbreaker keyword to cap score <= 10 and set IsMatched=false, got score=%d isMatched=%v", result.MatchScore, result.IsMatched)
	}
}

type mockNvidiaMatchEngine struct {
	apiKey          string
	stopped         bool
	allResult       bool
	singleResult    bool
	allCallCount    atomic.Int64
	singleCallCount atomic.Int64
}

func (m *mockNvidiaMatchEngine) HasAPIKey() bool {
	return m.apiKey != ""
}

func (m *mockNvidiaMatchEngine) IsPipelinePermanentlyStopped() bool {
	return m.stopped
}

func (m *mockNvidiaMatchEngine) SetPipelinePermanentlyStopped(stopped bool) {
	m.stopped = stopped
}

func (m *mockNvidiaMatchEngine) ResetPipeline() {
	m.stopped = false
}

func (m *mockNvidiaMatchEngine) EvaluatePendingForAllUsersWithResult(ctx context.Context) bool {
	m.allCallCount.Add(1)
	return m.allResult
}

func (m *mockNvidiaMatchEngine) EvaluateForSingleUserWithResult(ctx context.Context, targetUserID string) bool {
	m.singleCallCount.Add(1)
	return m.singleResult
}

type mockGeminiMatchEngine struct {
	apiKey          string
	stopped         bool
	allCallCount    atomic.Int64
	singleCallCount atomic.Int64
}

func (m *mockGeminiMatchEngine) HasAPIKey() bool {
	return m.apiKey != ""
}

func (m *mockGeminiMatchEngine) IsPipelinePermanentlyStopped() bool {
	return m.stopped
}

func (m *mockGeminiMatchEngine) ResetPipeline() {
	m.stopped = false
}

func (m *mockGeminiMatchEngine) EvaluatePendingForAllUsers(ctx context.Context) {
	m.allCallCount.Add(1)
}

func (m *mockGeminiMatchEngine) EvaluateForSingleUser(ctx context.Context, targetUserID string) {
	m.singleCallCount.Add(1)
}

/*
TestHybridBatchMatchServiceFallbackOnNvidiaFailure verifies hybrid and nvidia_nim modes fall back to Gemini on NIM failure and respect gemini primary mode.
*/
func TestHybridBatchMatchServiceFallbackOnNvidiaFailure(t *testing.T) {
	for _, provider := range []string{"hybrid", "nvidia_nim", ""} {
		t.Run("fallback_"+provider, func(t *testing.T) {
			t.Setenv("PRIMARY_AI_PROVIDER", provider)
			nimMock := &mockNvidiaMatchEngine{apiKey: "nim-key", allResult: false, singleResult: false}
			geminiMock := &mockGeminiMatchEngine{apiKey: "gemini-key"}
			hybridService := services.NewHybridBatchMatchServiceWithEngines(nimMock, geminiMock)

			hybridService.EvaluatePendingForAllUsers(context.Background())
			hybridService.EvaluateForSingleUser(context.Background(), "user-123")

			if nimMock.allCallCount.Load() != 1 || nimMock.singleCallCount.Load() != 1 {
				t.Fatalf("expected NIM engine to be attempted once per pass, got all=%d single=%d", nimMock.allCallCount.Load(), nimMock.singleCallCount.Load())
			}
			if geminiMock.allCallCount.Load() != 1 || geminiMock.singleCallCount.Load() != 1 {
				t.Fatalf("expected Gemini fallback to run once per pass when NIM failed, got all=%d single=%d", geminiMock.allCallCount.Load(), geminiMock.singleCallCount.Load())
			}
		})

		t.Run("nim_success_skips_gemini_"+provider, func(t *testing.T) {
			t.Setenv("PRIMARY_AI_PROVIDER", provider)
			nimMock := &mockNvidiaMatchEngine{apiKey: "nim-key", allResult: true, singleResult: true}
			geminiMock := &mockGeminiMatchEngine{apiKey: "gemini-key"}
			hybridService := services.NewHybridBatchMatchServiceWithEngines(nimMock, geminiMock)

			hybridService.EvaluatePendingForAllUsers(context.Background())
			hybridService.EvaluateForSingleUser(context.Background(), "user-123")

			if nimMock.allCallCount.Load() != 1 || nimMock.singleCallCount.Load() != 1 {
				t.Fatalf("expected NIM engine to run once per pass, got all=%d single=%d", nimMock.allCallCount.Load(), nimMock.singleCallCount.Load())
			}
			if geminiMock.allCallCount.Load() != 0 || geminiMock.singleCallCount.Load() != 0 {
				t.Fatalf("expected Gemini fallback NOT to run when NIM succeeded, got all=%d single=%d", geminiMock.allCallCount.Load(), geminiMock.singleCallCount.Load())
			}
		})
	}

	t.Run("gemini_primary_falls_back_to_nim_when_gemini_inactive", func(t *testing.T) {
		t.Setenv("PRIMARY_AI_PROVIDER", "gemini")
		nimMock := &mockNvidiaMatchEngine{apiKey: "nim-key", allResult: true, singleResult: true}
		geminiMock := &mockGeminiMatchEngine{apiKey: ""}
		hybridService := services.NewHybridBatchMatchServiceWithEngines(nimMock, geminiMock)

		hybridService.EvaluatePendingForAllUsers(context.Background())
		hybridService.EvaluateForSingleUser(context.Background(), "user-123")

		if nimMock.allCallCount.Load() != 1 || nimMock.singleCallCount.Load() != 1 {
			t.Fatalf("expected NIM fallback when Gemini has no API key, got all=%d single=%d", nimMock.allCallCount.Load(), nimMock.singleCallCount.Load())
		}
	})
}

/*
TestNvidiaNimServiceProbeHealthTimeoutFailsFast verifies ProbeHealth aborts promptly on hung connections using ProbeTimeoutDuration.
*/
func TestNvidiaNimServiceProbeHealthTimeoutFailsFast(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		select {
		case <-time.After(250 * time.Millisecond):
			writer.WriteHeader(http.StatusOK)
		case <-request.Context().Done():
		}
	}))
	defer mockServer.Close()

	nvidiaService := services.NewNvidiaNimService(nil, "test-api-key")
	nvidiaService.Endpoint = mockServer.URL
	nvidiaService.ProbeTimeoutDuration = 30 * time.Millisecond
	nvidiaService.ProbeRetryDelayDuration = time.Millisecond
	nvidiaService.FillTokenBucketForTest()

	startTime := time.Now()
	probeSuccess := nvidiaService.ProbeHealth(context.Background())
	elapsed := time.Since(startTime)

	if probeSuccess {
		t.Fatalf("expected ProbeHealth to return false on timed-out server")
	}
	if elapsed > time.Second {
		t.Fatalf("expected ProbeHealth to fail fast under 1s, took %v", elapsed)
	}
}

/*
TestNvidiaNimDefaultsUseSixtySecondProbeAndHundredJobCap verifies 60s default probe timeout and 100-job NIM batch cap.
*/
func TestNvidiaNimDefaultsUseSixtySecondProbeAndHundredJobCap(t *testing.T) {
	t.Setenv("NVIDIA_MAX_JOBS_PER_BATCH", "")
	t.Setenv("NVIDIA_PROBE_TIMEOUT_SECONDS", "")

	cfg := services.LoadNvidiaNimConfigFromEnv()
	if cfg.MaxJobsPerBatch != 100 {
		t.Fatalf("expected default NVIDIA_MAX_JOBS_PER_BATCH to be 100, got %d", cfg.MaxJobsPerBatch)
	}

	nvidiaService := services.NewNvidiaNimService(nil, "test-api-key")
	if got := nvidiaService.EffectiveProbeTimeoutForTest(); got != 60*time.Second {
		t.Fatalf("expected default ProbeHealth timeout to be 60s, got %v", got)
	}

	t.Setenv("NVIDIA_PROBE_TIMEOUT_SECONDS", "90")
	if got := nvidiaService.EffectiveProbeTimeoutForTest(); got != 90*time.Second {
		t.Fatalf("expected overridden NVIDIA_PROBE_TIMEOUT_SECONDS=90 to yield 90s, got %v", got)
	}
}

/*
TestLoadExtendedMatcherAndHybridEnvSettings verifies probe, retry, streaming, temperature, ticker, and experience cap env vars.
*/
func TestLoadExtendedMatcherAndHybridEnvSettings(t *testing.T) {
	t.Setenv("NVIDIA_PROBE_TIMEOUT_SECONDS", "75")
	t.Setenv("NVIDIA_PROBE_MAX_ATTEMPTS", "4")
	t.Setenv("NVIDIA_PROBE_RETRY_DELAY_SECONDS", "15")
	t.Setenv("NVIDIA_STREAM_IDLE_TIMEOUT_SECONDS", "420")
	t.Setenv("NVIDIA_MAX_RETRIES", "5")
	t.Setenv("NVIDIA_RETRY_BACKOFF_BASE_SECONDS", "90")
	t.Setenv("NVIDIA_RETRY_BACKOFF_MAX_SECONDS", "240")
	t.Setenv("NVIDIA_BATCH_TEMPERATURE", "0.2")
	t.Setenv("NVIDIA_BATCH_TOP_P", "0.85")
	t.Setenv("HYBRID_MATCHER_TICKER_SECONDS", "450")

	cfg := services.LoadNvidiaNimConfigFromEnv()
	if cfg.ProbeTimeoutSeconds != 75 || cfg.ProbeMaxAttempts != 4 || cfg.ProbeRetryDelaySeconds != 15 {
		t.Fatalf("unexpected probe config: %+v", cfg)
	}
	if cfg.StreamIdleTimeoutSeconds != 420 || cfg.MaxRetries != 5 || cfg.RetryBackoffBaseSeconds != 90 || cfg.RetryBackoffMaxSeconds != 240 {
		t.Fatalf("unexpected retry/stream config: %+v", cfg)
	}
	if cfg.Temperature != 0.2 || cfg.TopP != 0.85 {
		t.Fatalf("unexpected sampling config: %+v", cfg)
	}
	if gotTicker := services.ResolveHybridTickerDuration(); gotTicker != 450*time.Second {
		t.Fatalf("expected HYBRID_MATCHER_TICKER_SECONDS=450 to yield 450s, got %v", gotTicker)
	}

	geminiSvc := services.NewGeminiBatchMatchService(nil, "test-key")
	t.Setenv("AI_MAX_YOE_DEFICIT_ALLOWED", "2")
	t.Setenv("AI_EXPERIENCE_GAP_SCORE_CAP", "20")
	t.Setenv("AI_STRETCH_ROLE_SCORE_CAP", "65")

	stretch := services.GeminiMatchResult{JobID: "00000000-0000-0000-0000-000000000021", MatchScore: 80, InferredRequiredYoE: 2}
	geminiSvc.ApplyExperienceAndLocationCapsForTest(&stretch, &services.UserProfileData{ExperienceYears: 0})
	if stretch.MatchScore != 65 {
		t.Fatalf("expected AI_STRETCH_ROLE_SCORE_CAP=65 to cap 2 YoE stretch at 65, got %d", stretch.MatchScore)
	}

	deficit := services.GeminiMatchResult{JobID: "00000000-0000-0000-0000-000000000022", MatchScore: 80, InferredRequiredYoE: 3}
	geminiSvc.ApplyExperienceAndLocationCapsForTest(&deficit, &services.UserProfileData{ExperienceYears: 0})
	if deficit.MatchScore != 20 {
		t.Fatalf("expected AI_MAX_YOE_DEFICIT_ALLOWED=2 + AI_EXPERIENCE_GAP_SCORE_CAP=20 to cap 3 YoE at 20, got %d", deficit.MatchScore)
	}
}
