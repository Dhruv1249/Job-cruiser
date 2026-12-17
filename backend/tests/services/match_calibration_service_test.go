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

/*
TestClassifyNegativeJobFeedbackAndPromptSplit ensures constraint rejections never poison role titles or tech stack preferences.
*/
func TestClassifyNegativeJobFeedbackAndPromptSplit(t *testing.T) {
	reqYoE8 := 8
	lowSal := 18000
	goodSal := 90000

	texasGoJob := services.NegativeFeedbackCandidate{
		Title:              "Senior Go Backend Engineer",
		Location:           "Austin, TX, USA",
		IsRemote:           false,
		EmploymentType:     "full_time",
		RequiredYoE:        nil,
		SalaryMaxUSD:       &goodSal,
		CandidateCountry:   "India",
		PreferredLocations: []string{"Bengaluru, India", "Remote"},
		CandidateYoE:       2,
		MinSalaryUSD:       40000,
		TargetEmpTypes:     []string{"full_time"},
	}
	buckets := services.ClassifyNegativeJobFeedback(texasGoJob)
	if len(buckets.Location) != 1 || len(buckets.RoleDomain) != 0 {
		t.Fatalf("expected Texas Go role to classify strictly as location rejection, got: %+v", buckets)
	}

	highYoEJob := services.NegativeFeedbackCandidate{
		Title:            "Distributed Systems Engineer",
		Location:         "Bengaluru, India",
		EmploymentType:   "full_time",
		RequiredYoE:      &reqYoE8,
		CandidateCountry: "India",
		CandidateYoE:     2,
		TargetEmpTypes:   []string{"full_time"},
	}
	yoeBuckets := services.ClassifyNegativeJobFeedback(highYoEJob)
	if len(yoeBuckets.YoE) != 1 || len(yoeBuckets.RoleDomain) != 0 {
		t.Fatalf("expected 8 YoE role for 2 YoE candidate to classify strictly as YoE rejection, got: %+v", yoeBuckets)
	}

	lowPayJob := services.NegativeFeedbackCandidate{
		Title:            "Backend Go Engineer",
		Location:         "Bengaluru, India",
		EmploymentType:   "full_time",
		SalaryMaxUSD:     &lowSal,
		CandidateCountry: "India",
		CandidateYoE:     2,
		MinSalaryUSD:     50000,
		TargetEmpTypes:   []string{"full_time"},
	}
	salBuckets := services.ClassifyNegativeJobFeedback(lowPayJob)
	if len(salBuckets.Salary) != 1 || len(salBuckets.RoleDomain) != 0 {
		t.Fatalf("expected low pay role to classify strictly as salary rejection, got: %+v", salBuckets)
	}

	freelanceJob := services.NegativeFeedbackCandidate{
		Title:            "Go Backend Developer",
		Location:         "Remote",
		IsRemote:         true,
		EmploymentType:   "freelance",
		CandidateCountry: "India",
		CandidateYoE:     2,
		TargetEmpTypes:   []string{"full_time"},
	}
	empBuckets := services.ClassifyNegativeJobFeedback(freelanceJob)
	if len(empBuckets.EmploymentType) != 1 || len(empBuckets.RoleDomain) != 0 {
		t.Fatalf("expected freelance role when targeting full_time to classify strictly as employment_type rejection, got: %+v", empBuckets)
	}

	adsJob := services.NegativeFeedbackCandidate{
		Title:            "Junior Meta Ads Specialist",
		Location:         "Remote (India)",
		IsRemote:         true,
		EmploymentType:   "full_time",
		CandidateCountry: "India",
		CandidateYoE:     1,
		TargetEmpTypes:   []string{"full_time"},
	}
	adsBuckets := services.ClassifyNegativeJobFeedback(adsJob)
	if len(adsBuckets.RoleDomain) != 1 {
		t.Fatalf("expected Meta Ads role to classify as role_domain rejection, got: %+v", adsBuckets)
	}

	multiExplicit := services.ClassifyNegativeJobFeedback(services.NegativeFeedbackCandidate{
		Title:        "Staff Rust Engineer",
		Location:     "San Francisco, CA",
		ExplicitTags: []string{"location", "yoe"},
	})
	if len(multiExplicit.Location) != 1 || len(multiExplicit.YoE) != 1 || len(multiExplicit.RoleDomain) != 0 {
		t.Fatalf("expected explicit location+yoe tags to populate both constraint buckets only, got: %+v", multiExplicit)
	}

	otherExplicit := services.ClassifyNegativeJobFeedback(services.NegativeFeedbackCandidate{
		Title:             "Senior Platform Engineer",
		ExplicitTags:      []string{"other"},
		ExplicitReason:    "Requires active US security clearance",
		JobSummarySnippet: "Build Kubernetes clusters for defense workloads requiring TS/SCI clearance.",
	})
	if len(otherExplicit.Other) != 1 || len(otherExplicit.RoleDomain) != 0 {
		t.Fatalf("expected explicit other tag to populate Other bucket with reason & JD context, got: %+v", otherExplicit)
	}
	if !strings.Contains(otherExplicit.Other[0], "Requires active US security clearance") ||
		!strings.Contains(otherExplicit.Other[0], "[JD: Build Kubernetes clusters") {
		t.Fatalf("expected custom reason and JD snippet in Other bucket, got: %s", otherExplicit.Other[0])
	}

	splitSummary := services.UserMatchCalibrationSummary{
		DismissedCount:           4,
		BadFeedbackCount:         3,
		LocationRejections:       []string{"Senior Go Backend Engineer [Austin, TX, USA]"},
		YoERejections:            []string{"Distributed Systems Engineer [Requires 8 YoE]"},
		SalaryRejections:         []string{"Backend Go Engineer [$18k USD/yr]"},
		EmploymentTypeRejections: []string{"Go Backend Developer [freelance]"},
		RoleDomainRejections:     []string{"Junior Meta Ads Specialist"},
		OtherRejections:          []string{"Senior Platform Engineer — Requires active US security clearance [JD: Build Kubernetes clusters...]"},
	}
	rendered := services.FormatCalibrationForPrompt(splitSummary)
	if !strings.Contains(rendered, "DO NOT penalize the role title or tech stack") {
		t.Fatalf("expected explicit non-stack-penalization guardrail in calibration prompt, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Junior Meta Ads Specialist") || !strings.Contains(rendered, "Austin, TX, USA") {
		t.Fatalf("expected split constraint and role rejection details in calibration prompt, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Custom Bad-Match Reasons") || !strings.Contains(rendered, "Requires active US security clearance") {
		t.Fatalf("expected custom Other reason and JD context in calibration prompt, got:\n%s", rendered)
	}
}
