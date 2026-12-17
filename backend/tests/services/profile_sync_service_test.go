package services_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
)

func TestFormatProfileJSONGeneratesValidPayload(testingContext *testing.T) {
	candidateProfile := services.CandidateProfileSyncPayload{
		FullName:             "Dhruv Test",
		ProfessionalHeadline: "Systems Engineer & Full-Stack Architect",
		Email:                "dhruv@example.com",
		Phone:                "+1234567890",
		Location:             "Bengaluru, India",
		Country:              "India",
		LinkedInURL:          "https://linkedin.com/in/dhruv",
		GithubURL:            "https://github.com/dhruv",
		PortfolioURL:         "https://dhruv.dev",
		BioSummary:           "Passionate systems engineer.",
		Skills:               []string{"Rust", "Go", "PostgreSQL"},
		Experiences: []services.ProfileExperienceItem{
			{
				Company:    "TechCorp",
				Role:       "Senior Engineer",
				Duration:   "2023 - Present",
				Highlights: "Built microservices; Optimized SQL queries.",
				TechStack:  []string{"Go", "PostgreSQL"},
			},
		},
		Projects: []services.ProfileProjectItem{
			{
				Title:       "KernelOS",
				TechStack:   []string{"Rust", "x86_64"},
				Description: "Lightweight operating system kernel.",
				GithubURL:   "https://github.com/dhruv/kernelos",
			},
		},
		Education: []services.ProfileEducationItem{
			{
				Institution: "State University",
				Degree:      "Bachelor of Technology in Computer Science",
				Year:        "2024",
				Grade:       "8.8 CGPA",
			},
		},
	}

	formattedJSONBytes, formattingError := services.FormatProfileJSON(candidateProfile)
	if formattingError != nil {
		testingContext.Fatalf("FormatProfileJSON returned unexpected error: %v", formattingError)
	}

	var parsedOutput map[string]interface{}
	if unmarshalError := json.Unmarshal(formattedJSONBytes, &parsedOutput); unmarshalError != nil {
		testingContext.Fatalf("formatted JSON failed to parse: %v", unmarshalError)
	}

	if parsedOutput["name"] != "Dhruv Test" {
		testingContext.Fatalf("expected name 'Dhruv Test', got %v", parsedOutput["name"])
	}
	if parsedOutput["professional_headline"] != "Systems Engineer & Full-Stack Architect" {
		testingContext.Fatalf("expected headline 'Systems Engineer & Full-Stack Architect', got %v", parsedOutput["professional_headline"])
	}
	if parsedOutput["synced_by"] != "Job-cruiser" {
		testingContext.Fatalf("expected synced_by 'Job-cruiser', got %v", parsedOutput["synced_by"])
	}
	if parsedOutput["last_synced_at"] == nil || parsedOutput["last_synced_at"] == "" {
		testingContext.Fatalf("expected valid last_synced_at timestamp, got %v", parsedOutput["last_synced_at"])
	}
}

func TestFormatProfileMarkdownGeneratesReadableDocument(testingContext *testing.T) {
	candidateProfile := services.CandidateProfileSyncPayload{
		FullName:             "Dhruv Test",
		ProfessionalHeadline: "Distributed Systems Architect",
		Email:                "dhruv@example.com",
		Skills:               []string{"Go", "Rust", "Postgres"},
		Experiences: []services.ProfileExperienceItem{
			{
				Company:    "CloudCorp",
				Role:       "Lead Backend Engineer",
				Duration:   "2022 - 2024",
				Highlights: "Architected distributed queue.",
				TechStack:  []string{"Go", "Kafka"},
			},
		},
		Projects: []services.ProfileProjectItem{
			{
				Title:       "Overleaf Sync",
				TechStack:   []string{"Go", "Next.js"},
				Description: "Syncs profiles seamlessly.",
			},
		},
	}

	markdownDocument := services.FormatProfileMarkdown(candidateProfile)

	if !strings.Contains(markdownDocument, "# Candidate Profile & Experience Bank") {
		testingContext.Fatalf("markdown missing primary header")
	}
	if !strings.Contains(markdownDocument, "Last Synced") {
		testingContext.Fatalf("markdown missing Last Synced metadata banner")
	}
	if !strings.Contains(markdownDocument, "Dhruv Test") {
		testingContext.Fatalf("markdown missing candidate name")
	}
	if !strings.Contains(markdownDocument, "Distributed Systems Architect") {
		testingContext.Fatalf("markdown missing headline")
	}
	if !strings.Contains(markdownDocument, "CloudCorp") {
		testingContext.Fatalf("markdown missing experience company")
	}
	if !strings.Contains(markdownDocument, "Overleaf Sync") {
		testingContext.Fatalf("markdown missing project title")
	}
}

func TestFormatProfileLaTeXVariablesEscapesSpecialCharacters(testingContext *testing.T) {
	candidateProfile := services.CandidateProfileSyncPayload{
		FullName:             "Dhruv & Co_Special%Name#1",
		ProfessionalHeadline: "R&D Engineer $100k",
		Email:                "dhruv_test%user@example.com",
		Phone:                "+123456",
		Location:             "New York & San Francisco",
		LinkedInURL:          "https://linkedin.com/in/dhruv_profile",
		GithubURL:            "https://github.com/dhruv_user",
		PortfolioURL:         "https://dhruv.dev?ref=portfolio&user=1",
	}

	latexVariablesOutput := services.FormatProfileLaTeXVariables(candidateProfile)

	if !strings.Contains(latexVariablesOutput, `\newcommand{\candidateLastSyncedAt}`) {
		testingContext.Fatalf("LaTeX missing candidateLastSyncedAt macro: %s", latexVariablesOutput)
	}
	if !strings.Contains(latexVariablesOutput, `\newcommand{\candidateName}{Dhruv \& Co\_Special\%Name\#1}`) {
		testingContext.Fatalf("LaTeX variable candidateName not properly escaped: %s", latexVariablesOutput)
	}
	if !strings.Contains(latexVariablesOutput, `\newcommand{\candidateHeadline}{R\&D Engineer \$100k}`) {
		testingContext.Fatalf("LaTeX variable candidateHeadline not properly escaped: %s", latexVariablesOutput)
	}
	if !strings.Contains(latexVariablesOutput, `\newcommand{\candidateEmail}{dhruv\_test\%user@example.com}`) {
		testingContext.Fatalf("LaTeX variable candidateEmail not properly escaped: %s", latexVariablesOutput)
	}
}

func TestMergeProjectTechIntoSkillsDeduplication(testingContext *testing.T) {
	existingSkills := []string{"Go", "Docker"}
	projects := []services.ProfileProjectItem{
		{
			Title:     "P1",
			TechStack: []string{"go", "Rust", "PostgreSQL"},
		},
		{
			Title:     "P2",
			TechStack: []string{"docker", "K8s", "rust"},
		},
	}

	mergedSkills := services.MergeProjectTechIntoSkills(existingSkills, projects)
	if len(mergedSkills) != 5 {
		testingContext.Fatalf("expected 5 unique skills, got %d: %v", len(mergedSkills), mergedSkills)
	}
}

/*
TestQuickFillSyncFormattingAndHashing verifies that custom_form_answers are formatted into quick_fill.json,
rendered into PROFILE.md, and hashed deterministically regardless of volatile timestamps.
*/
func TestQuickFillSyncFormattingAndHashing(testingContext *testing.T) {
	quickFill := map[string]any{
		"work_authorization": "Authorized",
		"notice_period":      "Immediate",
		"expected_salary":    "24 LPA",
	}

	quickFillBytes, err := services.FormatQuickFillJSON(quickFill)
	if err != nil {
		testingContext.Fatalf("FormatQuickFillJSON failed: %v", err)
	}
	var parsed map[string]any
	if unmarshalErr := json.Unmarshal(quickFillBytes, &parsed); unmarshalErr != nil {
		testingContext.Fatalf("failed parsing quick_fill.json: %v", unmarshalErr)
	}
	if parsed["notice_period"] != "Immediate" || parsed["expected_salary"] != "24 LPA" {
		testingContext.Fatalf("unexpected quick_fill.json content: %+v", parsed)
	}

	payloadOne := services.CandidateProfileSyncPayload{
		FullName:          "Dhruv Test",
		CustomFormAnswers: quickFill,
		SyncedAt:          "2026-12-17T10:00:00Z",
	}
	payloadTwo := services.CandidateProfileSyncPayload{
		FullName:          "Dhruv Test",
		CustomFormAnswers: quickFill,
		SyncedAt:          "2026-12-18T12:00:00Z",
	}

	if services.ComputeProfileContentHash(payloadOne) != services.ComputeProfileContentHash(payloadTwo) {
		testingContext.Fatalf("expected identical content hashes when only SyncedAt differs")
	}

	markdown := services.FormatProfileMarkdown(payloadOne)
	if !strings.Contains(markdown, "## Quick Fill & Application Answers") || !strings.Contains(markdown, "24 LPA") {
		testingContext.Fatalf("expected Quick Fill section in PROFILE.md, got:\n%s", markdown)
	}
}

/*
TestResolveBidirectionalSyncDirection verifies push, pull, in_sync, and conflict timestamp winner logic.
*/
func TestResolveBidirectionalSyncDirection(testingContext *testing.T) {
	now := time.Now().UTC()
	earlier := now.Add(-1 * time.Hour)

	if dir := services.ResolveBidirectionalSyncDirection("auto", "h1", "h1", "h1", true, now, earlier); dir != "in_sync" {
		testingContext.Fatalf("expected in_sync when both match last synced hash, got %s", dir)
	}
	if dir := services.ResolveBidirectionalSyncDirection("auto", "h2", "h1", "h1", true, now, earlier); dir != "push" {
		testingContext.Fatalf("expected push when only local changed, got %s", dir)
	}
	if dir := services.ResolveBidirectionalSyncDirection("auto", "h1", "h2", "h1", true, earlier, now); dir != "pull" {
		testingContext.Fatalf("expected pull when only remote changed, got %s", dir)
	}
	if dir := services.ResolveBidirectionalSyncDirection("auto", "h2", "h3", "h1", true, earlier, now); dir != "pull" {
		testingContext.Fatalf("expected pull when both changed and remote is newer, got %s", dir)
	}
	if dir := services.ResolveBidirectionalSyncDirection("auto", "h2", "h3", "h1", true, now, earlier); dir != "push" {
		testingContext.Fatalf("expected push when both changed and local is newer, got %s", dir)
	}
	if dir := services.ResolveBidirectionalSyncDirection("auto", "h1", "", "", false, earlier, earlier); dir != "push" {
		testingContext.Fatalf("expected push when remote profile does not exist yet, got %s", dir)
	}
}

/*
TestShouldAutoSyncProfileHandlesNilPool verifies ShouldAutoSyncProfile fails closed when pool or user ID is missing.
*/
func TestShouldAutoSyncProfileHandlesNilPool(testingContext *testing.T) {
	syncService := services.NewProfileSyncService(nil, nil, "secret")
	if syncService.ShouldAutoSyncProfile(context.Background(), "user-123") {
		testingContext.Fatalf("expected false when database pool is nil")
	}
	if syncService.ShouldAutoSyncProfile(context.Background(), "") {
		testingContext.Fatalf("expected false when user ID is empty")
	}
}
