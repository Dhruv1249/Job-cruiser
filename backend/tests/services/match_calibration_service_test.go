package services_test

import (
	"strings"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
)

/*
TestFormatCalibrationForPrompt verifies behavioral match calibration formatting with positive and negative signals.
*/
func TestFormatCalibrationForPrompt(t *testing.T) {
	summary := services.UserMatchCalibrationSummary{
		EvaluatedCount:   120,
		AppliedCount:     12,
		TailoredCount:    8,
		DismissedCount:   25,
		AvgAppliedScore:  84.5,
		AvgDismissedScore: 71.2,
		PositiveRoles:    []string{"Backend Engineer", "Distributed Systems"},
		PositiveSkills:   []string{"Go", "PostgreSQL", "Kafka"},
		PreferredModels:  []string{"remote", "hybrid"},
		DismissedPatterns: []string{"WordPress / PHP", "Sales Engineer"},
		DismissedSources:  []string{"indeed"},
		GoodFeedbackCount: 4,
		BadFeedbackCount:  3,
		GoodFeedbackRoles: []string{"Go Systems Engineer", "Platform Engineer"},
		BadFeedbackPatterns: []string{"Junior Meta Ads Specialist", "Performance Marketing Specialist"},
	}

	rendered := services.FormatCalibrationForPrompt(summary)
	if !strings.Contains(rendered, "Backend Engineer") || !strings.Contains(rendered, "Go, PostgreSQL, Kafka") {
		t.Fatalf("expected positive signals in calibration prompt, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "WordPress / PHP") || !strings.Contains(rendered, "84.5%") {
		t.Fatalf("expected dismissed patterns and avg score in calibration prompt, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Go Systems Engineer") || !strings.Contains(rendered, "Junior Meta Ads Specialist") {
		t.Fatalf("expected explicit Good/Bad feedback roles in calibration prompt, got:\n%s", rendered)
	}

	emptySummary := services.UserMatchCalibrationSummary{}
	if emptyRendered := services.FormatCalibrationForPrompt(emptySummary); emptyRendered != "" {
		t.Fatalf("expected empty prompt when user has zero actions, got %q", emptyRendered)
	}
}
