// Package services provides orchestration for AI batch matchers.
package services

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultHybridMatcherTickerSeconds = 600

/*
ResolveHybridTickerDuration resolves the hybrid matcher polling interval from HYBRID_MATCHER_TICKER_SECONDS with a 10-minute default.
*/
func ResolveHybridTickerDuration() time.Duration {
	rawSeconds := strings.TrimSpace(os.Getenv("HYBRID_MATCHER_TICKER_SECONDS"))
	if rawSeconds != "" {
		if parsed, err := strconv.Atoi(rawSeconds); err == nil && parsed > 0 {
			return time.Duration(parsed) * time.Second
		}
	}
	return time.Duration(defaultHybridMatcherTickerSeconds) * time.Second
}

// BatchMatchEvaluator defines the common contract for AI job matching engines.
type BatchMatchEvaluator interface {
	EvaluatePendingForAllUsers(ctx context.Context)
	EvaluateForSingleUser(ctx context.Context, userID string)
	StartBackgroundScheduler(ctx context.Context)
	IsPipelinePermanentlyStopped() bool
	ResetPipeline()
}

// NvidiaMatchEngine defines the contract required from the NVIDIA NIM matching engine.
type NvidiaMatchEngine interface {
	HasAPIKey() bool
	IsPipelinePermanentlyStopped() bool
	SetPipelinePermanentlyStopped(stopped bool)
	ResetPipeline()
	EvaluatePendingForAllUsersWithResult(ctx context.Context) bool
	EvaluateForSingleUserWithResult(ctx context.Context, targetUserID string) bool
}

// GeminiMatchEngine defines the contract required from the Gemini batch matching engine.
type GeminiMatchEngine interface {
	HasAPIKey() bool
	IsPipelinePermanentlyStopped() bool
	ResetPipeline()
	EvaluatePendingForAllUsers(ctx context.Context)
	EvaluateForSingleUser(ctx context.Context, targetUserID string)
}

// HybridBatchMatchService delegates matching requests to NVIDIA NIM or Gemini batch services.
type HybridBatchMatchService struct {
	NvidiaNimService   *NvidiaNimService
	GeminiBatchService *GeminiBatchMatchService
	nimEngine          NvidiaMatchEngine
	geminiEngine       GeminiMatchEngine
}

// NewHybridBatchMatchService initializes a hybrid batch matcher service with NVIDIA NIM and Gemini fallback engines.
func NewHybridBatchMatchService(nvidiaNim *NvidiaNimService, geminiBatch *GeminiBatchMatchService) *HybridBatchMatchService {
	var nimEngine NvidiaMatchEngine
	if nvidiaNim != nil {
		nimEngine = nvidiaNim
	}
	var geminiEngine GeminiMatchEngine
	if geminiBatch != nil {
		geminiEngine = geminiBatch
	}

	service := &HybridBatchMatchService{
		NvidiaNimService:   nvidiaNim,
		GeminiBatchService: geminiBatch,
		nimEngine:          nimEngine,
		geminiEngine:       geminiEngine,
	}

	if geminiBatch != nil && nvidiaNim != nil {
		geminiBatch.OnPipelineShutdown = func() {
			nvidiaNim.SetPipelinePermanentlyStopped(true)
		}
	}

	return service
}

// NewHybridBatchMatchServiceWithEngines initializes a hybrid matcher with injected provider engines for deterministic testing.
func NewHybridBatchMatchServiceWithEngines(nimEngine NvidiaMatchEngine, geminiEngine GeminiMatchEngine) *HybridBatchMatchService {
	return &HybridBatchMatchService{
		nimEngine:    nimEngine,
		geminiEngine: geminiEngine,
	}
}

func (s *HybridBatchMatchService) providerAvailability() (bool, bool) {
	nimActive := s.nimEngine != nil && s.nimEngine.HasAPIKey() && !s.nimEngine.IsPipelinePermanentlyStopped()
	geminiActive := s.geminiEngine != nil && s.geminiEngine.HasAPIKey() && !s.geminiEngine.IsPipelinePermanentlyStopped()
	return nimActive, geminiActive
}

// EvaluatePendingForAllUsers delegates evaluation to the configured primary AI provider with automatic fallback.
func (s *HybridBatchMatchService) EvaluatePendingForAllUsers(ctx context.Context) {
	if s.geminiEngine != nil && s.geminiEngine.IsPipelinePermanentlyStopped() {
		log.Println("[HybridMatcher] AI evaluation pipeline is permanently shut down. Skipping evaluation pass.")
		return
	}

	nimActive, geminiActive := s.providerAvailability()
	configuredProvider := strings.ToLower(strings.TrimSpace(os.Getenv("PRIMARY_AI_PROVIDER")))

	if configuredProvider == "gemini" {
		if geminiActive {
			log.Println("[HybridMatcher] Dispatching evaluation pass with primary provider Gemini Batch Service...")
			s.geminiEngine.EvaluatePendingForAllUsers(ctx)
			return
		}
		if nimActive {
			log.Println("[HybridMatcher] Primary provider Gemini unavailable; falling back to NVIDIA NIM...")
			s.nimEngine.EvaluatePendingForAllUsersWithResult(ctx)
		}
		return
	}

	if nimActive {
		log.Println("[HybridMatcher] Dispatching evaluation pass with primary provider NVIDIA NIM...")
		if s.nimEngine.EvaluatePendingForAllUsersWithResult(ctx) {
			return
		}
		if geminiActive {
			log.Println("[HybridMatcher] NVIDIA NIM pass failed or aborted; automatically falling back to Gemini Batch Service...")
			s.geminiEngine.EvaluatePendingForAllUsers(ctx)
		}
		return
	}

	if geminiActive {
		log.Println("[HybridMatcher] Primary provider NVIDIA NIM unavailable; falling back to Gemini Batch Service...")
		s.geminiEngine.EvaluatePendingForAllUsers(ctx)
	}
}

// EvaluateForSingleUser delegates single-user evaluation to the configured primary AI provider with automatic fallback.
func (s *HybridBatchMatchService) EvaluateForSingleUser(ctx context.Context, targetUserID string) {
	if s.geminiEngine != nil && s.geminiEngine.IsPipelinePermanentlyStopped() {
		log.Printf("[HybridMatcher] AI evaluation pipeline is permanently shut down. Skipping evaluation for user %s.", targetUserID)
		return
	}

	nimActive, geminiActive := s.providerAvailability()
	configuredProvider := strings.ToLower(strings.TrimSpace(os.Getenv("PRIMARY_AI_PROVIDER")))

	if configuredProvider == "gemini" {
		if geminiActive {
			log.Printf("[HybridMatcher] Evaluating single user %s with primary provider Gemini Batch Service...", targetUserID)
			s.geminiEngine.EvaluateForSingleUser(ctx, targetUserID)
			return
		}
		if nimActive {
			log.Printf("[HybridMatcher] Primary provider Gemini unavailable; falling back to NVIDIA NIM for user %s...", targetUserID)
			s.nimEngine.EvaluateForSingleUserWithResult(ctx, targetUserID)
		}
		return
	}

	if nimActive {
		log.Printf("[HybridMatcher] Evaluating single user %s with primary provider NVIDIA NIM...", targetUserID)
		if s.nimEngine.EvaluateForSingleUserWithResult(ctx, targetUserID) {
			return
		}
		if geminiActive {
			log.Printf("[HybridMatcher] NVIDIA NIM evaluation failed for user %s; automatically falling back to Gemini Batch Service...", targetUserID)
			s.geminiEngine.EvaluateForSingleUser(ctx, targetUserID)
		}
		return
	}

	if geminiActive {
		log.Printf("[HybridMatcher] Primary provider NVIDIA NIM unavailable; falling back to Gemini for user %s...", targetUserID)
		s.geminiEngine.EvaluateForSingleUser(ctx, targetUserID)
	}
}

// StartBackgroundScheduler starts a periodic background scheduler evaluating pending matches through the hybrid pipeline.
func (s *HybridBatchMatchService) StartBackgroundScheduler(ctx context.Context) {
	tickerDuration := ResolveHybridTickerDuration()
	ticker := time.NewTicker(tickerDuration)
	log.Printf("[HybridMatcher] Started %v background ticker scheduler.", tickerDuration)

	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
				s.EvaluatePendingForAllUsers(ctx)
			}
		}
	}()
}

/*
IsPipelinePermanentlyStopped returns true if the Gemini matching pipeline has been permanently shut down.
*/
func (s *HybridBatchMatchService) IsPipelinePermanentlyStopped() bool {
	if s.geminiEngine != nil && s.geminiEngine.IsPipelinePermanentlyStopped() {
		return true
	}
	return false
}

/*
ResetPipeline resets circuit breaker counters and re-enables all matching engines across the hybrid pipeline.
*/
func (s *HybridBatchMatchService) ResetPipeline() {
	if s.geminiEngine != nil {
		s.geminiEngine.ResetPipeline()
	}
	if s.nimEngine != nil {
		s.nimEngine.ResetPipeline()
	}
	log.Println("[HybridMatcher] AI evaluation pipeline has been fully reset and resumed.")
}
