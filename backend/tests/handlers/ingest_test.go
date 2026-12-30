package handlers_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/handlers"
	"github.com/Dhruv1249/Job-cruiser/backend/utils"
)

func TestExtractTechTagsMatchesKnownKeywords(t *testing.T) {
	testCases := []struct {
		name            string
		title           string
		description     string
		expectedPresent []string
		expectedAbsent  []string
	}{
		{
			name:            "backend engineer with Go and Postgres",
			title:           "Backend Engineer",
			description:     "We use golang, postgres, kubernetes, and redis heavily.",
			expectedPresent: []string{"golang", "postgres", "kubernetes", "redis"},
			expectedAbsent:  []string{"java", "swift"},
		},
		{
			name:            "frontend engineer with React and TypeScript",
			title:           "Frontend Engineer",
			description:     "Strong React and TypeScript skills required. HTML, CSS a plus.",
			expectedPresent: []string{"react", "typescript", "html", "css"},
			expectedAbsent:  []string{"rust", "kafka"},
		},
		{
			name:            "ML platform engineer with Python and TensorFlow",
			title:           "ML Platform Engineer",
			description:     "Experience with Python, TensorFlow, Spark, and Hadoop.",
			expectedPresent: []string{"python", "tensorflow", "spark", "hadoop"},
			expectedAbsent:  []string{"php", "ruby"},
		},
		{
			name:            "empty description and title returns no tags",
			title:           "",
			description:     "",
			expectedPresent: []string{},
			expectedAbsent:  []string{"go", "python", "react"},
		},
		{
			name:            "hyphen-joined compound prevents keyword match",
			title:           "Engineer",
			description:     "Working with golang-adjacent tooling and node-based routing.",
			expectedPresent: []string{},
			expectedAbsent:  []string{"golang", "node"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tags := handlers.ExtractTechTags(tc.title, tc.description)
			tagSet := make(map[string]bool)
			for _, tag := range tags {
				tagSet[tag] = true
			}
			for _, expected := range tc.expectedPresent {
				if !tagSet[expected] {
					t.Errorf("expected tag %q to be present in result %v", expected, tags)
				}
			}
			for _, absent := range tc.expectedAbsent {
				if tagSet[absent] {
					t.Errorf("expected tag %q to be absent from result %v", absent, tags)
				}
			}
		})
	}
}

func TestExtractExperienceRangeFormat(t *testing.T) {
	testCases := []struct {
		name        string
		title       string
		description string
		expected    string
	}{
		{
			name:        "standard range 3-5 years",
			title:       "Backend Engineer",
			description: "We require 3-5 years of relevant experience.",
			expected:    "3-5 years",
		},
		{
			name:        "range with 'to' separator",
			title:       "SDE",
			description: "Candidates with 2 to 4 years of experience preferred.",
			expected:    "2-4 years",
		},
		{
			name:        "plus format 5+ years",
			title:       "Staff Engineer",
			description: "5+ years of software engineering experience required.",
			expected:    "5+ years",
		},
		{
			name:        "minimum prefix at least 3 years",
			title:       "Senior Engineer",
			description: "At least 3 years working with distributed systems.",
			expected:    "3+ years",
		},
		{
			name:        "minimum prefix minimum of 2 years",
			title:       "Junior Dev",
			description: "Minimum of 2 years of professional coding experience.",
			expected:    "2+ years",
		},
		{
			name:        "simple suffix years of experience",
			title:       "Cloud Engineer",
			description: "4 years of experience with cloud platforms.",
			expected:    "4+ years",
		},
		{
			name:        "no experience mentioned returns empty string",
			title:       "Intern",
			description: "No prior experience needed — we will train you.",
			expected:    "",
		},
		{
			name:        "experience in title takes priority when no description match",
			title:       "7+ years Backend Engineer",
			description: "Come join our team.",
			expected:    "7+ years",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := handlers.ExtractExperience(tc.title, tc.description)
			if result != tc.expected {
				t.Errorf("ExtractExperience(%q, %q): expected %q, got %q",
					tc.title, tc.description, tc.expected, result)
			}
		})
	}
}

func TestContainsWordBehavior(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		word     string
		expected bool
	}{
		{
			name:     "exact standalone word matches",
			text:     "we use go for our services",
			word:     "go",
			expected: true,
		},
		{
			name:     "word inside larger word does not match",
			text:     "we use golang not go-lang",
			word:     "go",
			expected: false,
		},
		{
			name:     "word at start of string matches",
			text:     "python is required",
			word:     "python",
			expected: true,
		},
		{
			name:     "word at end of string matches",
			text:     "primary language is rust",
			word:     "rust",
			expected: true,
		},
		{
			name:     "hyphen before word prevents match because hyphen is alphanumeric",
			text:     "node-based architecture",
			word:     "node",
			expected: false,
		},
		{
			name:     "empty text never matches",
			text:     "",
			word:     "go",
			expected: false,
		},
		{
			name:     "c++ matches with special character boundary",
			text:     "proficient in c++ and c#",
			word:     "c++",
			expected: true,
		},
		{
			name:     "word with forward slash matches",
			text:     "ci/cd pipeline experience required",
			word:     "ci/cd",
			expected: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := handlers.ContainsWord(tc.text, tc.word)
			if result != tc.expected {
				t.Errorf("ContainsWord(%q, %q): expected %v, got %v",
					tc.text, tc.word, tc.expected, result)
			}
		})
	}
}

func TestIsAlphanumericClassifiesCorrectly(t *testing.T) {
	alphanumericChars := []byte{'a', 'z', '0', '9', '+', '#', '/', '-'}
	nonAlphanumericChars := []byte{' ', '.', ',', '!', '(', ')', '_'}

	for _, ch := range alphanumericChars {
		if !handlers.IsAlphanumeric(ch) {
			t.Errorf("expected character %q to be classified as alphanumeric", ch)
		}
	}

	for _, ch := range nonAlphanumericChars {
		if handlers.IsAlphanumeric(ch) {
			t.Errorf("expected character %q to be classified as non-alphanumeric", ch)
		}
	}
}

func TestEnrichJobDescriptionsPayloadSerialization(t *testing.T) {
	requestPayload := handlers.EnrichJobDescriptionsRequest{
		Updates: []handlers.EnrichJobDescriptionItem{
			{
				ID:              "job-uuid-123",
				DescriptionText: "Experienced backend engineer required.",
			},
		},
		ExpiredIDs: []string{"job-uuid-dead-1"},
	}

	if len(requestPayload.Updates) != 1 {
		t.Fatalf("expected 1 update, got %d", len(requestPayload.Updates))
	}
	if requestPayload.Updates[0].ID != "job-uuid-123" {
		t.Errorf("expected ID 'job-uuid-123', got %s", requestPayload.Updates[0].ID)
	}
	if requestPayload.Updates[0].DescriptionText != "Experienced backend engineer required." {
		t.Errorf("expected DescriptionText match, got %s", requestPayload.Updates[0].DescriptionText)
	}
	if len(requestPayload.ExpiredIDs) != 1 || requestPayload.ExpiredIDs[0] != "job-uuid-dead-1" {
		t.Errorf("expected ExpiredIDs ['job-uuid-dead-1'], got %v", requestPayload.ExpiredIDs)
	}
}

func TestEvaluateLinkedInEnrichmentAlertThresholds(t *testing.T) {
	testCases := []struct {
		name        string
		total       int
		enriched    int
		missing     int
		expectAlert bool
	}{
		{
			name:        "no linkedin jobs scraped",
			total:       0,
			enriched:    0,
			missing:     0,
			expectAlert: false,
		},
		{
			name:        "healthy run with minor deleted postings",
			total:       50,
			enriched:    45,
			missing:     5,
			expectAlert: false,
		},
		{
			name:        "small batch of 3 missing without total threshold",
			total:       3,
			enriched:    0,
			missing:     3,
			expectAlert: false,
		},
		{
			name:        "total failure when 5 or more scraped and zero enriched",
			total:       6,
			enriched:    0,
			missing:     6,
			expectAlert: true,
		},
		{
			name:        "majority degraded when 10 or more scraped and >=50% missing",
			total:       20,
			enriched:    8,
			missing:     12,
			expectAlert: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			shouldAlert, title, message := handlers.EvaluateLinkedInEnrichmentAlert(tc.total, tc.enriched, tc.missing)
			if shouldAlert != tc.expectAlert {
				t.Fatalf("EvaluateLinkedInEnrichmentAlert(%d, %d, %d) = %v, want %v",
					tc.total, tc.enriched, tc.missing, shouldAlert, tc.expectAlert)
			}
			if shouldAlert && (title == "" || message == "") {
				t.Fatalf("expected non-empty alert title and message when alert fires")
			}
		})
	}
}

func TestEvaluateLongRunningScraperAlert(t *testing.T) {
	baseTime := time.Date(2026, 12, 28, 21, 0, 0, 0, time.UTC)
	testCases := []struct {
		name        string
		runID       string
		elapsed     time.Duration
		threshold   time.Duration
		jobsAdded   int
		expectAlert bool
	}{
		{
			name:        "run below 6h threshold does not alert",
			runID:       "run-short",
			elapsed:     5*time.Hour + 59*time.Minute,
			threshold:   6 * time.Hour,
			jobsAdded:   1200,
			expectAlert: false,
		},
		{
			name:        "run exactly at 6h threshold triggers alert",
			runID:       "run-boundary",
			elapsed:     6 * time.Hour,
			threshold:   6 * time.Hour,
			jobsAdded:   1500,
			expectAlert: true,
		},
		{
			name:        "run stuck over 33h triggers alert",
			runID:       "run-stuck",
			elapsed:     33*time.Hour + 22*time.Minute,
			threshold:   6 * time.Hour,
			jobsAdded:   2370,
			expectAlert: true,
		},
		{
			name:        "disabled non-positive threshold does not alert",
			runID:       "run-disabled",
			elapsed:     24 * time.Hour,
			threshold:   0,
			jobsAdded:   100,
			expectAlert: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			shouldAlert, title, message := handlers.EvaluateLongRunningScraperAlert(
				testCase.runID,
				baseTime,
				baseTime.Add(testCase.elapsed),
				testCase.threshold,
				testCase.jobsAdded,
			)
			if shouldAlert != testCase.expectAlert {
				t.Fatalf("EvaluateLongRunningScraperAlert() = %v, want %v", shouldAlert, testCase.expectAlert)
			}
			if shouldAlert && (title == "" || message == "") {
				t.Fatalf("expected non-empty alert title and message when alert fires")
			}
			if shouldAlert && !strings.Contains(message, testCase.runID) {
				t.Fatalf("expected alert message to include runID %q, got %q", testCase.runID, message)
			}
		})
	}
}

func TestResolveLongRunAlertConfiguration(t *testing.T) {
	t.Setenv("SCRAPER_LONG_RUN_ALERT_HOURS", "")
	t.Setenv("SCRAPER_LONG_RUN_CHECK_INTERVAL_MINUTES", "")
	if got := handlers.ResolveLongRunAlertThreshold(); got != 6*time.Hour {
		t.Fatalf("default threshold = %v, want 6h", got)
	}
	if got := handlers.ResolveLongRunAlertInterval(); got != 5*time.Minute {
		t.Fatalf("default interval = %v, want 5m", got)
	}

	t.Setenv("SCRAPER_LONG_RUN_ALERT_HOURS", "8.5")
	t.Setenv("SCRAPER_LONG_RUN_CHECK_INTERVAL_MINUTES", "10")
	if got := handlers.ResolveLongRunAlertThreshold(); got != 510*time.Minute {
		t.Fatalf("override threshold = %v, want 8h30m", got)
	}
	if got := handlers.ResolveLongRunAlertInterval(); got != 10*time.Minute {
		t.Fatalf("override interval = %v, want 10m", got)
	}

	t.Setenv("SCRAPER_LONG_RUN_ALERT_HOURS", "-2")
	t.Setenv("SCRAPER_LONG_RUN_CHECK_INTERVAL_MINUTES", "invalid")
	if got := handlers.ResolveLongRunAlertThreshold(); got != 6*time.Hour {
		t.Fatalf("invalid threshold fallback = %v, want 6h", got)
	}
	if got := handlers.ResolveLongRunAlertInterval(); got != 5*time.Minute {
		t.Fatalf("invalid interval fallback = %v, want 5m", got)
	}
}

func TestJobWithoutDescriptionItemSerialization(t *testing.T) {
	item := handlers.JobWithoutDescriptionItem{
		ID:    "job-uuid-456",
		URL:   "https://www.linkedin.com/jobs/view/456",
		Title: "Staff Software Engineer",
	}

	if item.ID != "job-uuid-456" {
		t.Errorf("expected ID 'job-uuid-456', got %s", item.ID)
	}
	if item.URL != "https://www.linkedin.com/jobs/view/456" {
		t.Errorf("expected URL match, got %s", item.URL)
	}
	if item.Title != "Staff Software Engineer" {
		t.Errorf("expected Title match, got %s", item.Title)
	}
}

func TestFinishRequestSourceDistributionSerialization(t *testing.T) {
	rawJSON := []byte(`{
		"run_id": "run-xyz-789",
		"status": "success",
		"error_message": "",
		"sources_hit": {
			"greenhouse": 120,
			"lever": 85,
			"ashby": 45
		}
	}`)

	var finishRequest handlers.FinishRequest
	unmarshalErr := json.Unmarshal(rawJSON, &finishRequest)
	if unmarshalErr != nil {
		t.Fatalf("unexpected unmarshal error: %v", unmarshalErr)
	}

	if finishRequest.RunID != "run-xyz-789" {
		t.Errorf("expected run_id 'run-xyz-789', got %s", finishRequest.RunID)
	}
	if finishRequest.Status != "success" {
		t.Errorf("expected status 'success', got %s", finishRequest.Status)
	}
	if len(finishRequest.SourcesHit) == 0 {
		t.Fatalf("expected sources_hit to not be empty")
	}

	var sourceDistributionMap map[string]int
	distributionErr := json.Unmarshal(finishRequest.SourcesHit, &sourceDistributionMap)
	if distributionErr != nil {
		t.Fatalf("unexpected sources_hit map unmarshal error: %v", distributionErr)
	}

	if sourceDistributionMap["greenhouse"] != 120 {
		t.Errorf("expected greenhouse count 120, got %d", sourceDistributionMap["greenhouse"])
	}
	if sourceDistributionMap["lever"] != 85 {
		t.Errorf("expected lever count 85, got %d", sourceDistributionMap["lever"])
	}
	if sourceDistributionMap["ashby"] != 45 {
		t.Errorf("expected ashby count 45, got %d", sourceDistributionMap["ashby"])
	}
}

func TestFinishRequestGranularSourcesAggregation(t *testing.T) {
	rawJSON := []byte(`{
		"run_id": "run-telemetry-456",
		"status": "success",
		"sources_hit": {
			"linkedin:sde i:india": {"jobs_found": 200, "duration_seconds": 15.0},
			"linkedin:frontend:india": {"jobs_found": 100, "duration_seconds": 10.0},
			"indeed:backend:remote": {"jobs_found": 50, "duration_seconds": 4.5}
		}
	}`)

	var finishRequest handlers.FinishRequest
	unmarshalErr := json.Unmarshal(rawJSON, &finishRequest)
	if unmarshalErr != nil {
		t.Fatalf("unexpected unmarshal error: %v", unmarshalErr)
	}

	aggregatedPayload, aggErr := utils.AggregateSourceStatistics(finishRequest.SourcesHit)
	if aggErr != nil {
		t.Fatalf("unexpected aggregation error: %v", aggErr)
	}

	var parsedMetrics map[string]utils.ScraperPlatformMetric
	if parseErr := json.Unmarshal(aggregatedPayload, &parsedMetrics); parseErr != nil {
		t.Fatalf("unexpected metric parse error: %v", parseErr)
	}

	if parsedMetrics["linkedin"].JobsFound != 300 {
		t.Errorf("expected 300 jobs for linkedin, got %d", parsedMetrics["linkedin"].JobsFound)
	}
	if parsedMetrics["linkedin"].QueryCount != 2 {
		t.Errorf("expected query count 2 for linkedin, got %d", parsedMetrics["linkedin"].QueryCount)
	}
	if parsedMetrics["indeed"].JobsFound != 50 {
		t.Errorf("expected 50 jobs for indeed, got %d", parsedMetrics["indeed"].JobsFound)
	}
}

func TestPrepareNormalizedIngestJobsDeduplicatesAndExtractsSalary(t *testing.T) {
	payload := []handlers.IngestJobPayload{
		{
			Title:           "Senior Go Backend Engineer",
			Company:         "Acme Cloud",
			Source:          "Greenhouse",
			AbsoluteURL:     "https://boards.greenhouse.io/acme/jobs/101",
			Location:        "Remote - India",
			Departments:     []string{"Engineering"},
			TechStack:       []string{"Go", "PostgreSQL"},
			DescriptionText: "Compensation range $120,000 - $160,000 per year. Build distributed systems.",
		},
		{
			Title:           "Senior Go Backend Engineer Duplicate",
			Company:         "Acme Cloud",
			Source:          "Greenhouse",
			AbsoluteURL:     "https://boards.greenhouse.io/acme/jobs/101",
			Location:        "Remote - India",
			DescriptionText: "Duplicate URL in same batch should be ignored.",
		},
		{
			Title:       "Missing URL Entry",
			Company:     "Skip Co",
			AbsoluteURL: "",
		},
	}

	prepared := handlers.PrepareNormalizedIngestJobs(payload)
	if len(prepared) != 1 {
		t.Fatalf("expected 1 deduplicated valid job, got %d", len(prepared))
	}

	job := prepared[0]
	if !job.IsRemote {
		t.Errorf("expected IsRemote=true for location %q", job.Location)
	}
	if job.Source != "greenhouse" {
		t.Errorf("expected normalized source 'greenhouse', got %q", job.Source)
	}
	if job.SalaryMin == nil || *job.SalaryMin != 120000 {
		t.Errorf("expected extracted SalaryMin 120000, got %v", job.SalaryMin)
	}
	if job.SalaryMax == nil || *job.SalaryMax != 160000 {
		t.Errorf("expected extracted SalaryMax 160000, got %v", job.SalaryMax)
	}
	if len(job.URLHash) != 32 {
		t.Errorf("expected 32-byte URLHash, got %d", len(job.URLHash))
	}
	if job.TagsText != "engineering go postgresql" {
		t.Errorf("expected TagsText 'engineering go postgresql', got %q", job.TagsText)
	}
}

func TestBuildUnmappedCompanyProbeQueryRotatesProbedTimestamp(t *testing.T) {
	query := handlers.BuildUnmappedCompanyProbeQuery()
	requiredFragments := []string{
		"ats_probed_at ASC NULLS FIRST",
		"UPDATE companies",
		"SET ats_probed_at = CURRENT_TIMESTAMP",
		"company_ats_boards",
		"RETURNING",
	}
	for _, fragment := range requiredFragments {
		if !strings.Contains(query, fragment) {
			t.Errorf("expected probe query to contain %q, got:\n%s", fragment, query)
		}
	}
}

func TestBuildStaleRunCancelQueryUsesSevenHourTimeout(t *testing.T) {
	query := handlers.BuildStaleRunCancelQuery()
	if !strings.Contains(query, "INTERVAL '7 hours'") {
		t.Errorf("expected 7-hour timeout interval, got:\n%s", query)
	}
	if !strings.Contains(query, "7-hour timeout") {
		t.Errorf("expected 7-hour error message, got:\n%s", query)
	}
}

func TestParseCompanyProbeLimitAllowsUpToTenThousand(t *testing.T) {
	if got := handlers.ParseCompanyProbeLimit("10000"); got != 10000 {
		t.Errorf("expected 10000, got %d", got)
	}
	if got := handlers.ParseCompanyProbeLimit("10001"); got != 500 {
		t.Errorf("expected fallback 500 for >10000, got %d", got)
	}
	if got := handlers.ParseCompanyProbeLimit(""); got != 500 {
		t.Errorf("expected fallback 500 for empty, got %d", got)
	}
}

