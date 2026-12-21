// Package services provides business logic for AI job matching, CV parsing, and queue management.
package services

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/utils"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultNvidiaNimEndpoint        = "https://integrate.api.nvidia.com/v1/chat/completions"
	defaultNvidiaNimModel           = "minimaxai/minimax-m3.1-flash"
	backgroundWorkerBatchSize       = 8
	backgroundTickerIntervalSeconds = 600
	maxJobDescriptionLength         = 10000
	matchScoreMinThreshold          = 30
	maxTargetTokensPerPrompt        = 100000
	minJobBatchTokenBudget          = 1000
	maxJobsPerBatch                 = 100
	tokenBucketRatePerMinute        = 30
	retryBackoffBaseSeconds         = 120
	retryBackoffMaxSeconds          = 300
	retryBackoffJitterFraction      = 0.55
	maxOutputTokensPerBatch         = 90000
	httpTimeoutDuration             = 10 * time.Minute
	defaultProbeTimeoutDuration     = 60 * time.Second
	probeRetryDelaySeconds          = 10
	maxProbeAttempts                = 2
	defaultStreamIdleTimeoutSeconds = 300
	defaultMaxRetryAttempts         = 3
	defaultNvidiaTemperature        = 1.0
	defaultNvidiaTopP               = 0.95
	defaultNvidiaThinkingMode       = "disabled"
	defaultMaxYoEDeficitAllowed     = 3
	defaultExperienceGapScoreCap    = 25
	defaultStretchRoleScoreCap      = 70
)

/*
NvidiaNimConfig holds runtime-configurable settings for NVIDIA NIM API requests and batching, sourced from environment variables.
*/
type NvidiaNimConfig struct {
	Endpoint                 string
	ModelName                string
	BatchTokenBudget         int
	MaxOutputTokens          int
	MaxJobsPerBatch          int
	WorkerConcurrency        int
	RateLimitRPM             int
	MaxDescLength            int
	TickerIntervalSeconds    int
	MatchMinThreshold        int
	HTTPTimeoutSeconds       int
	ProbeTimeoutSeconds      int
	ProbeMaxAttempts         int
	ProbeRetryDelaySeconds   int
	StreamIdleTimeoutSeconds int
	MaxRetries               int
	RetryBackoffBaseSeconds  int
	RetryBackoffMaxSeconds   int
	Temperature              float64
	TopP                     float64
	ThinkingMode             string
}

func parseEnvPositiveInt(envKey string, fallback int) int {
	rawValue := strings.TrimSpace(os.Getenv(envKey))
	if rawValue == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(rawValue)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func parseEnvNonNegativeInt(envKey string, fallback int) int {
	rawValue := strings.TrimSpace(os.Getenv(envKey))
	if rawValue == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(rawValue)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func parseEnvNonNegativeFloat(envKey string, fallback float64) float64 {
	rawValue := strings.TrimSpace(os.Getenv(envKey))
	if rawValue == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(rawValue, 64)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

/*
LoadNvidiaNimConfigFromEnv reads all NVIDIA NIM runtime settings from environment variables with safe defaults.
*/
func LoadNvidiaNimConfigFromEnv() NvidiaNimConfig {
	endpoint := strings.TrimSpace(os.Getenv("NVIDIA_API_ENDPOINT"))
	if endpoint == "" {
		endpoint = defaultNvidiaNimEndpoint
	}
	modelName := strings.TrimSpace(os.Getenv("NVIDIA_MODEL"))
	if modelName == "" {
		modelName = defaultNvidiaNimModel
	}
	thinkingMode := strings.TrimSpace(os.Getenv("NVIDIA_THINKING_MODE"))
	if thinkingMode == "" {
		thinkingMode = defaultNvidiaThinkingMode
	}
	return NvidiaNimConfig{
		Endpoint:                 endpoint,
		ModelName:                modelName,
		BatchTokenBudget:         parseEnvPositiveInt("NVIDIA_BATCH_TOKEN_BUDGET", maxTargetTokensPerPrompt),
		MaxOutputTokens:          parseEnvPositiveInt("NVIDIA_MAX_OUTPUT_TOKENS", maxOutputTokensPerBatch),
		MaxJobsPerBatch:          parseEnvPositiveInt("NVIDIA_MAX_JOBS_PER_BATCH", maxJobsPerBatch),
		WorkerConcurrency:        parseEnvPositiveInt("NVIDIA_WORKER_CONCURRENCY", backgroundWorkerBatchSize),
		RateLimitRPM:             parseEnvPositiveInt("NVIDIA_RATE_LIMIT_RPM", tokenBucketRatePerMinute),
		MaxDescLength:            parseEnvPositiveInt("NVIDIA_MAX_DESC_LENGTH", maxJobDescriptionLength),
		TickerIntervalSeconds:    parseEnvPositiveInt("NVIDIA_TICKER_INTERVAL_SECONDS", backgroundTickerIntervalSeconds),
		MatchMinThreshold:        parseEnvPositiveInt("NVIDIA_MATCH_MIN_THRESHOLD", matchScoreMinThreshold),
		HTTPTimeoutSeconds:       parseEnvPositiveInt("NVIDIA_HTTP_TIMEOUT_SECONDS", int(httpTimeoutDuration.Seconds())),
		ProbeTimeoutSeconds:      parseEnvPositiveInt("NVIDIA_PROBE_TIMEOUT_SECONDS", int(defaultProbeTimeoutDuration.Seconds())),
		ProbeMaxAttempts:         parseEnvPositiveInt("NVIDIA_PROBE_MAX_ATTEMPTS", maxProbeAttempts),
		ProbeRetryDelaySeconds:   parseEnvPositiveInt("NVIDIA_PROBE_RETRY_DELAY_SECONDS", probeRetryDelaySeconds),
		StreamIdleTimeoutSeconds: parseEnvPositiveInt("NVIDIA_STREAM_IDLE_TIMEOUT_SECONDS", defaultStreamIdleTimeoutSeconds),
		MaxRetries:               parseEnvPositiveInt("NVIDIA_MAX_RETRIES", defaultMaxRetryAttempts),
		RetryBackoffBaseSeconds:  parseEnvPositiveInt("NVIDIA_RETRY_BACKOFF_BASE_SECONDS", retryBackoffBaseSeconds),
		RetryBackoffMaxSeconds:   parseEnvPositiveInt("NVIDIA_RETRY_BACKOFF_MAX_SECONDS", retryBackoffMaxSeconds),
		Temperature:              parseEnvNonNegativeFloat("NVIDIA_BATCH_TEMPERATURE", defaultNvidiaTemperature),
		TopP:                     parseEnvNonNegativeFloat("NVIDIA_BATCH_TOP_P", defaultNvidiaTopP),
		ThinkingMode:             thinkingMode,
	}
}

/*
NvidiaNimService manages single-key AI job matching, CV parsing, and queue preemption for NVIDIA NIM API.
*/
type NvidiaNimService struct {
	DB                           *pgxpool.Pool
	APIKey                       string
	Endpoint                     string
	ModelName                    string
	Config                       NvidiaNimConfig
	HTTPClient                   *http.Client
	FCMService                   *FCMService
	queueMutex                   sync.RWMutex
	isQueuePaused                bool
	isEvaluationInProgress       bool
	isPipelinePermanentlyStopped bool
	tokenBucket                  chan struct{}
	consecutiveFailures          atomic.Int64
	ProbeRetryDelayDuration      time.Duration
	ProbeTimeoutDuration         time.Duration
}

/*
UserProfileData contains parsed candidate background data for job matching prompts.
*/
type UserProfileData struct {
	UserID                            string   `json:"user_id"`
	Email                             string   `json:"email"`
	ParsedBio                         string   `json:"parsed_bio"`
	MasterCVText                      string   `json:"master_cv_text"`
	PreferredRoles                    []string `json:"preferred_roles"`
	PreferredLocations                []string `json:"preferred_locations"`
	WorkModel                         string   `json:"work_model"`
	ExperienceYears                   int      `json:"experience_years"`
	CurrentLocation                   string   `json:"current_location"`
	Country                           string   `json:"country"`
	MatchThresholdNotificationEnabled bool     `json:"match_threshold_notification_enabled"`
	MatchThresholdPercentage          int      `json:"match_threshold_percentage"`
	NotificationPromptCriteria        string   `json:"notification_prompt_criteria"`
	NotificationEvaluationMode        string   `json:"notification_evaluation_mode"`
	SkillsSummary                     string   `json:"skills_summary"`
	ProjectsSummary                   string   `json:"projects_summary"`
	WorkHistory                       string   `json:"work_history"`
	EducationSummary                  string   `json:"education_summary"`
	ResearchPatentsSummary            string   `json:"research_patents_summary"`
	OpenSourceSummary                 string   `json:"open_source_summary"`
	AchievementsSummary               string   `json:"achievements_summary"`
	CertificationsSummary             string   `json:"certifications_summary"`
	CustomMatchingPrompt              string   `json:"custom_matching_prompt"`
	MatchingStrictness                string   `json:"matching_strictness"`
	MinMatchScoreCutoff               int      `json:"min_match_score_cutoff"`
	TargetSeniorities                 []string `json:"target_seniorities"`
	TargetEmploymentTypes             []string `json:"target_employment_types"`
	ExcludedKeywords                  []string `json:"excluded_keywords"`
	ExcludedCompanies                 []string `json:"excluded_companies"`
	MinSalary                         int      `json:"min_salary"`
	Currency                          string   `json:"currency"`
	PreferredSalaryPeriod             string   `json:"preferred_salary_period"`
	UseFeedbackCalibration            bool     `json:"use_feedback_calibration"`
	CalibrationPromptText             string   `json:"calibration_prompt_text"`
	FXPromptText                      string   `json:"fx_prompt_text"`
	FCMToken                          string   `json:"fcm_token"`
}

// JobSnippetData contains minimal job details sent for AI batch evaluation.
type JobSnippetData struct {
	JobID       string `json:"job_id"`
	Title       string `json:"title"`
	Company     string `json:"company"`
	Location    string `json:"location"`
	Description string `json:"description"`
}

// BatchMatchResultItem encapsulates an evaluated job match output for a specific candidate.
type BatchMatchResultItem struct {
	JobID                   string   `json:"job_id"`
	UserID                  string   `json:"user_id"`
	MatchScore              int      `json:"match_score"`
	MatchReasoning          string   `json:"match_reasoning"`
	InferredRequiredYoE     int      `json:"inferred_required_yoe"`
	StandardizedLocation    string   `json:"standardized_location"`
	WorkModel               string   `json:"work_model"`
	IsMatched               bool     `json:"is_matched"`
	NotificationCriteriaMet bool     `json:"notification_criteria_met"`
	SalaryMin               *float64 `json:"salary_min"`
	SalaryMax               *float64 `json:"salary_max"`
	SalaryCurrency          *string  `json:"salary_currency"`
	SalaryPeriod            *string  `json:"salary_period"`
	EmploymentType          *string  `json:"employment_type"`
}

/*
UnmarshalJSON parses a batch evaluation entry while accepting both integer and decimal JSON numbers cleanly.
*/
func (item *BatchMatchResultItem) UnmarshalJSON(data []byte) error {
	var raw struct {
		JobID                   string   `json:"job_id"`
		UserID                  string   `json:"user_id"`
		MatchScore              float64  `json:"match_score"`
		MatchReasoning          string   `json:"match_reasoning"`
		InferredRequiredYoE     float64  `json:"inferred_required_yoe"`
		StandardizedLocation    string   `json:"standardized_location"`
		WorkModel               string   `json:"work_model"`
		IsMatched               bool     `json:"is_matched"`
		NotificationCriteriaMet bool     `json:"notification_criteria_met"`
		SalaryMin               *float64 `json:"salary_min"`
		SalaryMax               *float64 `json:"salary_max"`
		SalaryCurrency          *string  `json:"salary_currency"`
		SalaryPeriod            *string  `json:"salary_period"`
		EmploymentType          *string  `json:"employment_type"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	item.JobID = raw.JobID
	item.UserID = raw.UserID
	item.MatchScore = int(math.Round(raw.MatchScore))
	item.MatchReasoning = raw.MatchReasoning
	item.InferredRequiredYoE = int(math.Round(raw.InferredRequiredYoE))
	item.StandardizedLocation = raw.StandardizedLocation
	item.WorkModel = raw.WorkModel
	item.IsMatched = raw.IsMatched
	item.NotificationCriteriaMet = raw.NotificationCriteriaMet
	item.SalaryMin = raw.SalaryMin
	item.SalaryMax = raw.SalaryMax
	item.SalaryCurrency = raw.SalaryCurrency
	item.SalaryPeriod = raw.SalaryPeriod
	item.EmploymentType = raw.EmploymentType
	return nil
}

// BatchMatchResponse defines the structured JSON array envelope emitted by AI matching engines.
type BatchMatchResponse struct {
	Results []BatchMatchResultItem `json:"results"`
}

type nvidiaMatchResult = BatchMatchResultItem
type nvidiaBatchResponse = BatchMatchResponse

type nvidiaRequestMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type nvidiaResponseFormat struct {
	Type string `json:"type"`
}

// NvidiaNvExt defines the nvext parameters for NVIDIA NIM structured output generation (guided_json, guided_regex, guided_choice, guided_grammar).
type NvidiaNvExt struct {
	GuidedJSON    any      `json:"guided_json,omitempty"`
	GuidedRegex   string   `json:"guided_regex,omitempty"`
	GuidedChoice  []string `json:"guided_choice,omitempty"`
	GuidedGrammar string   `json:"guided_grammar,omitempty"`
}

// buildBatchJobMatchSchema returns a JSON schema for the batch job match evaluation output.
func buildBatchJobMatchSchema(expectedCount int) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"results": map[string]any{
				"type":     "array",
				"minItems": expectedCount,
				"maxItems": expectedCount,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"job_id":                    map[string]any{"type": "string"},
						"user_id":                   map[string]any{"type": "string"},
						"match_score":               map[string]any{"type": "integer"},
						"match_reasoning":           map[string]any{"type": "string"},
						"inferred_required_yoe":     map[string]any{"type": "integer"},
						"standardized_location":     map[string]any{"type": "string"},
						"work_model":                map[string]any{"type": "string"},
						"is_matched":                map[string]any{"type": "boolean"},
						"notification_criteria_met": map[string]any{"type": "boolean"},
						"salary_min":                map[string]any{"type": []string{"number", "null"}},
						"salary_max":                map[string]any{"type": []string{"number", "null"}},
						"salary_currency":           map[string]any{"type": []string{"string", "null"}},
						"salary_period":             map[string]any{"type": []string{"string", "null"}},
						"employment_type":           map[string]any{"type": []string{"string", "null"}},
					},
					"required": []string{"job_id", "user_id", "match_score", "match_reasoning", "inferred_required_yoe", "standardized_location", "work_model", "is_matched", "notification_criteria_met"},
				},
			},
		},
		"required": []string{"results"},
	}
}

// CVParsingJSONSchema defines the JSON schema enforcing structured resume parsing output format from NVIDIA NIM.
var CVParsingJSONSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"bio_summary": map[string]any{"type": "string"},
		"location":    map[string]any{"type": "string"},
		"skills": map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
		},
		"education": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"institution": map[string]any{"type": "string"},
					"degree":      map[string]any{"type": "string"},
					"year":        map[string]any{"type": "string"},
					"grade":       map[string]any{"type": "string"},
				},
				"required": []string{"institution", "degree"},
			},
		},
		"experience": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"company":    map[string]any{"type": "string"},
					"role":       map[string]any{"type": "string"},
					"duration":   map[string]any{"type": "string"},
					"highlights": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"company", "role"},
			},
		},
		"projects": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":          map[string]any{"type": "string"},
					"tech_stack":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"description":    map[string]any{"type": "string"},
					"link":           map[string]any{"type": "string"},
					"github_url":     map[string]any{"type": "string"},
					"deployment_url": map[string]any{"type": "string"},
					"duration":       map[string]any{"type": "string"},
				},
				"required": []string{"title"},
			},
		},
		"achievements": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":   map[string]any{"type": "string"},
					"details": map[string]any{"type": "string"},
					"date":    map[string]any{"type": "string"},
				},
				"required": []string{"title"},
			},
		},
		"certifications": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":   map[string]any{"type": "string"},
					"issuer": map[string]any{"type": "string"},
					"date":   map[string]any{"type": "string"},
					"link":   map[string]any{"type": "string"},
				},
				"required": []string{"name"},
			},
		},
		"research_patents": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":                         map[string]any{"type": "string"},
					"authors":                       map[string]any{"type": "string"},
					"publication_or_patent_number": map[string]any{"type": "string"},
					"date":                          map[string]any{"type": "string"},
					"link":                          map[string]any{"type": "string"},
					"description":                   map[string]any{"type": "string"},
				},
				"required": []string{"title"},
			},
		},
		"open_source_contributions": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_name":      map[string]any{"type": "string"},
					"contribution_role": map[string]any{"type": "string"},
					"tech_stack":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"link":              map[string]any{"type": "string"},
					"duration":          map[string]any{"type": "string"},
					"description":       map[string]any{"type": "string"},
				},
				"required": []string{"project_name"},
			},
		},
		"discovered_keywords": map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
		},
	},
	"required": []string{"bio_summary", "location", "skills", "education", "experience", "projects", "achievements", "certifications", "discovered_keywords"},
}

type nvidiaChatTemplateKwargs struct {
	EnableThinking       bool   `json:"enable_thinking,omitempty"`
	ThinkingMode         string `json:"thinking_mode,omitempty"`
	ForceNonemptyContent bool   `json:"force_nonempty_content,omitempty"`
}

type nvidiaRequest struct {
	Model              string                    `json:"model"`
	Messages           []nvidiaRequestMessage    `json:"messages"`
	Temperature        float64                   `json:"temperature"`
	TopP               float64                   `json:"top_p"`
	MaxTokens          int                       `json:"max_tokens,omitempty"`
	Seed               int                       `json:"seed,omitempty"`
	Stream             bool                      `json:"stream,omitempty"`
	ChatTemplateKwargs *nvidiaChatTemplateKwargs `json:"chat_template_kwargs,omitempty"`
	ResponseFormat     *nvidiaResponseFormat     `json:"response_format,omitempty"`
	NvExt              *NvidiaNvExt              `json:"nvext,omitempty"`
}

type nvidiaTokenizeRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type nvidiaTokenizeResponse struct {
	Tokens []int `json:"tokens"`
	Count  int   `json:"count"`
}

type nvidiaAPIResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type nvidiaStreamChunk struct {
	Choices []struct {
		Delta struct {
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			Content          string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
}

/*
NewNvidiaNimService initializes the NVIDIA NIM service from environment configuration and starts the token-bucket rate limiter.
*/
func NewNvidiaNimService(databasePool *pgxpool.Pool, rawApiKey string) *NvidiaNimService {
	config := LoadNvidiaNimConfigFromEnv()
	apiKey := strings.TrimSpace(rawApiKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("NVIDIA_API_KEY"))
	}

	tokenIntervalSeconds := 60.0 / float64(config.RateLimitRPM)
	tokenInterval := time.Duration(tokenIntervalSeconds * float64(time.Second))

	service := &NvidiaNimService{
		DB:          databasePool,
		APIKey:      apiKey,
		Endpoint:    config.Endpoint,
		ModelName:   config.ModelName,
		Config:      config,
		HTTPClient:  &http.Client{Timeout: 0},
		tokenBucket: make(chan struct{}, 1),
	}

	go func() {
		ticker := time.NewTicker(tokenInterval)
		defer ticker.Stop()
		for range ticker.C {
			select {
			case service.tokenBucket <- struct{}{}:
			default:
			}
		}
	}()

	log.Printf("[NvidiaNimService] Initialized with single NVIDIA API Key (Model: %s, Budget: %d, MaxJobs: %d, ProbeTimeout: %ds, MaxOut: %d, Concurrency: %d, Rate: %d RPM / 1 token per %.1fs)",
		config.ModelName, config.BatchTokenBudget, config.MaxJobsPerBatch, config.ProbeTimeoutSeconds, config.MaxOutputTokens, config.WorkerConcurrency, config.RateLimitRPM, tokenIntervalSeconds)
	return service
}

// PauseQueue halts dispatching of new background worker batches during interactive MCP/Overleaf operations.
func (s *NvidiaNimService) PauseQueue() {
	s.queueMutex.Lock()
	defer s.queueMutex.Unlock()
	s.isQueuePaused = true
	log.Println("[NvidiaNimService] Background queue paused for high-priority interactive call.")
}

// ResumeQueue unblocks background worker batch dispatching after interactive operations complete.
func (s *NvidiaNimService) ResumeQueue() {
	s.queueMutex.Lock()
	defer s.queueMutex.Unlock()
	s.isQueuePaused = false
	log.Println("[NvidiaNimService] Background queue resumed.")
}

// IsQueuePaused returns true if background queue dispatching is currently suspended.
func (s *NvidiaNimService) IsQueuePaused() bool {
	s.queueMutex.RLock()
	defer s.queueMutex.RUnlock()
	return s.isQueuePaused
}

// HasAPIKey returns true when a non-empty NVIDIA API key is configured.
func (s *NvidiaNimService) HasAPIKey() bool {
	return s != nil && strings.TrimSpace(s.APIKey) != ""
}

// IsPipelinePermanentlyStopped returns true if the matching pipeline has been permanently shut down.
func (s *NvidiaNimService) IsPipelinePermanentlyStopped() bool {
	s.queueMutex.RLock()
	defer s.queueMutex.RUnlock()
	return s.isPipelinePermanentlyStopped
}

// SetPipelinePermanentlyStopped marks the NVIDIA NIM engine as permanently shut down.
func (s *NvidiaNimService) SetPipelinePermanentlyStopped(stopped bool) {
	s.queueMutex.Lock()
	defer s.queueMutex.Unlock()
	s.isPipelinePermanentlyStopped = stopped
}

/*
ResetPipeline clears error counters, unpauses queues, and re-enables NVIDIA NIM evaluation engine.
*/
func (s *NvidiaNimService) ResetPipeline() {
	s.queueMutex.Lock()
	s.isPipelinePermanentlyStopped = false
	s.isQueuePaused = false
	s.queueMutex.Unlock()

	s.consecutiveFailures.Store(0)

	log.Println("[NvidiaNimService] NVIDIA NIM matching pipeline has been reset and resumed.")
}

// FillTokenBucketForTest refills the rate limiter token bucket continuously for non-blocking unit tests.
func (s *NvidiaNimService) FillTokenBucketForTest() {
	go func() {
		for iteration := 0; iteration < 50; iteration++ {
			select {
			case s.tokenBucket <- struct{}{}:
			default:
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

func (s *NvidiaNimService) effectiveConfig() NvidiaNimConfig {
	if s != nil && s.Config.BatchTokenBudget > 0 {
		return s.Config
	}
	return LoadNvidiaNimConfigFromEnv()
}

/*
StartBackgroundScheduler starts the periodic background ticker executing pending job evaluations.
*/
func (s *NvidiaNimService) StartBackgroundScheduler(ctx context.Context) {
	cfg := s.effectiveConfig()
	ticker := time.NewTicker(time.Duration(cfg.TickerIntervalSeconds) * time.Second)
	log.Printf("[NvidiaNimService] Started %d-second background ticker scheduler.", cfg.TickerIntervalSeconds)

	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
				if s.IsPipelinePermanentlyStopped() {
					log.Println("[NvidiaNimService] Pipeline is permanently shut down, skipping background batch dispatch.")
					continue
				}
				if s.IsQueuePaused() {
					log.Println("[NvidiaNimService] Queue is paused, skipping background batch dispatch.")
					continue
				}
				s.EvaluatePendingForAllUsers(ctx)
			}
		}
	}()
}

// EvaluatePendingForAllUsers fetches unevaluated jobs, packs them into multi-job token batches, and dispatches a worker pool.
func (s *NvidiaNimService) EvaluatePendingForAllUsers(ctx context.Context) {
	_ = s.EvaluatePendingForAllUsersWithResult(ctx)
}

// EvaluatePendingForAllUsersWithResult executes the worker pool and returns true if completed without circuit breaker abort.
func (s *NvidiaNimService) EvaluatePendingForAllUsersWithResult(ctx context.Context) bool {
	s.queueMutex.Lock()
	if s.isPipelinePermanentlyStopped {
		s.queueMutex.Unlock()
		log.Println("[NvidiaNimService] Pipeline is permanently shut down. Skipping evaluation.")
		return false
	}
	if s.isEvaluationInProgress {
		s.queueMutex.Unlock()
		return true
	}
	s.isEvaluationInProgress = true
	s.queueMutex.Unlock()

	defer func() {
		s.queueMutex.Lock()
		s.isEvaluationInProgress = false
		s.queueMutex.Unlock()
	}()

	userProfiles, errProfiles := fetchAllActiveUserProfiles(ctx, s.DB)
	if errProfiles != nil || len(userProfiles) == 0 {
		return true
	}

	pendingJobs, errJobs := fetchRecentUnevaluatedJobs(ctx, s.DB)
	if errJobs != nil || len(pendingJobs) == 0 {
		allUsersSucceeded := true
		for _, profile := range userProfiles {
			unmatchedJobs, errUnmatched := fetchUnmatchedJobsForSingleUser(ctx, s.DB, profile.UserID)
			if errUnmatched == nil && len(unmatchedJobs) > 0 {
				if !s.EvaluateForSingleUserWithResult(ctx, profile.UserID) {
					allUsersSucceeded = false
				}
			}
		}
		return allUsersSucceeded
	}

	if !s.ProbeHealth(ctx) {
		log.Println("[NvidiaNimService] Health probe failed; aborting NVIDIA NIM evaluation pass.")
		return false
	}

	cfg := s.effectiveConfig()
	jobBatches := buildMultiJobTokenBatchesWithLimits(ctx, pendingJobs, CalculateNvidiaJobBatchTokenBudget(userProfiles), cfg.MaxJobsPerBatch, cfg.MaxDescLength)
	if len(jobBatches) == 0 {
		return true
	}

	workerCount := cfg.WorkerConcurrency
	if workerCount <= 0 {
		workerCount = backgroundWorkerBatchSize
	}

	log.Printf("[NvidiaNimService] Starting evaluation pass for %d active users across %d pending jobs...", len(userProfiles), len(pendingJobs))
	log.Printf("[NvidiaNimService] Dispatching continuous pipeline: %d max concurrent workers across %d total batches...", workerCount, len(jobBatches))

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	var hasCircuitBroken atomic.Bool
	evaluatedJobIDs := make(map[string]bool)
	var syncMutex sync.Mutex
	var workerWaitGroup sync.WaitGroup

	workerPool := make(chan int, workerCount)
	for i := 1; i <= workerCount; i++ {
		workerPool <- i
	}

	s.consecutiveFailures.Store(0)

	for _, singleBatch := range jobBatches {
		if workerCtx.Err() != nil || hasCircuitBroken.Load() {
			break
		}

		workerID := <-workerPool
		workerWaitGroup.Add(1)

		go func(batch []JobSnippetData, id int) {
			defer workerWaitGroup.Done()
			defer func() { workerPool <- id }()

			if workerCtx.Err() != nil || hasCircuitBroken.Load() {
				return
			}

			log.Printf("[NvidiaNimWorker-%d] Starting evaluation for batch of %d jobs...", id, len(batch))
			success, isAPIError := s.evaluateJobBatchWithBackoff(workerCtx, userProfiles, batch, evaluatedJobIDs, &syncMutex, id)
			if !success {
				if isAPIError {
					failureCount := s.consecutiveFailures.Add(1)
					log.Printf("[NvidiaNimWorker-%d] Batch of %d jobs failed with API error. Run failure count: %d/6", id, len(batch), failureCount)
					if failureCount >= 6 {
						log.Println("[NvidiaNimService] 6 continuous API errors reached across all workers. Triggering circuit breaker and stopping NVIDIA NIM worker pool for this run.")
						hasCircuitBroken.Store(true)
						cancelWorkers()
					}
				} else {
					log.Printf("[NvidiaNimWorker-%d] Batch of %d jobs had JSON parse warning (not counted towards 6 run failures).", id, len(batch))
				}
			} else {
				s.consecutiveFailures.Store(0)
				log.Printf("[NvidiaNimWorker-%d] Successfully evaluated batch of %d jobs. Reset shared consecutive failure count to 0.", id, len(batch))
				batchJobIDs := make(map[string]bool)
				for _, item := range batch {
					batchJobIDs[item.JobID] = true
				}
				_ = markJobsAsEvaluatedInDatabase(ctx, s.DB, batchJobIDs)
			}
		}(singleBatch, workerID)
	}

	workerWaitGroup.Wait()

	if len(evaluatedJobIDs) > 0 {
		markErr := markJobsAsEvaluatedInDatabase(ctx, s.DB, evaluatedJobIDs)
		if markErr != nil {
			log.Printf("[NvidiaNimService] Failed marking jobs as evaluated: %v", markErr)
		} else {
			log.Printf("[NvidiaNimService] Pass complete: Marked %d jobs as evaluated in database.", len(evaluatedJobIDs))
		}
	}

	return !hasCircuitBroken.Load()
}

// EvaluateForSingleUser evaluates unmatched jobs for a specific user upon initial onboarding or bio update.
func (s *NvidiaNimService) EvaluateForSingleUser(ctx context.Context, targetUserID string) {
	_ = s.EvaluateForSingleUserWithResult(ctx, targetUserID)
}

// EvaluateForSingleUserWithResult evaluates single user unmatched jobs and returns true if completed without circuit breaker abort.
func (s *NvidiaNimService) EvaluateForSingleUserWithResult(ctx context.Context, targetUserID string) bool {
	s.queueMutex.RLock()
	if s.isPipelinePermanentlyStopped {
		s.queueMutex.RUnlock()
		log.Printf("[NvidiaNimService] Pipeline is permanently shut down. Skipping evaluation for user %s.", targetUserID)
		return false
	}
	s.queueMutex.RUnlock()

	profile, errProfile := fetchSingleUserProfileByID(ctx, s.DB, targetUserID)
	if errProfile != nil || profile == nil {
		return true
	}

	unmatchedJobs, errJobs := fetchUnmatchedJobsForSingleUser(ctx, s.DB, targetUserID)
	if errJobs != nil || len(unmatchedJobs) == 0 {
		return true
	}

	if !s.ProbeHealth(ctx) {
		log.Printf("[NvidiaNimService] Health probe failed; aborting NVIDIA NIM evaluation for user %s.", targetUserID)
		return false
	}

	cfg := s.effectiveConfig()
	jobBatches := buildMultiJobTokenBatchesWithLimits(ctx, unmatchedJobs, CalculateNvidiaJobBatchTokenBudget([]UserProfileData{*profile}), cfg.MaxJobsPerBatch, cfg.MaxDescLength)
	evaluatedJobIDs := make(map[string]bool)
	var syncMutex sync.Mutex
	var workerWaitGroup sync.WaitGroup
	var hasCircuitBroken atomic.Bool

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	s.consecutiveFailures.Store(0)

	workerCount := cfg.WorkerConcurrency
	if workerCount <= 0 {
		workerCount = backgroundWorkerBatchSize
	}

	for index := 0; index < len(jobBatches); index++ {
		if workerCtx.Err() != nil || hasCircuitBroken.Load() {
			break
		}

		if index > 0 && index%workerCount == 0 {
			workerWaitGroup.Wait()
			time.Sleep(2 * time.Second)
		}

		workerWaitGroup.Add(1)
		singleBatch := jobBatches[index]

		go func(batch []JobSnippetData, id int) {
			defer workerWaitGroup.Done()
			if workerCtx.Err() != nil || hasCircuitBroken.Load() {
				return
			}
			success, isAPIError := s.evaluateJobBatchWithBackoff(workerCtx, []UserProfileData{*profile}, batch, evaluatedJobIDs, &syncMutex, id)
			if !success {
				if isAPIError {
					failureCount := s.consecutiveFailures.Add(1)
					if failureCount >= 6 {
						log.Println("[NvidiaNimService] 6 continuous API errors reached for single user evaluation. Circuit breaker triggered.")
						hasCircuitBroken.Store(true)
						cancelWorkers()
					}
				}
			} else {
				s.consecutiveFailures.Store(0)
			}
		}(singleBatch, index+1)
	}

	workerWaitGroup.Wait()
	return !hasCircuitBroken.Load()
}

func (s *NvidiaNimService) effectiveProbeTimeout() time.Duration {
	if s != nil && s.ProbeTimeoutDuration > 0 {
		return s.ProbeTimeoutDuration
	}
	if envProbeSeconds := parseEnvPositiveInt("NVIDIA_PROBE_TIMEOUT_SECONDS", 0); envProbeSeconds > 0 {
		return time.Duration(envProbeSeconds) * time.Second
	}
	if timeoutSecs := s.effectiveConfig().ProbeTimeoutSeconds; timeoutSecs > 0 {
		return time.Duration(timeoutSecs) * time.Second
	}
	return defaultProbeTimeoutDuration
}

/*
EffectiveProbeTimeoutForTest exposes the resolved ProbeHealth request timeout for unit tests.
*/
func (s *NvidiaNimService) EffectiveProbeTimeoutForTest() time.Duration {
	return s.effectiveProbeTimeout()
}

func (s *NvidiaNimService) effectiveProbeRetryDelay() time.Duration {
	if s != nil && s.ProbeRetryDelayDuration > 0 {
		return s.ProbeRetryDelayDuration
	}
	if delaySecs := s.effectiveConfig().ProbeRetryDelaySeconds; delaySecs > 0 {
		return time.Duration(delaySecs) * time.Second
	}
	return time.Duration(probeRetryDelaySeconds) * time.Second
}

// ProbeHealth verifies that NVIDIA NIM is reachable and generating valid output with a lightweight test prompt.
func (s *NvidiaNimService) ProbeHealth(ctx context.Context) bool {
	if s.IsPipelinePermanentlyStopped() || s.APIKey == "" {
		return false
	}

	probePayload := nvidiaRequest{
		Model: s.ModelName,
		Messages: []nvidiaRequestMessage{
			{
				Role:    "system",
				Content: "You are a JSON-only ping responder. Return ONLY valid JSON: {\"status\":\"ok\"}",
			},
			{
				Role:    "user",
				Content: "Respond with {\"status\":\"ok\"}",
			},
		},
		Temperature: 0.1,
		TopP:        0.95,
		MaxTokens:   50,
		Stream:      false,
		ChatTemplateKwargs: &nvidiaChatTemplateKwargs{
			ThinkingMode: s.effectiveConfig().ThinkingMode,
		},
	}

	probeTimeout := s.effectiveProbeTimeout()
	retryDelay := s.effectiveProbeRetryDelay()
	probeAttempts := s.effectiveConfig().ProbeMaxAttempts
	if probeAttempts <= 0 {
		probeAttempts = maxProbeAttempts
	}

	for attempt := 1; attempt <= probeAttempts; attempt++ {
		select {
		case <-s.tokenBucket:
		case <-ctx.Done():
			return false
		}

		log.Printf("[NvidiaNimProbe] Probing NVIDIA NIM health (Model: %s, Attempt %d/%d)...",
			s.ModelName, attempt, probeAttempts)
		requestStart := time.Now()

		jsonBytes, errMarshal := json.Marshal(probePayload)
		if errMarshal != nil {
			log.Printf("[NvidiaNimProbe] Failed marshaling probe payload: %v", errMarshal)
			return false
		}

		probeCtx, cancelProbe := context.WithTimeout(ctx, probeTimeout)
		httpRequest, errReq := http.NewRequestWithContext(probeCtx, http.MethodPost, s.Endpoint, bytes.NewBuffer(jsonBytes))
		if errReq != nil {
			cancelProbe()
			log.Printf("[NvidiaNimProbe] Failed creating HTTP probe request: %v", errReq)
			return false
		}

		httpRequest.Header.Set("Content-Type", "application/json")
		httpRequest.Header.Set("Accept", "application/json")
		httpRequest.Header.Set("Authorization", "Bearer "+s.APIKey)

		httpResponse, errDo := s.HTTPClient.Do(httpRequest)
		if errDo != nil {
			cancelProbe()
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", s.ModelName, 0, errDo)
			log.Printf("[NvidiaNimProbe] Probe network error after %v (Attempt %d/%d): %v",
				time.Since(requestStart).Truncate(time.Millisecond), attempt, probeAttempts, errDo)
			if attempt < probeAttempts {
				log.Printf("[NvidiaNimProbe] Retrying probe in %v...", retryDelay)
				select {
				case <-time.After(retryDelay):
				case <-ctx.Done():
					return false
				}
			}
			continue
		}

		bodyBytes, errRead := io.ReadAll(httpResponse.Body)
		httpResponse.Body.Close()
		cancelProbe()

		if httpResponse.StatusCode == http.StatusUnauthorized || httpResponse.StatusCode == http.StatusForbidden {
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", s.ModelName, httpResponse.StatusCode, fmt.Errorf("%s", string(bodyBytes)))
			log.Printf("[NvidiaNimProbe] Probe returned unrecoverable HTTP %d after %v (Attempt %d/%d): %s. Failing probe.",
				httpResponse.StatusCode, time.Since(requestStart).Truncate(time.Millisecond), attempt, probeAttempts, string(bodyBytes))
			return false
		}

		if errRead != nil || httpResponse.StatusCode != http.StatusOK {
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", s.ModelName, httpResponse.StatusCode, errRead)
			log.Printf("[NvidiaNimProbe] Probe returned HTTP %d after %v (Attempt %d/%d): %s",
				httpResponse.StatusCode, time.Since(requestStart).Truncate(time.Millisecond), attempt, probeAttempts, string(bodyBytes))
			if attempt < probeAttempts {
				log.Printf("[NvidiaNimProbe] Retrying probe in %v...", retryDelay)
				select {
				case <-time.After(retryDelay):
				case <-ctx.Done():
					return false
				}
			}
			continue
		}

		RecordAIAPICall(ctx, s.DB, "nvidia_nim", s.ModelName, http.StatusOK, nil)

		var parsedResponse nvidiaAPIResponse
		if errUnmarshal := json.Unmarshal(bodyBytes, &parsedResponse); errUnmarshal == nil && len(parsedResponse.Choices) > 0 {
			cleanText := strings.ToLower(sanitizeJSONResponse(parsedResponse.Choices[0].Message.Content))
			if strings.Contains(cleanText, "ok") || strings.Contains(cleanText, "status") {
				log.Printf("[NvidiaNimProbe] NVIDIA NIM health probe succeeded in %v.", time.Since(requestStart).Truncate(time.Millisecond))
				return true
			}
		}

		bodyText := strings.ToLower(sanitizeJSONResponse(string(bodyBytes)))
		if strings.Contains(bodyText, "ok") || strings.Contains(bodyText, "status") || strings.Contains(bodyText, "results") {
			log.Printf("[NvidiaNimProbe] NVIDIA NIM health probe succeeded in %v.", time.Since(requestStart).Truncate(time.Millisecond))
			return true
		}

		log.Printf("[NvidiaNimProbe] Unexpected probe response content (Attempt %d/%d): %s",
			attempt, probeAttempts, string(bodyBytes))
		if attempt < probeAttempts {
			log.Printf("[NvidiaNimProbe] Retrying probe in %v...", retryDelay)
			select {
			case <-time.After(retryDelay):
			case <-ctx.Done():
				return false
			}
		}
	}

	log.Printf("[NvidiaNimProbe] Health probe failed after %d attempts.", probeAttempts)
	return false
}

// EvaluatePilotBatch tests NVIDIA NIM availability using the fast health probe.
func (s *NvidiaNimService) EvaluatePilotBatch(ctx context.Context, userProfiles []UserProfileData, pilotBatch []JobSnippetData) bool {
	return s.ProbeHealth(ctx)
}

// GenerateCompletion executes a synchronous API request for CV parsing or Overleaf interactive tasks.
func (s *NvidiaNimService) GenerateCompletion(ctx context.Context, promptContent string, systemInstruction string) (string, error) {
	return s.GenerateCompletionWithSchema(ctx, promptContent, systemInstruction, nil)
}

// GenerateCompletionWithSchema executes a synchronous API request with an optional JSON schema constraint in nvext.guided_json.
func (s *NvidiaNimService) GenerateCompletionWithSchema(ctx context.Context, promptContent string, systemInstruction string, jsonSchema any) (string, error) {
	if jsonSchema == nil {
		return s.GenerateCompletionWithNvExt(ctx, promptContent, systemInstruction, nil)
	}
	return s.GenerateCompletionWithNvExt(ctx, promptContent, systemInstruction, &NvidiaNvExt{
		GuidedJSON: jsonSchema,
	})
}

// GenerateCompletionWithNvExt executes a synchronous API request with explicit nvext constraints (guided_json, guided_regex, guided_choice, guided_grammar).
func (s *NvidiaNimService) GenerateCompletionWithNvExt(ctx context.Context, promptContent string, systemInstruction string, nvExt *NvidiaNvExt) (string, error) {
	s.PauseQueue()
	defer s.ResumeQueue()

	messages := []nvidiaRequestMessage{}
	if systemInstruction != "" {
		messages = append(messages, nvidiaRequestMessage{Role: "system", Content: systemInstruction})
	}
	messages = append(messages, nvidiaRequestMessage{Role: "user", Content: promptContent})

	payload := nvidiaRequest{
		Model:       s.ModelName,
		Messages:    messages,
		Temperature: 1.0,
		TopP:        0.95,
		Seed:        42,
		ChatTemplateKwargs: &nvidiaChatTemplateKwargs{
			EnableThinking:       false,
			ForceNonemptyContent: true,
		},
		NvExt: nvExt,
	}

	requestStart := time.Now()
	rawResponseBody, errCall := s.executeNvidiaAPIWithRetry(ctx, payload, 0)
	if errCall != nil {
		utils.LogRawAIResponse("GenerateCompletion", s.ModelName, promptContent, "ERROR: "+errCall.Error(), time.Since(requestStart), true)
		return "", errCall
	}

	var parsedResponse nvidiaAPIResponse
	if errUnmarshal := json.Unmarshal(rawResponseBody, &parsedResponse); errUnmarshal != nil {
		utils.LogRawAIResponse("GenerateCompletion", s.ModelName, promptContent, string(rawResponseBody), time.Since(requestStart), true)
		return "", fmt.Errorf("failed unmarshaling NVIDIA response: %w", errUnmarshal)
	}

	if len(parsedResponse.Choices) == 0 {
		utils.LogRawAIResponse("GenerateCompletion", s.ModelName, promptContent, string(rawResponseBody), time.Since(requestStart), true)
		return "", fmt.Errorf("empty choice array returned from NVIDIA API")
	}

	generatedContent := parsedResponse.Choices[0].Message.Content
	utils.LogRawAIResponse("GenerateCompletion", s.ModelName, promptContent, generatedContent, time.Since(requestStart), false)
	return generatedContent, nil
}

// CountTokens requests exact token count for prompt text via NVIDIA NIM tokenize API with subword tokenization fallback.
func (s *NvidiaNimService) CountTokens(ctx context.Context, text string) (int, error) {
	if text == "" {
		return 0, nil
	}

	tokenizeEndpoint := strings.Replace(s.Endpoint, "/chat/completions", "/tokenize", 1)
	payload := nvidiaTokenizeRequest{
		Model:  s.ModelName,
		Prompt: text,
	}

	jsonBytes, errMarshal := json.Marshal(payload)
	if errMarshal != nil {
		return calculateExactSubwordTokens(text), nil
	}

	httpRequest, errReq := http.NewRequestWithContext(ctx, http.MethodPost, tokenizeEndpoint, bytes.NewBuffer(jsonBytes))
	if errReq != nil {
		return calculateExactSubwordTokens(text), nil
	}

	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "application/json")
	if s.APIKey != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+s.APIKey)
	}

	httpResponse, errDo := s.HTTPClient.Do(httpRequest)
	if errDo != nil {
		return calculateExactSubwordTokens(text), nil
	}
	defer httpResponse.Body.Close()

	if httpResponse.StatusCode != http.StatusOK {
		return calculateExactSubwordTokens(text), nil
	}

	bodyBytes, errRead := io.ReadAll(httpResponse.Body)
	if errRead != nil {
		return calculateExactSubwordTokens(text), nil
	}

	var parsedResp nvidiaTokenizeResponse
	if errUnmarshal := json.Unmarshal(bodyBytes, &parsedResp); errUnmarshal == nil {
		if parsedResp.Count > 0 {
			return parsedResp.Count, nil
		}
		if len(parsedResp.Tokens) > 0 {
			return len(parsedResp.Tokens), nil
		}
	}

	return calculateExactSubwordTokens(text), nil
}

func calculateExactSubwordTokens(text string) int {
	words := strings.Fields(text)
	totalTokens := 0
	for _, word := range words {
		subwords := len(word) / 3
		if subwords < 1 {
			subwords = 1
		}
		totalTokens += subwords
	}
	return totalTokens
}

/*
ResolveNvidiaBatchTokenBudget returns the configured total input token budget per NVIDIA NIM batch request.
*/
func ResolveNvidiaBatchTokenBudget() int {
	return parseEnvPositiveInt("NVIDIA_BATCH_TOKEN_BUDGET", maxTargetTokensPerPrompt)
}

/*
CalculateNvidiaJobBatchTokenBudget returns the maximum job-snippet token budget per request after reserving tokens for system instructions and candidate profiles.
*/
func CalculateNvidiaJobBatchTokenBudget(userProfiles []UserProfileData) int {
	totalBudget := ResolveNvidiaBatchTokenBudget()
	basePromptText := buildBatchMatchSystemInstruction(0) + buildBatchMatchUserContent(userProfiles, nil, 0)
	overheadTokens := calculateExactSubwordTokens(basePromptText)
	jobBudget := totalBudget - overheadTokens
	if jobBudget < minJobBatchTokenBudget {
		return minJobBatchTokenBudget
	}
	return jobBudget
}

func buildMultiJobTokenBatches(ctx context.Context, allJobs []JobSnippetData, targetTokenBudget int) [][]JobSnippetData {
	cfg := LoadNvidiaNimConfigFromEnv()
	return buildMultiJobTokenBatchesWithLimits(ctx, allJobs, targetTokenBudget, cfg.MaxJobsPerBatch, cfg.MaxDescLength)
}

func buildMultiJobTokenBatchesWithLimits(ctx context.Context, allJobs []JobSnippetData, targetTokenBudget int, maxBatchJobs int, maxDescLen int) [][]JobSnippetData {
	if maxBatchJobs <= 0 {
		maxBatchJobs = maxJobsPerBatch
	}
	if maxDescLen <= 0 {
		maxDescLen = maxJobDescriptionLength
	}
	var resultBatches [][]JobSnippetData
	var currentBatch []JobSnippetData
	currentTokens := 0

	for _, job := range allJobs {
		snippetText := fmt.Sprintf("ID: %s\nTitle: %s\nCompany: %s\nLocation: %s\nDescription: %s\n",
			job.JobID, job.Title, job.Company, job.Location, truncateTextString(job.Description, maxDescLen))

		itemTokens := calculateExactSubwordTokens(snippetText)

		tokenBudgetExceeded := len(currentBatch) > 0 && currentTokens+itemTokens > targetTokenBudget
		jobCountExceeded := len(currentBatch) >= maxBatchJobs
		if tokenBudgetExceeded || jobCountExceeded {
			resultBatches = append(resultBatches, currentBatch)
			currentBatch = []JobSnippetData{}
			currentTokens = 0
		}

		currentBatch = append(currentBatch, job)
		currentTokens += itemTokens
	}

	if len(currentBatch) > 0 {
		resultBatches = append(resultBatches, currentBatch)
	}

	return resultBatches
}

func (s *NvidiaNimService) evaluateJobBatchWithBackoff(
	ctx context.Context,
	userProfiles []UserProfileData,
	batch []JobSnippetData,
	evaluatedJobIDs map[string]bool,
	syncMutex *sync.Mutex,
	workerID int,
) (bool, bool) {
	expectedResultCount := len(batch) * len(userProfiles)
	batchResult, rawText, promptText, ok, isAPIError := s.callBatchEvaluationAPI(ctx, userProfiles, batch, expectedResultCount, workerID)
	if !ok {
		utils.LogRawAIResponse(fmt.Sprintf("Worker-%d-ERROR", workerID), s.ModelName, promptText, rawText, 0, true)
		return false, isAPIError
	}

	if len(batchResult.Results) == 0 {
		log.Printf("[Worker-%d] Model returned empty results for batch of %d jobs — skipping.", workerID, len(batch))
		utils.LogRawAIResponse(fmt.Sprintf("Worker-%d-EMPTY", workerID), s.ModelName, promptText, rawText, 0, true)
		return false, false
	}

	utils.LogRawAIResponse(fmt.Sprintf("Worker-%d", workerID), s.ModelName, promptText, rawText, 0, false)

	jobSnippetMap := make(map[string]JobSnippetData, len(batch))
	for _, jobItem := range batch {
		jobSnippetMap[jobItem.JobID] = jobItem
	}
	fxService := NewCurrencyService(s.DB, "")
	fxRates := fxService.GetRates(ctx)

	for _, res := range batchResult.Results {
		if res.JobID == "" || res.UserID == "" || !isValidUUIDString(res.JobID) || !isValidUUIDString(res.UserID) {
			continue
		}

		var matchedProfile *UserProfileData
		for profileIndex := range userProfiles {
			if userProfiles[profileIndex].UserID == res.UserID {
				matchedProfile = &userProfiles[profileIndex]
				break
			}
		}

		if matchedProfile != nil {
			applyExperienceAndLocationCaps(&res, matchedProfile)
			if jobItem, exists := jobSnippetMap[res.JobID]; exists {
				ApplyDealbreakerRules(&res, matchedProfile, &jobItem)
			}
		}

		effectiveThreshold := s.effectiveConfig().MatchMinThreshold
		if matchedProfile != nil {
			effectiveThreshold = ResolveEffectiveMatchCutoff(matchedProfile.MatchingStrictness, matchedProfile.MinMatchScoreCutoff, effectiveThreshold)
		}
		isMatch := res.MatchScore >= effectiveThreshold && (res.IsMatched || res.MatchScore >= effectiveThreshold)
		if matchedProfile != nil && (len(matchedProfile.ExcludedKeywords) > 0 || len(matchedProfile.ExcludedCompanies) > 0) && res.MatchScore <= 10 && !res.IsMatched {
			isMatch = false
		}
		upsertErr := upsertUserJobMatchRecord(ctx, s.DB, res.UserID, res.JobID, res.MatchScore, res.MatchReasoning, isMatch, s.ModelName, res.NotificationCriteriaMet)
		if upsertErr != nil {
			log.Printf("[Worker-%d] Upsert error for user %s job %s: %v", workerID, res.UserID, res.JobID, upsertErr)
		}
		var inferredYoEPtr *int
		if res.InferredRequiredYoE >= 0 {
			yoeVal := res.InferredRequiredYoE
			inferredYoEPtr = &yoeVal
		}
		_ = updateJobExtractedMetadataWithRates(
			ctx,
			s.DB,
			res.JobID,
			res.StandardizedLocation,
			res.WorkModel,
			res.SalaryMin,
			res.SalaryMax,
			res.SalaryCurrency,
			res.SalaryPeriod,
			res.EmploymentType,
			inferredYoEPtr,
			fxRates,
		)
		if matchedProfile != nil {
			notifyUserOnHighMatch(ctx, s.DB, s.FCMService, matchedProfile, res.JobID, res.MatchScore, res.MatchReasoning, res.NotificationCriteriaMet)
		}
		syncMutex.Lock()
		evaluatedJobIDs[res.JobID] = true
		syncMutex.Unlock()
	}

	return true, false
}

// callBatchEvaluationAPI issues a single NIM API call for the given batch and returns the parsed
// result, the raw response text, the prompt used, whether the call succeeded structurally, and whether failure was an API error.
func (s *NvidiaNimService) callBatchEvaluationAPI(
	ctx context.Context,
	userProfiles []UserProfileData,
	batch []JobSnippetData,
	expectedResultCount int,
	workerID int,
) (nvidiaBatchResponse, string, string, bool, bool) {
	systemInstruction := buildBatchMatchSystemInstruction(expectedResultCount)
	userContent := buildBatchMatchUserContent(userProfiles, batch, expectedResultCount)
	messages := []nvidiaRequestMessage{
		{
			Role:    "system",
			Content: systemInstruction,
		},
		{
			Role:    "user",
			Content: userContent,
		},
	}
	cfg := s.effectiveConfig()
	payload := nvidiaRequest{
		Model:       s.ModelName,
		Messages:    messages,
		Temperature: cfg.Temperature,
		TopP:        cfg.TopP,
		MaxTokens:   cfg.MaxOutputTokens,
		Stream:      true,
		ChatTemplateKwargs: &nvidiaChatTemplateKwargs{
			ThinkingMode: cfg.ThinkingMode,
		},
	}

	responseBytes, errCall := s.executeNvidiaAPIWithRetry(ctx, payload, workerID)
	if errCall != nil {
		log.Printf("[Worker-%d] API call failed for batch of %d jobs: %v", workerID, len(batch), errCall)
		return nvidiaBatchResponse{}, "", userContent, false, true
	}

	var parsedResponse nvidiaAPIResponse
	if errUnmarshal := json.Unmarshal(responseBytes, &parsedResponse); errUnmarshal != nil {
		log.Printf("[Worker-%d] Unmarshal error for batch of %d jobs: %v", workerID, len(batch), errUnmarshal)
		return nvidiaBatchResponse{}, "", userContent, false, true
	}

	if len(parsedResponse.Choices) == 0 {
		log.Printf("[Worker-%d] Empty choices array for batch of %d jobs", workerID, len(batch))
		return nvidiaBatchResponse{}, "", userContent, false, true
	}

	rawText := parsedResponse.Choices[0].Message.Content
	cleanJSON := sanitizeJSONResponse(rawText)

	var batchResult nvidiaBatchResponse
	if errJSON := json.Unmarshal([]byte(cleanJSON), &batchResult); errJSON != nil {
		log.Printf("[Worker-%d] JSON parse warning for batch of %d jobs: %v. Output will not be counted as API error.", workerID, len(batch), errJSON)
		utils.LogRawAIResponse(fmt.Sprintf("Worker-%d-PARSE-ERROR", workerID), s.ModelName, userContent, "RAW_OUTPUT:\n"+rawText+"\n\nCLEANED_JSON:\n"+cleanJSON, 0, true)
		return nvidiaBatchResponse{}, rawText, userContent, false, false
	}

	return batchResult, rawText, userContent, true, false
}

func (s *NvidiaNimService) executeNvidiaAPIWithRetry(ctx context.Context, payload nvidiaRequest, workerID int) ([]byte, error) {
	if s.APIKey == "" {
		return nil, fmt.Errorf("NVIDIA_API_KEY environment variable is not configured")
	}

	jsonBytes, errMarshal := json.Marshal(payload)
	if errMarshal != nil {
		return nil, fmt.Errorf("failed marshaling request payload: %w", errMarshal)
	}

	cfg := s.effectiveConfig()
	maxAttempts := cfg.MaxRetries
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxRetryAttempts
	}
	baseBackoffSecs := cfg.RetryBackoffBaseSeconds
	if baseBackoffSecs <= 0 {
		baseBackoffSecs = retryBackoffBaseSeconds
	}
	maxBackoffSecs := cfg.RetryBackoffMaxSeconds
	if maxBackoffSecs <= 0 {
		maxBackoffSecs = retryBackoffMaxSeconds
	}
	idleTimeoutSecs := cfg.StreamIdleTimeoutSeconds
	if idleTimeoutSecs <= 0 {
		idleTimeoutSecs = defaultStreamIdleTimeoutSeconds
	}
	streamIdleTimeout := time.Duration(idleTimeoutSecs) * time.Second
	backoffDuration := time.Duration(baseBackoffSecs) * time.Second

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		select {
		case <-s.tokenBucket:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		log.Printf("[Worker-%d] Posting request to %s (Model: %s, Payload: %d bytes, Attempt: %d/%d)...",
			workerID, s.Endpoint, payload.Model, len(jsonBytes), attempt, maxAttempts)
		requestStart := time.Now()

		httpRequest, errReq := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewBuffer(jsonBytes))
		if errReq != nil {
			return nil, fmt.Errorf("failed creating HTTP request: %w", errReq)
		}

		httpRequest.Header.Set("Content-Type", "application/json")
		if payload.Stream {
			httpRequest.Header.Set("Accept", "text/event-stream")
		} else {
			httpRequest.Header.Set("Accept", "application/json")
		}
		httpRequest.Header.Set("Authorization", "Bearer "+s.APIKey)

		httpResponse, errDo := s.HTTPClient.Do(httpRequest)
		if errDo != nil {
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, 0, errDo)
			log.Printf("[Worker-%d] Request error after %v: %v", workerID, time.Since(requestStart), errDo)
			if attempt == maxAttempts {
				return nil, fmt.Errorf("HTTP request failed after %d attempts: %w", maxAttempts, errDo)
			}
			sleepWithJitter(backoffDuration)
			backoffDuration = capBackoffWithMax(backoffDuration*2, maxBackoffSecs)
			continue
		}

		if httpResponse.StatusCode == http.StatusTooManyRequests {
			bodyBytes, _ := io.ReadAll(httpResponse.Body)
			retryAfterHeader := httpResponse.Header.Get("Retry-After")
			httpResponse.Body.Close()
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, httpResponse.StatusCode, fmt.Errorf("%s", string(bodyBytes)))
			log.Printf("[Worker-%d] API returned HTTP 429 (Attempt %d/%d): %s", workerID, attempt, maxAttempts, string(bodyBytes))
			if attempt == maxAttempts {
				return nil, fmt.Errorf("NVIDIA API error HTTP 429 after %d attempts: %s", maxAttempts, string(bodyBytes))
			}
			sleepDuration := backoffDuration
			if retryAfterSeconds, parseErr := strconv.Atoi(retryAfterHeader); parseErr == nil && retryAfterSeconds > 0 {
				retryAfterDuration := time.Duration(retryAfterSeconds) * time.Second
				if retryAfterDuration > sleepDuration {
					sleepDuration = retryAfterDuration
				}
			}
			log.Printf("[Worker-%d] Backing off for %v before retry...", workerID, sleepDuration.Truncate(time.Millisecond))
			sleepWithJitter(sleepDuration)
			backoffDuration = capBackoffWithMax(backoffDuration*2, maxBackoffSecs)
			continue
		}

		if httpResponse.StatusCode != http.StatusOK {
			bodyBytes, _ := io.ReadAll(httpResponse.Body)
			httpResponse.Body.Close()
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, httpResponse.StatusCode, fmt.Errorf("%s", string(bodyBytes)))
			log.Printf("[Worker-%d] API returned error HTTP %d (Attempt %d/%d): %s", workerID, httpResponse.StatusCode, attempt, maxAttempts, string(bodyBytes))
			if attempt == maxAttempts {
				return nil, fmt.Errorf("NVIDIA API error HTTP %d: %s", httpResponse.StatusCode, string(bodyBytes))
			}
			sleepWithJitter(backoffDuration)
			backoffDuration = capBackoffWithMax(backoffDuration*2, maxBackoffSecs)
			continue
		}

		if payload.Stream {
			scanner := bufio.NewScanner(httpResponse.Body)
			var accumulatedBuilder strings.Builder
			reasoningTokenCount := 0
			firstTokenReceived := false
			lastLogTime := time.Now()
			lastChunkTime := time.Now()

			for scanner.Scan() {
				if time.Since(lastChunkTime) > streamIdleTimeout {
					log.Printf("[Worker-%d] Stream idle for %v with zero tokens received. Terminating connection.", workerID, streamIdleTimeout)
					httpResponse.Body.Close()
					idleErr := fmt.Errorf("streaming connection idle timeout: no data received for %v", streamIdleTimeout)
					RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, 0, idleErr)
					return nil, idleErr
				}

				line := strings.TrimSpace(scanner.Text())
				if line == "" || strings.HasPrefix(line, ":") {
					continue
				}

				if strings.HasPrefix(line, "data: ") {
					dataStr := strings.TrimPrefix(line, "data: ")
					if dataStr == "[DONE]" {
						break
					}

					var chunk nvidiaStreamChunk
					if errJson := json.Unmarshal([]byte(dataStr), &chunk); errJson == nil {
						if len(chunk.Choices) > 0 {
							delta := chunk.Choices[0].Delta
							reasoningText := delta.ReasoningContent
							if reasoningText == "" {
								reasoningText = delta.Reasoning
							}

							if reasoningText != "" || delta.Content != "" {
								lastChunkTime = time.Now()
							}
							if reasoningText != "" {
								reasoningTokenCount += len(reasoningText)
								if !firstTokenReceived {
									firstTokenReceived = true
									log.Printf("[STREAM] [Worker-%d] First reasoning token received after %v", workerID, time.Since(requestStart))
								}
							}
							if delta.Content != "" {
								if !firstTokenReceived {
									firstTokenReceived = true
									log.Printf("[STREAM] [Worker-%d] First content token received after %v", workerID, time.Since(requestStart))
								}
								accumulatedBuilder.WriteString(delta.Content)
							}

							if time.Since(lastLogTime) >= 10*time.Second {
								log.Printf("[STREAM] [Worker-%d] Live Progress: Reasoning bytes: %d, Response bytes: %d (Elapsed: %v)",
									workerID, reasoningTokenCount, accumulatedBuilder.Len(), time.Since(requestStart).Truncate(time.Second))
								lastLogTime = time.Now()
							}
						}
					}
				}
			}
			httpResponse.Body.Close()

			accumulatedJSON := accumulatedBuilder.String()
			log.Printf("[STREAM] [Worker-%d] Streaming finished in %v (Reasoning bytes: %d, Response size: %d bytes)",
				workerID, time.Since(requestStart).Truncate(time.Millisecond), reasoningTokenCount, len(accumulatedJSON))

			syntheticResponse := nvidiaAPIResponse{}
			syntheticResponse.Choices = make([]struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			}, 1)
			syntheticResponse.Choices[0].Message.Content = accumulatedJSON

			RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, http.StatusOK, nil)
			return json.Marshal(syntheticResponse)
		}

		bodyBytes, errRead := io.ReadAll(httpResponse.Body)
		httpResponse.Body.Close()
		if errRead != nil {
			RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, 0, errRead)
			return nil, fmt.Errorf("failed reading response body: %w", errRead)
		}
		RecordAIAPICall(ctx, s.DB, "nvidia_nim", payload.Model, http.StatusOK, nil)
		return bodyBytes, nil
	}

	return nil, fmt.Errorf("NVIDIA API call exceeded max retries")
}

// sleepWithJitter sleeps for the given duration scaled by a uniform random jitter in
// [1 - retryBackoffJitterFraction, 1 + retryBackoffJitterFraction], so simultaneous
// workers desynchronise their retries and avoid thundering-herd re-collisions.
func sleepWithJitter(duration time.Duration) {
	jitterMultiplier := 1.0 + (rand.Float64()*2-1)*retryBackoffJitterFraction
	time.Sleep(time.Duration(float64(duration) * jitterMultiplier))
}

func capBackoffWithMax(duration time.Duration, maxSeconds int) time.Duration {
	if maxSeconds <= 0 {
		maxSeconds = retryBackoffMaxSeconds
	}
	maximum := time.Duration(maxSeconds) * time.Second
	if duration > maximum {
		return maximum
	}
	return duration
}

/*
buildBatchMatchSystemInstruction constructs the system instructions, schema, and scoring rules.
*/
func buildBatchMatchSystemInstruction(expectedResultCount int) string {
	currentTimeText := time.Now().Format("January 2006")
	return fmt.Sprintf(`You are an expert AI job-matching evaluation API. Your entire response must be one single valid JSON object containing a "results" array — no prose, no markdown, no code fences, no explanation, no preamble, no postamble. Not a single word outside the JSON.

SCHEMA FORMAT:
{
  "results": [
    {
      "job_id": "<job_id string copied verbatim from JOB LISTINGS>",
      "user_id": "<user_id string copied verbatim from CANDIDATE PROFILES>",
      "standardized_location": "<standardized canonical location e.g. Bengaluru, India or Remote (Global)>",
      "work_model": "<remote|hybrid|onsite>",
      "inferred_required_yoe": <integer minimum required years of experience inferred from JD, title, or requirements>,
      "salary_min": <number or null>,
      "salary_max": <number or null>,
      "salary_currency": <3-letter ISO currency code in original listing currency e.g. "USD", "INR", "EUR", "GBP", "CAD", "SGD", or null>,
      "salary_period": <"yearly"|"monthly"|"stipend"|"hourly"|"weekly"|"daily"|null>,
      "employment_type": <"full_time"|"intern"|"intern_ppo"|"contract"|"part_time"|"freelance"|null>,
      "match_reasoning": "<detailed 2-3 line description detailing location compatibility, compensation conversion check, tech stack overlap, and experience comparison>",
      "match_score": <integer 0-100 consistent with match_reasoning>,
      "is_matched": <true|false>,
      "notification_criteria_met": <true|false>
    }
  ]
}

IMPORTANT: You MUST return exactly %d entries in the "results" array — one for every (job x candidate) pair. An empty array or partial array is invalid.

STANDARDIZED LOCATION & WORK MODEL GUIDELINES:
1. "standardized_location": Extract and standardize the location from the job's title, location, and description:
   - Canonical format: "City, Country" or "City, State, USA" (e.g. "Bengaluru, India", "Pune, India", "London, United Kingdom", "San Francisco, CA, USA", "New York, NY, USA").
   - If multiple distinct cities/offices are offered, join them with semicolons.
   - If 100%% unrestricted global remote: write "Remote (Global)".
   - If remote with country/region restrictions: write "Remote (US)", "Remote (India)", "Remote (Europe)", "Remote (APAC)", or "Remote (LatAm)".
   - If city-specific remote: write "Bengaluru, India (Remote)" or "San Francisco, CA, USA (Remote)".

2. "work_model": Extract the work arrangement permitted for the role:
   - "remote": Role can be performed 100%% from home.
   - "hybrid": Role requires regular in-office presence.
   - "onsite": Role requires 100%% physical presence in office/facility.
   - If multiple options are offered: join with commas (e.g. "hybrid, remote").

SCORING INSTRUCTIONS & CONSTRAINTS:
1. LOCATION COMPATIBILITY (STRICTEST FILTER):
   - Check the candidate's Country, Preferred Locations, and Work Model Preference against the job's location and description.
   - Candidate location is evaluated strictly at the Country level. NEVER penalize a candidate or speculate about relocation if a job is located within the candidate's specified Country or matches their Preferred Locations.
   - STRICT PROHIBITION ON SPECULATING RELOCATION: You MUST NEVER assume, speculate, or suggest that a candidate can, will, or wants to relocate internationally. DO NOT write in "match_reasoning": "match if candidate can relocate", "good fit if willing to relocate", "potential match if they move", or any variation. International relocation is STRICTLY FORBIDDEN as a justification for a match.
   - HARD LOCATION MISMATCH (SCORE CAP: 0-10, IS_MATCHED: FALSE):
     * If a job requires on-site or hybrid attendance in a foreign country the candidate does not reside in and did not list as preferred -> MAXIMUM SCORE CAP: 0-10. is_matched MUST be false. Technical skills CANNOT overcome this.
     * If a job requires local citizenship, residency, or work authorization the candidate lacks (e.g., citizenship required without sponsorship, Security Clearance) -> MAXIMUM SCORE CAP: 0-10. is_matched MUST be false.
     * If a remote job is restricted to a domestic market or timezone incompatible with the candidate -> MAXIMUM SCORE CAP: 0-10. is_matched MUST be false.
     * For all hard location mismatches, "match_reasoning" must explicitly state the country or work authorization incompatibility. NEVER suggest relocation.
   - REGIONAL REMOTE (SCORE CAP: 60-80):
     * Only if a job is remote and explicitly open to the candidate's region/timezone.
   - EXACT MATCH / 100%% UNRESTRICTED GLOBAL REMOTE:
     * If the job is located within the candidate's Country, matches the candidate's preferred locations, OR is 100%% unrestricted global remote ("Worldwide", "Anywhere", "Global Remote", "Work from anywhere in the world") with NO foreign domestic country restrictions -> Full technical score allowed.

2. EXPERIENCE GAP (HARD SCORE CAPS):
   - Compare the candidate's Years of Experience (YoE) against the job's minimum required YoE stated in the JD. Current date: %s.
   - If no explicit YoE is stated, infer from level: Intern = 0 | Junior/Associate = 0-2 | Mid-Level = 2-4 | Senior/Lead = 4-6 | Staff/Architect = 6-8 | Principal/Director = 8+.
   - If Job Required YoE > (Candidate YoE + 3): MAXIMUM SCORE CAP: 0-25. Skill match cannot overcome a 3+ year experience deficit.
   - If Job Required YoE is (Candidate YoE + 1) to (Candidate YoE + 2): MAXIMUM SCORE CAP: 55-70. Stretch role.
   - If Candidate YoE >= Job Required YoE: Award +10 to +15 bonus points to the technical match score.
   - ENTRY-LEVEL / FRESHER ROLES (0-12 months, 0-1 year, or 0-2 years):
     * If the candidate is a fresher / student (Candidate YoE = 0), and the job is entry-level, junior, graduate, or specifies 0-12 months / 0-1 YoE:
       This is an EXACT EXPERIENCE FIT (NOT a stretch role and NOT an experience deficit).
       Evaluate technical fit directly against skills, coursework, and projects (80-95%% for strong technical stack and project overlap).
       NEVER penalize or cap a candidate's score to 0-25 simply because they have 0 formal YoE when the job is explicitly entry-level or junior!

3. HIGH MATCH (85-100):
   - ONLY for jobs where location matches cleanly (Exact Match / Global Remote), candidate meets or exceeds required YoE, and strong tech stack overlap exists.

4. IS_MATCHED FLAG:
   - Set is_matched to true IF AND ONLY IF match_score meets or exceeds the candidate's Minimum Match Score Cutoff (default 35 if unspecified) AND there is NO location mismatch, dealbreaker violation, or disqualification required by the candidate's Custom Matching Prompt.
   - If a job has a location mismatch, Excluded Keyword/Company dealbreaker, or Custom Matching Prompt rejection (match_score <= 20), is_matched MUST be false.

5. REASONING:
   - "match_reasoning" must be 2-3 clear, natural sentences explaining: (1) location verification & compatibility, (2) technical stack overlap & missing skills, and (3) experience comparison.

6. NOTIFICATION CRITERIA EVALUATION:
   - Each candidate profile may optionally specify "Notification Criteria".
   - If the candidate profile does NOT contain "Notification Criteria" (or it is empty), set "notification_criteria_met" to true.
   - If the candidate profile DOES specify "Notification Criteria", evaluate whether this job listing satisfies all the candidate's custom criteria. Set "notification_criteria_met" to true IF AND ONLY IF the job satisfies the candidate's criteria, otherwise set to false.
   - STRICT NEGATIVE FILTERING MANDATE:
     * Disqualify Standalone Internships: If candidate criteria states "disqualify standalone internships without PPO" or requires direct full-time or internship with conversion/PPO, any job with employment_type="intern" or title containing "Intern" that does NOT explicitly promise full-time conversion or a PPO in the text MUST have "notification_criteria_met": false. NEVER set it to true just because technical skills or match_score are high!
     * Role & Discipline Alignment: If candidate criteria restricts notifications to specific disciplines/roles (e.g. software/tech engineering) or disqualifies non-technical roles (e.g. Sales, Marketing, Video Editing, Human Resources, Business Development, Operations), any job belonging to a disqualified or unrelated field MUST have "notification_criteria_met": false. Even if candidate preferences in the feed allow "All Roles", "notification_criteria_met" strictly protects push notifications and must reject unrelated roles!
     * Compensation Floor: If candidate criteria sets a compensation floor (in any currency, e.g. annual salary or monthly stipend): If compensation is stated anywhere in the listing and is below the threshold, "notification_criteria_met" MUST be false. If no compensation is stated in the listing, do NOT reject unless candidate explicitly requires stated compensation.
     * Reject on Any Violation: If the job violates ANY single condition in the candidate's notification criteria, "notification_criteria_met" MUST be false.
   - INDEPENDENCE MANDATE: "notification_criteria_met" is an isolated alerting flag for push notifications only and does not by itself alter "match_score" or "is_matched". However, "match_score" and "is_matched" MUST still strictly enforce all scoring rules in Section 8 (including the candidate's Custom Matching Prompt, Target Seniorities, Target Employment Types, Excluded Keywords/Companies, and Minimum Compensation Target) whenever specified in the candidate profile.

7. SALARY & EMPLOYMENT TYPE EXTRACTION RULES:
   - "salary_min" and "salary_max":
     * Values MUST be plain numeric amounts without formatting, currency symbols, commas, or abbreviations (e.g. 120000, 150000, 25000, or exact decimals like 41.62 for hourly wages).
     * NEVER convert salaries into USD or any other currency when populating "salary_min", "salary_max", and "salary_currency". Always record the EXACT original currency stated in the job listing (e.g. keep INR jobs in INR, EUR jobs in EUR, GBP jobs in GBP, USD jobs in USD).
     * If Indian compensation is given in LPA (e.g. 12 LPA, 15-20 LPA), record the full annual INR number (12 LPA -> 1200000, 15-20 LPA -> salary_min: 1500000, salary_max: 2000000), salary_currency: "INR", salary_period: "yearly".
     * If a single exact number is given (e.g. "$120k/year", "₹25,000/month", "$45.50/hr"), set both salary_min and salary_max to that exact numeric amount in the original currency.
     * Extract stipends for internships carefully: Look for "Stipend: Up to ₹10,000", "₹15,000/month", "Stipend: 25k/month", etc. Set salary_min and salary_max to the integer (e.g. 10000), salary_currency to exact listing currency (e.g. "INR"), and salary_period to "stipend" or "monthly".
     * If unpaid, volunteer, equity-only, or no numerical salary is found in the JD: set "salary_min", "salary_max", "salary_currency", and "salary_period" strictly to null.
   - "salary_currency": Exact 3-letter ISO code from the listing ("USD", "INR", "EUR", "GBP", "CAD", "SGD", "AUD", "JPY", "AED", "CHF", etc.). Null if no salary.
   - "salary_period": "yearly", "monthly", "stipend", "hourly", "weekly", or "daily". Null if no salary.
   - "employment_type":
     * "intern": Pure internship (with or without stipend). If stipend is given, extract it (e.g. 25000, "INR", "monthly").
     * "intern_ppo": Internship offering a Pre-Placement Offer (PPO) or full-time conversion after internship.
       - If intern stipend is given and PPO salary is NOT given: extract only the intern stipend and period "monthly", and set employment_type to "intern_ppo".
       - If only intern in job and no PPO: set employment_type to "intern" and only show intern salary.
     * "full_time": Permanent full-time position.
     * "contract": Contractor, fixed-term, or C2C position.
     * "part_time": Part-time engagement with reduced weekly hours.
     * "freelance": Freelance or project-based engagement.
     * If unspecified, default to "full_time" unless title indicates internship, part-time, or contract.

8. CUSTOM MATCHING PROMPT, FX COMPENSATION CONVERSION & DEALBREAKERS (HIGHEST SCORING PRECEDENCE):
   - Each candidate may define "Custom Matching Prompt", "Target Seniorities", "Target Employment Types", "Excluded Keywords/Companies", "Minimum Compensation Target", and optional "AI Feedback Calibration Stats".
   - Custom Matching Prompt directly governs and OVERRIDES default "match_score", "is_matched", and "match_reasoning" (unlike "Notification Criteria", which only sets "notification_criteria_met"). Follow every filtering rule, score cap, and rejection threshold in Custom Matching Prompt even if technical skills overlap.
   - Enforce Target Employment Types and Target Seniorities when specified (e.g., if Target Employment Types is "full_time" only, do NOT score standalone "intern" roles as matched).
   - Use the supplied Reference FX Rates to convert any disclosed salary/stipend across currencies and periods (e.g. monthly x 12, hourly, LPA, annual) into comparable annual amounts before comparing against Candidate Minimum Compensation Target or Custom Matching Prompt pay floors.
   - If a job violates Excluded Keywords or Excluded Companies (dealbreakers), cap "match_score" at <= 10 and set "is_matched" to false.
   - Gently incorporate Feedback Calibration preferences when scoring ambiguous borderline roles without overriding explicit skill, experience, Custom Matching Prompt, or hard location rules.`, expectedResultCount, currentTimeText)
}

/*
resolveCandidateCountry extracts the candidate's country name, falling back to extracting country from location if country is empty.
*/
func resolveCandidateCountry(candidateCountry string, fallbackLocation string) string {
	trimmedCountry := strings.TrimSpace(candidateCountry)
	if trimmedCountry != "" {
		return trimmedCountry
	}
	trimmedFallback := strings.TrimSpace(fallbackLocation)
	if trimmedFallback == "" {
		return "Not specified"
	}
	locationTokens := strings.Split(trimmedFallback, ",")
	lastToken := strings.TrimSpace(locationTokens[len(locationTokens)-1])
	if lastToken != "" {
		return lastToken
	}
	return trimmedFallback
}

/*
ResolveCandidateCountryForTest exposes country resolution logic for unit test verification.
*/
func ResolveCandidateCountryForTest(candidateCountry string, fallbackLocation string) string {
	return resolveCandidateCountry(candidateCountry, fallbackLocation)
}

/*
BuildBatchMatchSystemInstructionForTest exposes batch match system instruction construction for unit test verification.
*/
func BuildBatchMatchSystemInstructionForTest(expectedResultCount int) string {
	return buildBatchMatchSystemInstruction(expectedResultCount)
}

/*
buildBatchMatchUserContent constructs the input payload containing candidate profiles and job snippets.
*/
func buildBatchMatchUserContent(userProfiles []UserProfileData, jobsBatch []JobSnippetData, expectedResultCount int) string {
	var builder strings.Builder

	builder.WriteString("### CANDIDATE PROFILES\n")
	for _, profile := range userProfiles {
		var profileSections []string
		if profile.ParsedBio != "" {
			profileSections = append(profileSections, "Summary:\n"+profile.ParsedBio)
		}
		if profile.SkillsSummary != "" {
			profileSections = append(profileSections, "Key Technical Skills:\n"+profile.SkillsSummary)
		}
		if profile.ProjectsSummary != "" {
			profileSections = append(profileSections, "Featured Projects:\n"+profile.ProjectsSummary)
		}
		if profile.WorkHistory != "" {
			profileSections = append(profileSections, "Work Experience:\n"+profile.WorkHistory)
		}
		if profile.EducationSummary != "" {
			profileSections = append(profileSections, "Education:\n"+profile.EducationSummary)
		}
		if profile.ResearchPatentsSummary != "" {
			profileSections = append(profileSections, "Research & Patents:\n"+profile.ResearchPatentsSummary)
		}
		if profile.OpenSourceSummary != "" {
			profileSections = append(profileSections, "Open Source Contributions:\n"+profile.OpenSourceSummary)
		}
		if profile.CertificationsSummary != "" {
			profileSections = append(profileSections, "Certifications:\n"+profile.CertificationsSummary)
		}
		if profile.AchievementsSummary != "" {
			profileSections = append(profileSections, "Achievements:\n"+profile.AchievementsSummary)
		}
		if profile.MasterCVText != "" && !strings.Contains(profile.ParsedBio, profile.MasterCVText) {
			profileSections = append(profileSections, "Additional Context:\n"+profile.MasterCVText)
		}
		combinedProfileText := strings.Join(profileSections, "\n\n")

		candidateCountry := resolveCandidateCountry(profile.Country, profile.CurrentLocation)
		criteriaPrompt := strings.TrimSpace(profile.NotificationPromptCriteria)
		criteriaLine := ""
		if criteriaPrompt != "" {
			criteriaLine = fmt.Sprintf("CRITICAL NOTIFICATION CRITERIA (Candidate Alert Filter - MUST satisfy to set notification_criteria_met=true):\n%s\n", criteriaPrompt)
		}
		candidateYoEString := fmt.Sprintf("%d", profile.ExperienceYears)
		if profile.ExperienceYears == 0 {
			candidateYoEString = "0 (Fresher / Student - Target: Entry-Level & Junior Roles)"
		}
		preferredRolesString := strings.Join(profile.PreferredRoles, ", ")
		if preferredRolesString == "" || preferredRolesString == "All Roles" {
			preferredRolesString = "All Roles (Feed allows exploring all roles; notifications strictly require alignment with candidate core discipline/skills)"
		}
		var customMatchingBlock strings.Builder
		if strings.TrimSpace(profile.MatchingStrictness) != "" || profile.MinMatchScoreCutoff > 0 {
			effectiveCutoff := ResolveEffectiveMatchCutoff(profile.MatchingStrictness, profile.MinMatchScoreCutoff, matchScoreMinThreshold)
			fmt.Fprintf(&customMatchingBlock, "Matching Strictness: %s (Minimum Match Score Cutoff: %d%%)\n", profile.MatchingStrictness, effectiveCutoff)
		}
		if len(profile.TargetSeniorities) > 0 {
			fmt.Fprintf(&customMatchingBlock, "Target Seniorities: %s\n", strings.Join(profile.TargetSeniorities, ", "))
		}
		if len(profile.TargetEmploymentTypes) > 0 {
			fmt.Fprintf(&customMatchingBlock, "Target Employment Types: %s\n", strings.Join(profile.TargetEmploymentTypes, ", "))
		}
		if len(profile.ExcludedKeywords) > 0 {
			fmt.Fprintf(&customMatchingBlock, "Excluded Keywords (Dealbreakers): %s\n", strings.Join(profile.ExcludedKeywords, ", "))
		}
		if len(profile.ExcludedCompanies) > 0 {
			fmt.Fprintf(&customMatchingBlock, "Excluded Companies (Dealbreakers): %s\n", strings.Join(profile.ExcludedCompanies, ", "))
		}
		if strings.TrimSpace(profile.CustomMatchingPrompt) != "" {
			fmt.Fprintf(&customMatchingBlock, "Custom Matching Prompt (Candidate Scoring Instructions):\n%s\n", strings.TrimSpace(profile.CustomMatchingPrompt))
		}
		if strings.TrimSpace(profile.FXPromptText) != "" {
			fmt.Fprintf(&customMatchingBlock, "%s\n", strings.TrimSpace(profile.FXPromptText))
		}
		if profile.UseFeedbackCalibration && strings.TrimSpace(profile.CalibrationPromptText) != "" {
			fmt.Fprintf(&customMatchingBlock, "AI Feedback Calibration Stats (Apply gently to future scoring):\n%s\n", strings.TrimSpace(profile.CalibrationPromptText))
		}

		fmt.Fprintf(&builder, "User ID: %s\nCandidate Country: %s\nCandidate YoE: %s\nPreferred Locations: %s\nWork Model Preference: %s\nPreferred Roles: %s\n%s%sProfile & Resume Context:\n%s\n\n",
			profile.UserID, candidateCountry, candidateYoEString, strings.Join(profile.PreferredLocations, ", "), profile.WorkModel, preferredRolesString, customMatchingBlock.String(), criteriaLine, combinedProfileText)
	}

	builder.WriteString("### JOB LISTINGS TO EVALUATE\n")
	maxDescLen := LoadNvidiaNimConfigFromEnv().MaxDescLength
	for _, job := range jobsBatch {
		fmt.Fprintf(&builder, "---\nID: %s\nTitle: %s\nCompany: %s\nLocation: %s\nDescription:\n%s\n\n",
			job.JobID, job.Title, job.Company, job.Location, truncateTextString(job.Description, maxDescLen))
	}

	fmt.Fprintf(&builder, "NOW OUTPUT THE JSON. Exactly %d entries. No other text. Start with '{' and end with '}'.\n", expectedResultCount)
	return builder.String()
}

/*
BuildBatchMatchUserContentForTest exposes batch match user content construction for unit test verification.
*/
func BuildBatchMatchUserContentForTest(userProfiles []UserProfileData, jobsBatch []JobSnippetData, expectedResultCount int) string {
	return buildBatchMatchUserContent(userProfiles, jobsBatch, expectedResultCount)
}

/*
buildMultiJobPrompt constructs the evaluation prompt for a batch of jobs against a set of user profiles.
*/
func buildMultiJobPrompt(userProfiles []UserProfileData, jobsBatch []JobSnippetData, expectedResultCount int) string {
	return buildBatchMatchUserContent(userProfiles, jobsBatch, expectedResultCount)
}

// FetchAllUserProfiles retrieves all users with AI matching enabled.
func (s *NvidiaNimService) FetchAllUserProfiles(ctx context.Context) ([]UserProfileData, error) {
	return fetchAllActiveUserProfiles(ctx, s.DB)
}

// FetchSingleUserProfile retrieves candidate background data for a specific user ID.
func (s *NvidiaNimService) FetchSingleUserProfile(ctx context.Context, targetUserID string) (*UserProfileData, error) {
	return fetchSingleUserProfileByID(ctx, s.DB, targetUserID)
}

// FetchUnevaluatedJobs retrieves recent unevaluated job listings from the database.
func (s *NvidiaNimService) FetchUnevaluatedJobs(ctx context.Context) ([]JobSnippetData, error) {
	return fetchRecentUnevaluatedJobs(ctx, s.DB)
}

// FetchJobsUnmatchedForUser retrieves unevaluated jobs specific to a given user.
func (s *NvidiaNimService) FetchJobsUnmatchedForUser(ctx context.Context, targetUserID string) ([]JobSnippetData, error) {
	return fetchUnmatchedJobsForSingleUser(ctx, s.DB, targetUserID)
}

func scanCandidateProfileRecord(rowScanner interface{ Scan(dest ...any) error }) (*UserProfileData, error) {
	var (
		item                UserProfileData
		workModelsJSON      []byte
		skillsJSON          []byte
		projectsJSON        []byte
		experiencesJSON     []byte
		educationJSON       []byte
		achievementsJSON    []byte
		certificationsJSON  []byte
		researchPatentsJSON     []byte
		openSourceJSON          []byte
		targetSenioritiesJSON   []byte
		targetEmpTypesJSON      []byte
		excludedKeywordsJSON    []byte
		excludedCompaniesJSON   []byte
	)

	scanErr := rowScanner.Scan(
		&item.UserID,
		&item.Email,
		&item.ParsedBio,
		&item.MasterCVText,
		&item.PreferredRoles,
		&item.PreferredLocations,
		&workModelsJSON,
		&item.ExperienceYears,
		&item.CurrentLocation,
		&item.Country,
		&item.MatchThresholdNotificationEnabled,
		&item.MatchThresholdPercentage,
		&item.NotificationPromptCriteria,
		&item.NotificationEvaluationMode,
		&skillsJSON,
		&projectsJSON,
		&experiencesJSON,
		&educationJSON,
		&achievementsJSON,
		&certificationsJSON,
		&researchPatentsJSON,
		&openSourceJSON,
		&item.FCMToken,
		&item.CustomMatchingPrompt,
		&item.MatchingStrictness,
		&item.MinMatchScoreCutoff,
		&targetSenioritiesJSON,
		&targetEmpTypesJSON,
		&excludedKeywordsJSON,
		&excludedCompaniesJSON,
		&item.MinSalary,
		&item.Currency,
		&item.PreferredSalaryPeriod,
		&item.UseFeedbackCalibration,
	)
	if scanErr != nil {
		return nil, scanErr
	}

	if len(targetSenioritiesJSON) > 0 {
		_ = json.Unmarshal(targetSenioritiesJSON, &item.TargetSeniorities)
	}
	if len(targetEmpTypesJSON) > 0 {
		_ = json.Unmarshal(targetEmpTypesJSON, &item.TargetEmploymentTypes)
	}
	if len(excludedKeywordsJSON) > 0 {
		_ = json.Unmarshal(excludedKeywordsJSON, &item.ExcludedKeywords)
	}
	if len(excludedCompaniesJSON) > 0 {
		_ = json.Unmarshal(excludedCompaniesJSON, &item.ExcludedCompanies)
	}

	var workModels []string
	if len(workModelsJSON) > 0 {
		_ = json.Unmarshal(workModelsJSON, &workModels)
	}
	if len(workModels) > 0 {
		if len(workModels) == 1 && strings.EqualFold(workModels[0], "any") {
			item.WorkModel = "Any (Remote, Hybrid, On-site)"
		} else {
			item.WorkModel = strings.Join(workModels, ", ")
		}
	} else {
		item.WorkModel = "Any"
	}

	var rawSkills []string
	if len(skillsJSON) > 0 {
		_ = json.Unmarshal(skillsJSON, &rawSkills)
	}
	if len(rawSkills) > 0 {
		item.SkillsSummary = strings.Join(rawSkills, ", ")
	}

	var rawProjects []candidateProjectItem
	if len(projectsJSON) > 0 {
		_ = json.Unmarshal(projectsJSON, &rawProjects)
	}
	if len(rawProjects) > 0 {
		var projectDescriptions []string
		for _, proj := range rawProjects {
			durationInfo := ""
			if proj.Duration != "" {
				durationInfo = fmt.Sprintf(" [%s]", proj.Duration)
			}
			extraLinks := ""
			if proj.GithubURL != "" && proj.DeploymentURL != "" {
				extraLinks = fmt.Sprintf(" (GitHub: %s, Live: %s)", proj.GithubURL, proj.DeploymentURL)
			} else if proj.GithubURL != "" {
				extraLinks = fmt.Sprintf(" (GitHub: %s)", proj.GithubURL)
			} else if proj.DeploymentURL != "" {
				extraLinks = fmt.Sprintf(" (Live: %s)", proj.DeploymentURL)
			} else if proj.Link != "" {
				extraLinks = fmt.Sprintf(" (%s)", proj.Link)
			}
			projectDescriptions = append(projectDescriptions, fmt.Sprintf("- %s%s (%s)%s: %s", proj.Title, durationInfo, strings.Join(proj.TechStack, ", "), extraLinks, proj.Description))
		}
		item.ProjectsSummary = strings.Join(projectDescriptions, "\n")
	}

	var rawExperiences []candidateExperienceItem
	if len(experiencesJSON) > 0 {
		_ = json.Unmarshal(experiencesJSON, &rawExperiences)
	}
	if len(rawExperiences) > 0 {
		var experienceDescriptions []string
		for _, exp := range rawExperiences {
			experienceDescriptions = append(experienceDescriptions, fmt.Sprintf("- %s at %s (%s): %s", exp.Role, exp.Company, exp.Duration, exp.Highlights))
		}
		item.WorkHistory = strings.Join(experienceDescriptions, "\n")
	}

	var rawEducation []candidateEducationItem
	if len(educationJSON) > 0 {
		_ = json.Unmarshal(educationJSON, &rawEducation)
	}
	if len(rawEducation) > 0 {
		var educationDescriptions []string
		for _, edu := range rawEducation {
			educationDescriptions = append(educationDescriptions, fmt.Sprintf("- %s, %s (%s, %s)", edu.Degree, edu.Institution, edu.Year, edu.Grade))
		}
		item.EducationSummary = strings.Join(educationDescriptions, "\n")
	}

	var rawAchievements []candidateAchievementItem
	if len(achievementsJSON) > 0 {
		_ = json.Unmarshal(achievementsJSON, &rawAchievements)
	}
	if len(rawAchievements) > 0 {
		var achievementDescriptions []string
		for _, ach := range rawAchievements {
			dateInfo := ""
			if ach.Date != "" {
				dateInfo = fmt.Sprintf(" (%s)", ach.Date)
			}
			linkInfo := ""
			if ach.Link != "" {
				linkInfo = fmt.Sprintf(" [Link: %s]", ach.Link)
			}
			achievementDescriptions = append(achievementDescriptions, fmt.Sprintf("- %s%s: %s%s", ach.Title, dateInfo, ach.Details, linkInfo))
		}
		item.AchievementsSummary = strings.Join(achievementDescriptions, "\n")
	}

	var rawCertifications []candidateCertificationItem
	if len(certificationsJSON) > 0 {
		_ = json.Unmarshal(certificationsJSON, &rawCertifications)
	}
	if len(rawCertifications) > 0 {
		var certDescriptions []string
		for _, cert := range rawCertifications {
			dateInfo := ""
			if cert.Date != "" {
				dateInfo = fmt.Sprintf(" (%s)", cert.Date)
			}
			linkInfo := ""
			if cert.Link != "" {
				linkInfo = fmt.Sprintf(" [Link: %s]", cert.Link)
			}
			certDescriptions = append(certDescriptions, fmt.Sprintf("- %s by %s%s%s", cert.Name, cert.Issuer, dateInfo, linkInfo))
		}
		item.CertificationsSummary = strings.Join(certDescriptions, "\n")
	}

	var rawResearchPatents []candidateResearchPatentItem
	if len(researchPatentsJSON) > 0 {
		_ = json.Unmarshal(researchPatentsJSON, &rawResearchPatents)
	}
	if len(rawResearchPatents) > 0 {
		var researchDescriptions []string
		for _, rp := range rawResearchPatents {
			var details []string
			if rp.Authors != "" {
				details = append(details, rp.Authors)
			}
			if rp.PublicationOrPatentNumber != "" {
				details = append(details, rp.PublicationOrPatentNumber)
			}
			if rp.Date != "" {
				details = append(details, rp.Date)
			}
			if rp.Link != "" {
				details = append(details, fmt.Sprintf("Link: %s", rp.Link))
			}
			detailText := ""
			if len(details) > 0 {
				detailText = fmt.Sprintf(" (%s)", strings.Join(details, ", "))
			}
			descriptionText := ""
			if rp.Description != "" {
				descriptionText = fmt.Sprintf(": %s", rp.Description)
			}
			researchDescriptions = append(researchDescriptions, fmt.Sprintf("- %s%s%s", rp.Title, detailText, descriptionText))
		}
		item.ResearchPatentsSummary = strings.Join(researchDescriptions, "\n")
	}

	var rawOpenSource []candidateOpenSourceItem
	if len(openSourceJSON) > 0 {
		_ = json.Unmarshal(openSourceJSON, &rawOpenSource)
	}
	if len(rawOpenSource) > 0 {
		var openSourceDescriptions []string
		for _, osItem := range rawOpenSource {
			roleText := ""
			if osItem.ContributionRole != "" {
				roleText = fmt.Sprintf(" [%s]", osItem.ContributionRole)
			}
			durationText := ""
			if osItem.Duration != "" {
				durationText = fmt.Sprintf(" (%s)", osItem.Duration)
			}
			techText := ""
			if len(osItem.TechStack) > 0 {
				techText = fmt.Sprintf(" (%s)", strings.Join(osItem.TechStack, ", "))
			}
			descriptionText := ""
			if osItem.Description != "" {
				descriptionText = fmt.Sprintf(": %s", osItem.Description)
			}
			openSourceDescriptions = append(openSourceDescriptions, fmt.Sprintf("- %s%s%s%s%s", osItem.ProjectName, roleText, durationText, techText, descriptionText))
		}
		item.OpenSourceSummary = strings.Join(openSourceDescriptions, "\n")
	}

	calculatedYoE := calculateTotalExperienceYears(item.MasterCVText)
	if calculatedYoE == 0 && len(rawExperiences) > 0 {
		calculatedYoE = calculateTotalExperienceYearsFromItems(rawExperiences)
	}
	item.ExperienceYears = calculatedYoE

	return &item, nil
}

func fetchAllActiveUserProfiles(ctx context.Context, databasePool *pgxpool.Pool) ([]UserProfileData, error) {
	if databasePool == nil {
		return nil, fmt.Errorf("database pool is not initialized")
	}
	sqlQuery := `
		SELECT 
			u.id, 
			u.primary_email, 
			COALESCE(NULLIF(up.bio_experience_text, ''), NULLIF(u.parsed_experience->>'bio_summary', ''), NULLIF(up.master_cv_text, ''), ''),
			COALESCE(up.master_cv_text, ''), 
			COALESCE(up.target_roles, '[]'::jsonb),
			COALESCE(up.target_locations, '[]'::jsonb), 
			COALESCE(up.work_models, '[]'::jsonb), 
			0,
			COALESCE(NULLIF(up.location, ''), NULLIF(u.location, ''), ''),
			COALESCE(NULLIF(up.country, ''), ''),
			COALESCE(up.match_threshold_notification_enabled, false),
			COALESCE(up.match_threshold_percentage, 80),
			COALESCE(up.notification_prompt_criteria, ''),
			COALESCE(up.notification_evaluation_mode, 'both'),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.skills, '[]'::jsonb)) > 0 THEN up.skills ELSE u.parsed_experience->'skills' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.projects, '[]'::jsonb)) > 0 THEN up.projects ELSE u.parsed_experience->'projects' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.experiences, '[]'::jsonb)) > 0 THEN up.experiences ELSE u.parsed_experience->'experience' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.education, '[]'::jsonb)) > 0 THEN up.education ELSE u.parsed_experience->'education' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.achievements, '[]'::jsonb)) > 0 THEN up.achievements ELSE u.parsed_experience->'achievements' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.certifications, '[]'::jsonb)) > 0 THEN up.certifications ELSE u.parsed_experience->'certifications' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.research_patents, '[]'::jsonb)) > 0 THEN up.research_patents ELSE u.parsed_experience->'research_patents' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.open_source_contributions, '[]'::jsonb)) > 0 THEN up.open_source_contributions ELSE u.parsed_experience->'open_source_contributions' END, '[]'::jsonb),
			COALESCE(u.fcm_token, ''),
			COALESCE(up.custom_matching_prompt, ''),
			COALESCE(up.matching_strictness, 'balanced'),
			COALESCE(up.min_match_score_cutoff, 35),
			COALESCE(up.target_seniorities, '[]'::jsonb),
			COALESCE(up.target_employment_types, '[]'::jsonb),
			COALESCE(up.excluded_keywords, '[]'::jsonb),
			COALESCE(up.excluded_companies, '[]'::jsonb),
			COALESCE(up.min_salary, 0),
			COALESCE(up.currency, 'USD'),
			COALESCE(up.preferred_salary_period, 'yearly'),
			COALESCE(up.use_feedback_calibration, true)
		FROM users u
		LEFT JOIN user_preferences up ON u.id = up.user_id
		WHERE u.ai_matching_enabled = true;
	`
	rows, errQuery := databasePool.Query(ctx, sqlQuery)
	if errQuery != nil {
		return nil, errQuery
	}
	defer rows.Close()

	fxService := NewCurrencyService(databasePool, "")
	calibService := NewMatchCalibrationService(databasePool)
	var profiles []UserProfileData
	for rows.Next() {
		profile, scanErr := scanCandidateProfileRecord(rows)
		if scanErr == nil && profile != nil {
			enrichCandidateMatchingContext(ctx, profile, fxService, calibService)
			profiles = append(profiles, *profile)
		}
	}
	return profiles, nil
}

func fetchSingleUserProfileByID(ctx context.Context, databasePool *pgxpool.Pool, targetUserID string) (*UserProfileData, error) {
	if databasePool == nil {
		return nil, fmt.Errorf("database pool is not initialized")
	}
	sqlQuery := `
		SELECT 
			u.id, 
			u.primary_email, 
			COALESCE(NULLIF(up.bio_experience_text, ''), NULLIF(u.parsed_experience->>'bio_summary', ''), NULLIF(up.master_cv_text, ''), ''),
			COALESCE(up.master_cv_text, ''), 
			COALESCE(up.target_roles, '[]'::jsonb), 
			COALESCE(up.target_locations, '[]'::jsonb), 
			COALESCE(up.work_models, '[]'::jsonb), 
			0,
			COALESCE(NULLIF(up.location, ''), NULLIF(u.location, ''), ''),
			COALESCE(NULLIF(up.country, ''), ''),
			COALESCE(up.match_threshold_notification_enabled, false),
			COALESCE(up.match_threshold_percentage, 80),
			COALESCE(up.notification_prompt_criteria, ''),
			COALESCE(up.notification_evaluation_mode, 'both'),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.skills, '[]'::jsonb)) > 0 THEN up.skills ELSE u.parsed_experience->'skills' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.projects, '[]'::jsonb)) > 0 THEN up.projects ELSE u.parsed_experience->'projects' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.experiences, '[]'::jsonb)) > 0 THEN up.experiences ELSE u.parsed_experience->'experience' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.education, '[]'::jsonb)) > 0 THEN up.education ELSE u.parsed_experience->'education' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.achievements, '[]'::jsonb)) > 0 THEN up.achievements ELSE u.parsed_experience->'achievements' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.certifications, '[]'::jsonb)) > 0 THEN up.certifications ELSE u.parsed_experience->'certifications' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.research_patents, '[]'::jsonb)) > 0 THEN up.research_patents ELSE u.parsed_experience->'research_patents' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(up.open_source_contributions, '[]'::jsonb)) > 0 THEN up.open_source_contributions ELSE u.parsed_experience->'open_source_contributions' END, '[]'::jsonb),
			COALESCE(u.fcm_token, ''),
			COALESCE(up.custom_matching_prompt, ''),
			COALESCE(up.matching_strictness, 'balanced'),
			COALESCE(up.min_match_score_cutoff, 35),
			COALESCE(up.target_seniorities, '[]'::jsonb),
			COALESCE(up.target_employment_types, '[]'::jsonb),
			COALESCE(up.excluded_keywords, '[]'::jsonb),
			COALESCE(up.excluded_companies, '[]'::jsonb),
			COALESCE(up.min_salary, 0),
			COALESCE(up.currency, 'USD'),
			COALESCE(up.preferred_salary_period, 'yearly'),
			COALESCE(up.use_feedback_calibration, true)
		FROM users u
		LEFT JOIN user_preferences up ON u.id = up.user_id
		WHERE u.id = $1;
	`
	row := databasePool.QueryRow(ctx, sqlQuery, targetUserID)
	profile, err := scanCandidateProfileRecord(row)
	if err != nil || profile == nil {
		return profile, err
	}
	fxService := NewCurrencyService(databasePool, "")
	calibService := NewMatchCalibrationService(databasePool)
	enrichCandidateMatchingContext(ctx, profile, fxService, calibService)
	return profile, nil
}

func enrichCandidateMatchingContext(ctx context.Context, profile *UserProfileData, fxService *CurrencyService, calibService *MatchCalibrationService) {
	if profile == nil {
		return
	}
	if fxService != nil {
		profile.FXPromptText = fxService.FormatFXSummaryForPrompt(ctx, profile.MinSalary, profile.Currency, profile.PreferredSalaryPeriod)
	}
	if profile.UseFeedbackCalibration && calibService != nil {
		profile.CalibrationPromptText = FormatCalibrationForPrompt(calibService.ComputeUserCalibrationSummary(ctx, profile.UserID))
	}
}

// IsScraperRunActive checks whether a scraper run is currently in progress within the last two hours.
func IsScraperRunActive(ctx context.Context, databasePool *pgxpool.Pool) bool {
	if databasePool == nil {
		return false
	}
	var isActive bool
	query := `SELECT EXISTS (SELECT 1 FROM scraper_runs WHERE status = 'running' AND started_at >= NOW() - INTERVAL '8 hours');`
	queryError := databasePool.QueryRow(ctx, query).Scan(&isActive)
	if queryError != nil {
		return false
	}
	return isActive
}

const recentUnevaluatedJobsSQL = `
		SELECT j.id, j.title, COALESCE(c.name, ''), COALESCE(j.location, ''), COALESCE(j.raw_desc, '')
		FROM jobs j
		LEFT JOIN companies c ON j.company_id = c.id
		WHERE j.ai_evaluated = false
		  AND j.scraped_at >= NOW() - INTERVAL '2 days'
		  AND (
			j.source != 'linkedin'
			OR LENGTH(COALESCE(j.raw_desc, '')) >= 80
		  )
		ORDER BY j.scraped_at DESC;
	`

const unmatchedJobsForSingleUserSQL = `
		SELECT j.id, j.title, COALESCE(c.name, ''), COALESCE(j.location, ''), COALESCE(j.raw_desc, '')
		FROM jobs j
		LEFT JOIN companies c ON j.company_id = c.id
		WHERE j.ai_evaluated = true
		  AND j.scraped_at >= NOW() - INTERVAL '2 days'
		  AND (
			j.source != 'linkedin'
			OR LENGTH(COALESCE(j.raw_desc, '')) >= 80
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM user_job_matches ujm
			WHERE ujm.job_id = j.id AND ujm.user_id = $1
		)
		ORDER BY j.scraped_at DESC;
	`

/*
RecentUnevaluatedJobsSQLForTest returns the SQL query enforcing the 2-day cap on batch unevaluated jobs.
*/
func RecentUnevaluatedJobsSQLForTest() string {
	return recentUnevaluatedJobsSQL
}

/*
UnmatchedJobsForSingleUserSQLForTest returns the SQL query enforcing the 2-day cap on per-user backlog matching.
*/
func UnmatchedJobsForSingleUserSQLForTest() string {
	return unmatchedJobsForSingleUserSQL
}

func fetchRecentUnevaluatedJobs(ctx context.Context, databasePool *pgxpool.Pool) ([]JobSnippetData, error) {
	if databasePool == nil {
		return nil, fmt.Errorf("database pool is not initialized")
	}
	rows, errQuery := databasePool.Query(ctx, recentUnevaluatedJobsSQL)
	if errQuery != nil {
		return nil, errQuery
	}
	defer rows.Close()

	var snippets []JobSnippetData
	for rows.Next() {
		var snippet JobSnippetData
		scanErr := rows.Scan(&snippet.JobID, &snippet.Title, &snippet.Company, &snippet.Location, &snippet.Description)
		if scanErr == nil {
			snippets = append(snippets, snippet)
		}
	}
	return snippets, nil
}

func fetchUnmatchedJobsForSingleUser(ctx context.Context, databasePool *pgxpool.Pool, targetUserID string) ([]JobSnippetData, error) {
	if databasePool == nil {
		return nil, fmt.Errorf("database pool is not initialized")
	}
	rows, errQuery := databasePool.Query(ctx, unmatchedJobsForSingleUserSQL, targetUserID)
	if errQuery != nil {
		return nil, errQuery
	}
	defer rows.Close()

	var snippets []JobSnippetData
	for rows.Next() {
		var snippet JobSnippetData
		scanErr := rows.Scan(&snippet.JobID, &snippet.Title, &snippet.Company, &snippet.Location, &snippet.Description)
		if scanErr == nil {
			snippets = append(snippets, snippet)
		}
	}
	return snippets, nil
}

func markJobsAsEvaluatedInDatabase(ctx context.Context, databasePool *pgxpool.Pool, jobIDsMap map[string]bool) error {
	if databasePool == nil || len(jobIDsMap) == 0 {
		return nil
	}

	keysList := make([]string, 0, len(jobIDsMap))
	for keyID := range jobIDsMap {
		keysList = append(keysList, keyID)
	}

	sqlQuery := `
		UPDATE jobs
		SET ai_evaluated = true
		WHERE id = ANY($1);
	`
	_, errExec := databasePool.Exec(ctx, sqlQuery, keysList)
	return errExec
}

func upsertUserJobMatchRecord(ctx context.Context, databasePool *pgxpool.Pool, userID, jobID string, score int, reasoning string, isMatch bool, modelName string, notificationCriteriaMet bool) error {
	if databasePool == nil {
		return nil
	}
	sqlQuery := `
		INSERT INTO user_job_matches (user_id, job_id, match_score, match_reasoning, is_ai_matched, ai_model, notification_criteria_met, evaluated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (user_id, job_id) DO UPDATE SET
			match_score = EXCLUDED.match_score,
			match_reasoning = EXCLUDED.match_reasoning,
			is_ai_matched = EXCLUDED.is_ai_matched,
			ai_model = EXCLUDED.ai_model,
			notification_criteria_met = EXCLUDED.notification_criteria_met,
			evaluated_at = NOW();
	`
	_, errExec := databasePool.Exec(ctx, sqlQuery, userID, jobID, score, reasoning, isMatch, modelName, notificationCriteriaMet)
	return errExec
}

func updateJobExtractedMetadataWithRates(
	ctx context.Context,
	databasePool *pgxpool.Pool,
	jobID string,
	standardizedLocation string,
	workModel string,
	salaryMin *float64,
	salaryMax *float64,
	salaryCurrency *string,
	salaryPeriod *string,
	employmentType *string,
	inferredRequiredYoE *int,
	fxRates map[string]float64,
) error {
	if databasePool == nil || jobID == "" {
		return nil
	}
	cleanLocation := strings.TrimSpace(standardizedLocation)
	cleanWorkModel := strings.TrimSpace(strings.ToLower(workModel))
	isRemote := strings.Contains(cleanWorkModel, "remote") || strings.Contains(strings.ToLower(cleanLocation), "remote")

	var cleanWorkModelPtr *string
	if cleanWorkModel != "" {
		cleanWorkModelPtr = &cleanWorkModel
	}

	var cleanCurrency *string
	effectiveCurrency := "USD"
	if salaryCurrency != nil && strings.TrimSpace(*salaryCurrency) != "" {
		trimmed := strings.ToUpper(strings.TrimSpace(*salaryCurrency))
		cleanCurrency = &trimmed
		effectiveCurrency = trimmed
	}

	var cleanPeriod *string
	effectivePeriod := "yearly"
	if salaryPeriod != nil && strings.TrimSpace(*salaryPeriod) != "" {
		trimmed := strings.ToLower(strings.TrimSpace(*salaryPeriod))
		cleanPeriod = &trimmed
		effectivePeriod = trimmed
	}

	var cleanEmploymentType *string
	if employmentType != nil && strings.TrimSpace(*employmentType) != "" {
		trimmed := strings.ToLower(strings.TrimSpace(*employmentType))
		cleanEmploymentType = &trimmed
	}

	var cleanMinSalary *float64
	var cleanMinUSD *int
	if salaryMin != nil && *salaryMin > 0 {
		cleanMinSalary = salaryMin
		usdVal := NormalizeAnnualSalaryFromFloatToUSD(*salaryMin, effectiveCurrency, effectivePeriod, fxRates)
		if usdVal > 0 {
			cleanMinUSD = &usdVal
		}
	}

	var cleanMaxSalary *float64
	var cleanMaxUSD *int
	if salaryMax != nil && *salaryMax > 0 {
		cleanMaxSalary = salaryMax
		usdVal := NormalizeAnnualSalaryFromFloatToUSD(*salaryMax, effectiveCurrency, effectivePeriod, fxRates)
		if usdVal > 0 {
			cleanMaxUSD = &usdVal
		}
	}

	sqlQuery := `
		UPDATE jobs
		SET location = CASE WHEN $1 <> '' THEN $1 ELSE location END,
		    is_remote = CASE WHEN $2 THEN true ELSE is_remote END,
		    salary_min = CASE WHEN $3::double precision IS NOT NULL THEN $3 ELSE salary_min END,
		    salary_max = CASE WHEN $4::double precision IS NOT NULL THEN $4 ELSE salary_max END,
		    currency = CASE WHEN $5::text IS NOT NULL THEN $5 ELSE currency END,
		    salary_period = CASE WHEN $6::text IS NOT NULL THEN $6 ELSE salary_period END,
		    employment_type = CASE WHEN $7::text IS NOT NULL THEN $7 ELSE employment_type END,
		    job_type = CASE WHEN $7::text IS NOT NULL THEN $7 ELSE job_type END,
		    work_model = CASE WHEN $8::text IS NOT NULL THEN $8 ELSE work_model END,
		    inferred_required_yoe = CASE WHEN $9::integer IS NOT NULL THEN $9 ELSE inferred_required_yoe END,
		    salary_min_usd = CASE WHEN $10::integer IS NOT NULL THEN $10 ELSE salary_min_usd END,
		    salary_max_usd = CASE WHEN $11::integer IS NOT NULL THEN $11 ELSE salary_max_usd END
		WHERE id = $12;
	`
	_, errExec := databasePool.Exec(
		ctx,
		sqlQuery,
		cleanLocation,
		isRemote,
		cleanMinSalary,
		cleanMaxSalary,
		cleanCurrency,
		cleanPeriod,
		cleanEmploymentType,
		cleanWorkModelPtr,
		inferredRequiredYoE,
		cleanMinUSD,
		cleanMaxUSD,
		jobID,
	)
	return errExec
}

func updateJobExtractedMetadata(
	ctx context.Context,
	databasePool *pgxpool.Pool,
	jobID string,
	standardizedLocation string,
	workModel string,
	salaryMin *float64,
	salaryMax *float64,
	salaryCurrency *string,
	salaryPeriod *string,
	employmentType *string,
) error {
	return updateJobExtractedMetadataWithRates(ctx, databasePool, jobID, standardizedLocation, workModel, salaryMin, salaryMax, salaryCurrency, salaryPeriod, employmentType, nil, defaultFallbackFXRates())
}

func updateJobStandardizedLocationAndWorkModel(ctx context.Context, databasePool *pgxpool.Pool, jobID string, standardizedLocation string, workModel string) error {
	return updateJobExtractedMetadata(ctx, databasePool, jobID, standardizedLocation, workModel, nil, nil, nil, nil, nil)
}

/*
EvaluateNotificationEligibility determines whether a candidate match is eligible for notification based on mode and criteria.
*/
func EvaluateNotificationEligibility(
	evaluationMode string,
	matchScore int,
	targetThreshold int,
	criteriaPrompt string,
	notificationCriteriaMet bool,
) bool {
	hasCriteriaPrompt := strings.TrimSpace(criteriaPrompt) != ""
	isScoreMet := matchScore >= targetThreshold
	isPromptMet := hasCriteriaPrompt && notificationCriteriaMet

	switch strings.ToLower(strings.TrimSpace(evaluationMode)) {
	case "score_only":
		return isScoreMet
	case "prompt_only":
		if !hasCriteriaPrompt {
			return false
		}
		return isPromptMet
	case "either":
		if !hasCriteriaPrompt {
			return isScoreMet
		}
		return isScoreMet || isPromptMet
	case "both":
		fallthrough
	default:
		if hasCriteriaPrompt {
			return isScoreMet && isPromptMet
		}
		return isScoreMet
	}
}

func notifyUserOnHighMatch(
	ctx context.Context,
	databasePool *pgxpool.Pool,
	fcmService *FCMService,
	profile *UserProfileData,
	jobID string,
	matchScore int,
	matchReasoning string,
	notificationCriteriaMet bool,
) {
	if databasePool == nil || profile == nil || !profile.MatchThresholdNotificationEnabled {
		return
	}
	targetThreshold := profile.MatchThresholdPercentage
	if targetThreshold <= 0 {
		targetThreshold = 80
	}
	if !EvaluateNotificationEligibility(profile.NotificationEvaluationMode, matchScore, targetThreshold, profile.NotificationPromptCriteria, notificationCriteriaMet) {
		return
	}

	var alreadyNotified bool
	checkQuery := `
		SELECT COALESCE(is_notified, false)
		FROM user_job_matches
		WHERE user_id = $1 AND job_id = $2;
	`
	_ = databasePool.QueryRow(ctx, checkQuery, profile.UserID, jobID).Scan(&alreadyNotified)
	if alreadyNotified {
		return
	}

	var (
		jobTitle       string
		companyName    string
		employmentType string
		salaryMin      float64
		salaryMax      float64
		salaryPeriod   string
		salaryCurrency string
		rawDescription string
	)
	jobQuery := `
		SELECT 
			COALESCE(j.title, ''), 
			COALESCE(c.name, 'Company'),
			COALESCE(j.employment_type, ''),
			COALESCE(j.salary_min, 0),
			COALESCE(j.salary_max, 0),
			COALESCE(j.salary_period, ''),
			COALESCE(j.currency, ''),
			COALESCE(j.raw_desc, '')
		FROM jobs j
		LEFT JOIN companies c ON j.company_id = c.id
		WHERE j.id = $1;
	`
	_ = databasePool.QueryRow(ctx, jobQuery, jobID).Scan(
		&jobTitle,
		&companyName,
		&employmentType,
		&salaryMin,
		&salaryMax,
		&salaryPeriod,
		&salaryCurrency,
		&rawDescription,
	)
	if jobTitle == "" {
		jobTitle = "New Job Match"
	}

	guardrailPassed := EvaluateNotificationCriteriaGuardrails(
		profile.NotificationPromptCriteria,
		jobTitle,
		employmentType,
		int(math.Round(salaryMin)),
		int(math.Round(salaryMax)),
		salaryPeriod,
		salaryCurrency,
		rawDescription,
	)
	if !guardrailPassed {
		return
	}

	notificationTitle := fmt.Sprintf("High Match Found (%d%%): %s", matchScore, jobTitle)
	notificationMessage := fmt.Sprintf("New high match (%d%%) for %s at %s based on your profile preferences.", matchScore, jobTitle, companyName)
	cleanReasoning := strings.TrimSpace(matchReasoning)
	if cleanReasoning != "" {
		notificationMessage = fmt.Sprintf("%s\n\nAI Reasoning:\n%s", notificationMessage, cleanReasoning)
	}

	insertNotificationQuery := `
		INSERT INTO notifications (user_id, job_id, title, message, reasoning, is_read)
		VALUES ($1, $2, $3, $4, $5, false)
		RETURNING id;
	`
	var notificationID string
	insertError := databasePool.QueryRow(ctx, insertNotificationQuery, profile.UserID, jobID, notificationTitle, notificationMessage, cleanReasoning).Scan(&notificationID)
	if insertError == nil {
		markNotifiedQuery := `
			UPDATE user_job_matches
			SET is_notified = true
			WHERE user_id = $1 AND job_id = $2;
		`
		_, _ = databasePool.Exec(ctx, markNotifiedQuery, profile.UserID, jobID)

		if fcmService != nil && profile.FCMToken != "" {
			fcmData := map[string]string{
				"job_id": jobID,
				"type":   "high_match",
			}
			if notificationID != "" {
				fcmData["notification_id"] = notificationID
			}
			go func(pushData map[string]string) {
				pushErr := fcmService.SendPushNotification(
					context.Background(),
					profile.FCMToken,
					notificationTitle,
					fmt.Sprintf("%d%% match for %s at %s", matchScore, jobTitle, companyName),
					pushData,
				)
				if pushErr != nil {
					log.Printf("[FCM] push delivery failed for user %s: %v", profile.UserID, pushErr)
				}
			}(fcmData)
		}
	}
}


func sanitizeJSONResponse(textContent string) string {
	clean := strings.TrimSpace(textContent)
	if strings.HasPrefix(clean, "```json") {
		clean = strings.TrimPrefix(clean, "```json")
		clean = strings.TrimSuffix(clean, "```")
		clean = strings.TrimSpace(clean)
	} else if strings.HasPrefix(clean, "```") {
		clean = strings.TrimPrefix(clean, "```")
		clean = strings.TrimSuffix(clean, "```")
		clean = strings.TrimSpace(clean)
	}

	firstBrace := strings.Index(clean, "{")
	lastBrace := strings.LastIndex(clean, "}")
	if firstBrace != -1 && lastBrace != -1 && lastBrace > firstBrace {
		return clean[firstBrace : lastBrace+1]
	}

	firstBracket := strings.Index(clean, "[")
	lastBracket := strings.LastIndex(clean, "]")
	if firstBracket != -1 && lastBracket != -1 && lastBracket > firstBracket {
		return clean[firstBracket : lastBracket+1]
	}

	return clean
}

func truncateTextString(sourceText string, maxLength int) string {
	if len(sourceText) <= maxLength {
		return sourceText
	}
	return sourceText[:maxLength]
}

func isValidUUIDString(u string) bool {
	if len(u) != 36 {
		return false
	}
	for index, char := range u {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
		} else {
			if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
				return false
			}
		}
	}
	return true
}

func IsValidUUIDStringForTest(u string) bool {
	return isValidUUIDString(u)
}

func SanitizeJSONResponseForTest(s string) string {
	return sanitizeJSONResponse(s)
}

type candidateProjectItem struct {
	Title         string   `json:"title"`
	TechStack     []string `json:"tech_stack"`
	Description   string   `json:"description"`
	Duration      string   `json:"duration"`
	Link          string   `json:"link"`
	GithubURL     string   `json:"github_url"`
	DeploymentURL string   `json:"deployment_url"`
}

type candidateAchievementItem struct {
	Title   string `json:"title"`
	Details string `json:"details"`
	Date    string `json:"date"`
	Link    string `json:"link"`
}

type candidateCertificationItem struct {
	Name   string `json:"name"`
	Issuer string `json:"issuer"`
	Date   string `json:"date"`
	Link   string `json:"link"`
}

type candidateResearchPatentItem struct {
	Title                     string `json:"title"`
	Authors                   string `json:"authors"`
	PublicationOrPatentNumber string `json:"publication_or_patent_number"`
	Date                      string `json:"date"`
	Link                      string `json:"link"`
	Description               string `json:"description"`
}

type candidateOpenSourceItem struct {
	ProjectName      string   `json:"project_name"`
	ContributionRole string   `json:"contribution_role"`
	TechStack        []string `json:"tech_stack"`
	Link             string   `json:"link"`
	Duration         string   `json:"duration"`
	Description      string   `json:"description"`
}

type candidateExperienceItem struct {
	Role       string `json:"role"`
	Company    string `json:"company"`
	Duration   string `json:"duration"`
	Highlights string `json:"highlights"`
}

type candidateEducationItem struct {
	Institution string `json:"institution"`
	Degree      string `json:"degree"`
	Year        string `json:"year"`
	Grade       string `json:"grade"`
}

func calculateTotalExperienceYearsFromItems(experiencesList []candidateExperienceItem) int {
	if len(experiencesList) == 0 {
		return 0
	}
	var earliestStart time.Time
	var latestEnd time.Time
	hasExperience := false

	for _, exp := range experiencesList {
		start, end, parsed := parseDurationSpan(exp.Duration)
		if !parsed {
			continue
		}
		if !hasExperience {
			earliestStart = start
			latestEnd = end
			hasExperience = true
			continue
		}
		if start.Before(earliestStart) {
			earliestStart = start
		}
		if end.After(latestEnd) {
			latestEnd = end
		}
	}
	if !hasExperience {
		return 0
	}
	durationSpan := latestEnd.Sub(earliestStart)
	years := int(durationSpan.Hours() / 24 / 365)
	if years < 0 {
		return 0
	}
	return years
}

type cvExperience struct {
	Duration string `json:"duration"`
}

type cvSchema struct {
	Experiences []cvExperience `json:"experiences"`
	Experience  []cvExperience `json:"experience"`
}

func calculateTotalExperienceYears(cvText string) int {
	if cvText == "" {
		return 0
	}
	var schema cvSchema
	if err := json.Unmarshal([]byte(cvText), &schema); err != nil {
		return 0
	}
	var earliestStart time.Time
	var latestEnd time.Time
	hasExperience := false

	experiencesList := schema.Experiences
	if len(experiencesList) == 0 {
		experiencesList = schema.Experience
	}

	for _, exp := range experiencesList {
		start, end, parsed := parseDurationSpan(exp.Duration)
		if !parsed {
			continue
		}
		if !hasExperience {
			earliestStart = start
			latestEnd = end
			hasExperience = true
			continue
		}
		if start.Before(earliestStart) {
			earliestStart = start
		}
		if end.After(latestEnd) {
			latestEnd = end
		}
	}
	if !hasExperience {
		return 0
	}
	durationSpan := latestEnd.Sub(earliestStart)
	years := int(durationSpan.Hours() / 24 / 365)
	if years < 0 {
		return 0
	}
	return years
}

func parseDurationSpan(duration string) (time.Time, time.Time, bool) {
	duration = strings.ReplaceAll(duration, "–", "-")
	duration = strings.ReplaceAll(duration, "to", "-")
	parts := strings.Split(duration, "-")
	if len(parts) != 2 {
		return time.Time{}, time.Time{}, false
	}
	start := parseDateString(parts[0])
	end := parseDateString(parts[1])
	if start.IsZero() || end.IsZero() {
		return time.Time{}, time.Time{}, false
	}
	return start, end, true
}

func parseDateString(dateStr string) time.Time {
	dateStr = strings.TrimSpace(strings.ToLower(dateStr))
	if dateStr == "present" || dateStr == "current" || dateStr == "" {
		return time.Now()
	}
	months := map[string]int{
		"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
		"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
		"january": 1, "february": 2, "march": 3, "april": 4, "june": 6,
		"july": 7, "august": 8, "september": 9, "october": 10, "november": 11, "december": 12,
	}
	fields := strings.Fields(dateStr)
	var monthVal int = 1
	var yearVal int = 0
	for _, field := range fields {
		if val, exists := months[field]; exists {
			monthVal = val
			continue
		}
		var parsedYear int
		if _, err := fmt.Sscanf(field, "%d", &parsedYear); err == nil {
			if parsedYear < 100 {
				if parsedYear > 50 {
					yearVal = 1900 + parsedYear
				} else {
					yearVal = 2000 + parsedYear
				}
			} else {
				yearVal = parsedYear
			}
		}
	}
	if yearVal == 0 {
		return time.Time{}
	}
	return time.Date(yearVal, time.Month(monthVal), 1, 0, 0, 0, 0, time.UTC)
}

func applyExperienceAndLocationCaps(result *BatchMatchResultItem, profile *UserProfileData) {
	if profile == nil {
		return
	}
	candidateYears := profile.ExperienceYears
	jobMinimumYears := result.InferredRequiredYoE
	maxDeficitAllowed := parseEnvNonNegativeInt("AI_MAX_YOE_DEFICIT_ALLOWED", defaultMaxYoEDeficitAllowed)
	gapCap := parseEnvPositiveInt("AI_EXPERIENCE_GAP_SCORE_CAP", defaultExperienceGapScoreCap)
	stretchCap := parseEnvPositiveInt("AI_STRETCH_ROLE_SCORE_CAP", defaultStretchRoleScoreCap)

	if jobMinimumYears > 0 {
		if jobMinimumYears > (candidateYears + maxDeficitAllowed) {
			if result.MatchScore > gapCap {
				result.MatchScore = gapCap
				result.MatchReasoning = fmt.Sprintf("[Experience Gap Cap] Job requires %d+ YoE, candidate has %d YoE. Tech fit scored %d%%. %s",
					jobMinimumYears, candidateYears, result.MatchScore, result.MatchReasoning)
			}
		} else if jobMinimumYears > candidateYears {
			if result.MatchScore > stretchCap {
				result.MatchScore = stretchCap
				result.MatchReasoning = fmt.Sprintf("[Stretch Role Cap] Job requires %d+ YoE, candidate has %d YoE. Tech fit scored %d%%. %s",
					jobMinimumYears, candidateYears, result.MatchScore, result.MatchReasoning)
			}
		}
	}
}

/*
ResolveEffectiveMatchCutoff computes the effective minimum match score threshold from strictness preset, explicit cutoff, and fallback threshold.
*/
func ResolveEffectiveMatchCutoff(strictness string, configuredCutoff int, fallbackThreshold int) int {
	if configuredCutoff > 0 && configuredCutoff <= 100 {
		return configuredCutoff
	}
	switch strings.ToLower(strings.TrimSpace(strictness)) {
	case "broad":
		return 25
	case "strict":
		return 50
	case "balanced":
		return 35
	}
	if fallbackThreshold > 0 {
		return fallbackThreshold
	}
	return 35
}

/*
ApplyDealbreakerRules deterministically caps score and disables match status when excluded companies or keywords match a job listing.
*/
func ApplyDealbreakerRules(result *BatchMatchResultItem, profile *UserProfileData, job *JobSnippetData) {
	if result == nil || profile == nil || job == nil {
		return
	}
	companyLower := strings.ToLower(strings.TrimSpace(job.Company))
	for _, excludedCompany := range profile.ExcludedCompanies {
		needle := strings.ToLower(strings.TrimSpace(excludedCompany))
		if needle != "" && strings.Contains(companyLower, needle) {
			if result.MatchScore > 10 {
				result.MatchScore = 10
			}
			result.IsMatched = false
			result.MatchReasoning = fmt.Sprintf("[Dealbreaker Excluded Company: %s] %s", excludedCompany, result.MatchReasoning)
			return
		}
	}

	haystackLower := strings.ToLower(job.Title + " " + job.Description)
	for _, excludedKeyword := range profile.ExcludedKeywords {
		needle := strings.ToLower(strings.TrimSpace(excludedKeyword))
		if needle != "" && strings.Contains(haystackLower, needle) {
			if result.MatchScore > 10 {
				result.MatchScore = 10
			}
			result.IsMatched = false
			result.MatchReasoning = fmt.Sprintf("[Dealbreaker Excluded Keyword: %s] %s", excludedKeyword, result.MatchReasoning)
			return
		}
	}
}

func CalculateTotalExperienceYearsForTest(cvText string) int {
	return calculateTotalExperienceYears(cvText)
}
