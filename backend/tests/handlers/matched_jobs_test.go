package handlers_test

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/handlers"
)

/*
TestMatchedJobResponseSerialization verifies that MatchedJobResponse includes scraped_at field when marshaled to JSON.
*/
func TestMatchedJobResponseSerialization(t *testing.T) {
	response := handlers.MatchedJobResponse{
		JobID:             "test-job-uuid",
		Title:             "Senior Backend Engineer",
		Company:           "Acme Corp",
		Location:          "Remote",
		IsRemote:          true,
		Source:            "Greenhouse",
		URL:               "https://example.com/job/123",
		PostedDate:        "2026-08-10",
		ScrapedAt:         "2026-08-12 10:00:00",
		Seniority:         "Senior",
		Summary:           "Great Go role",
		RawDescription:    "Full Job Description",
		MatchScore:        85,
		MatchReasoning:    "Matches Go and backend skills",
		TechStack:         []string{"Go", "PostgreSQL"},
		IsMatched:         true,
		Currency:          "USD",
		IsViewed:          false,
		ApplicationStatus: "unapplied",
		IsNew:             true,
		HasTailoredDocs:   true,
		AIModel:           "gemini-2.5-flash",
	}

	jsonBytes, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("failed to marshal MatchedJobResponse: %v", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		t.Fatalf("failed to unmarshal JSON: %v", err)
	}

	scrapedAtValue, exists := parsed["scraped_at"]
	if !exists {
		t.Fatalf("expected scraped_at field in JSON output")
	}

	if scrapedAtValue != "2026-08-12 10:00:00" {
		t.Errorf("expected scraped_at '2026-08-12 10:00:00', got '%v'", scrapedAtValue)
	}

	hasTailoredValue, hasTailoredExists := parsed["has_tailored_docs"]
	if !hasTailoredExists {
		t.Fatalf("expected has_tailored_docs field in JSON output")
	}

	if hasTailoredValue != true {
		t.Errorf("expected has_tailored_docs true, got '%v'", hasTailoredValue)
	}

	aiModelValue, aiModelExists := parsed["ai_model"]
	if !aiModelExists {
		t.Fatalf("expected ai_model field in JSON output")
	}

	if aiModelValue != "gemini-2.5-flash" {
		t.Errorf("expected ai_model 'gemini-2.5-flash', got '%v'", aiModelValue)
	}
}

/*
TestMatchedJobResponseUnmarshaling verifies roundtrip unmarshaling of MatchedJobResponse fields.
*/
func TestMatchedJobResponseUnmarshaling(t *testing.T) {
	rawJSON := []byte(`{
		"job_id": "job-abc-456",
		"title": "Staff Infrastructure Engineer",
		"company": "CloudScale Inc",
		"location": "San Francisco, CA",
		"is_remote": false,
		"source": "Lever",
		"url": "https://example.com/job/456",
		"posted_date": "2026-08-26",
		"scraped_at": "2026-08-27 08:30:00",
		"seniority": "Staff",
		"summary": "Kubernetes and platform infrastructure role",
		"raw_description": "Managing multi-region Kubernetes clusters.",
		"match_score": 94,
		"match_reasoning": "Deep experience in Kubernetes and Go",
		"tech_stack": ["Kubernetes", "Go", "Terraform"],
		"is_matched": true,
		"salary_min": 210000,
		"salary_max": 250000,
		"currency": "USD",
		"is_viewed": true,
		"application_status": "applied",
		"is_new": false,
		"has_tailored_docs": true,
		"ai_model": "mistral-small-2506"
	}`)

	var parsedResponse handlers.MatchedJobResponse
	unmarshalError := json.Unmarshal(rawJSON, &parsedResponse)
	if unmarshalError != nil {
		t.Fatalf("failed to unmarshal JSON into MatchedJobResponse: %v", unmarshalError)
	}

	if parsedResponse.JobID != "job-abc-456" {
		t.Errorf("expected JobID 'job-abc-456', got '%s'", parsedResponse.JobID)
	}
	if parsedResponse.MatchScore != 94 {
		t.Errorf("expected MatchScore 94, got %d", parsedResponse.MatchScore)
	}
	if !parsedResponse.IsViewed {
		t.Errorf("expected IsViewed to be true")
	}
	if !parsedResponse.HasTailoredDocs {
		t.Errorf("expected HasTailoredDocs to be true")
	}
	if parsedResponse.AIModel != "mistral-small-2506" {
		t.Errorf("expected AIModel 'mistral-small-2506', got '%s'", parsedResponse.AIModel)
	}
	if len(parsedResponse.TechStack) != 3 {
		t.Errorf("expected 3 items in TechStack, got %d", len(parsedResponse.TechStack))
	}
}
/*
TestUnmarshalStringJSONValidArray verifies that a valid JSON array string is correctly decoded into a Go string slice.
*/
func TestUnmarshalStringJSONValidArray(t *testing.T) {
	raw := `["Go","PostgreSQL","Docker"]`
	var result []string
	if err := handlers.UnmarshalStringJSON(raw, &result); err != nil {
		t.Fatalf("expected no error for valid JSON array, got: %v", err)
	}
	if len(result) != 3 {
		t.Errorf("expected 3 items, got %d", len(result))
	}
	if result[0] != "Go" || result[1] != "PostgreSQL" || result[2] != "Docker" {
		t.Errorf("unexpected values: %v", result)
	}
}

/*
TestUnmarshalStringJSONEmptyArray verifies that an empty JSON array is decoded to an empty slice without error.
*/
func TestUnmarshalStringJSONEmptyArray(t *testing.T) {
	raw := `[]`
	var result []string
	if err := handlers.UnmarshalStringJSON(raw, &result); err != nil {
		t.Fatalf("expected no error for empty JSON array, got: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 items, got %d", len(result))
	}
}

/*
TestUnmarshalStringJSONInvalidInput verifies that malformed JSON returns a non-nil error.
*/
func TestUnmarshalStringJSONInvalidInput(t *testing.T) {
	raw := `not valid json`
	var result []string
	if err := handlers.UnmarshalStringJSON(raw, &result); err == nil {
		t.Fatal("expected error for malformed JSON, got nil")
	}
}

/*
TestMatchedJobResponseApplicationStatusField verifies that the application_status field is correctly serialized.
*/
func TestMatchedJobResponseApplicationStatusField(t *testing.T) {
	statuses := []string{"unapplied", "bookmarked", "applied", "interviewing", "offer", "rejected"}
	for _, status := range statuses {
		response := handlers.MatchedJobResponse{
			JobID:             "test-id",
			ApplicationStatus: status,
			TechStack:         []string{},
		}
		jsonBytes, err := json.Marshal(response)
		if err != nil {
			t.Fatalf("failed to marshal for status %q: %v", status, err)
		}
		var parsed map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
			t.Fatalf("failed to unmarshal for status %q: %v", status, err)
		}
		got, ok := parsed["application_status"]
		if !ok {
			t.Errorf("application_status field missing for status %q", status)
			continue
		}
		if got != status {
			t.Errorf("expected application_status %q, got %q", status, got)
		}
	}
}

/*
TestBuildMatchedJobsSQLUsesDeferredJoinAndActiveFiltersWithSearch verifies that search uses tsvector and trigram indexes while respecting all active filters.
*/
func TestBuildMatchedJobsSQLUsesDeferredJoinAndActiveFiltersWithSearch(t *testing.T) {
	sqlQuery, args := handlers.BuildMatchedJobsSQL(handlers.MatchedJobsQueryOptions{
		UserID:             "user-uuid-1",
		MinScore:           70,
		MaxScore:           100,
		HoursFilter:        24,
		MatchScope:         "matched_only",
		RemoteOnly:         true,
		ApplicationStatus:  "unapplied",
		SourceParam:        "greenhouse,lever",
		SearchQuery:        "golang",
		SortBy:             "score_desc",
		IncludeDescription: true,
		Limit:              50,
		Offset:             0,
	})

	if !strings.Contains(sqlQuery, "WITH matched_search_ids AS") || !strings.Contains(sqlQuery, "paged_jobs AS") {
		t.Errorf("expected deferred-join and UNION search CTEs in SQL, got:\n%s", sqlQuery)
	}
	if !strings.Contains(sqlQuery, "j_s.search_tsv @@ to_tsquery('english'") {
		t.Errorf("expected full-text search predicate on search_tsv, got:\n%s", sqlQuery)
	}
	if !strings.Contains(sqlQuery, "j_t.title ILIKE") || !strings.Contains(sqlQuery, "JOIN companies c_s ON c_s.id = j_c.company_id WHERE c_s.name ILIKE") {
		t.Errorf("expected UNION trigram title and company join predicates for >=3 char search")
	}
	if !strings.Contains(sqlQuery, "j.is_remote = true") || !strings.Contains(sqlQuery, "INTERVAL '24 hours'") {
		t.Errorf("expected active remote_only and hours filters to remain enforced alongside search")
	}
	if !strings.Contains(sqlQuery, "COALESCE(ujm.match_score, 0) >= $") {
		t.Errorf("expected min_score filter alongside search")
	}
	if strings.Contains(sqlQuery, "ORDER BY (search_rank *") {
		t.Errorf("inner CTE ORDER BY must not reference output alias search_rank inside arithmetic expression")
	}
	if len(args) < 6 {
		t.Errorf("expected bound SQL arguments, got %d", len(args))
	}
}

/*
TestBuildMatchedJobsSQLShortSearchSkipsTrigramAndHonorsOmitDescription verifies 2-char queries rely on tsvector and omit raw_desc when requested.
*/
func TestBuildMatchedJobsSQLShortSearchSkipsTrigramAndHonorsOmitDescription(t *testing.T) {
	sqlQuery, _ := handlers.BuildMatchedJobsSQL(handlers.MatchedJobsQueryOptions{
		UserID:             "user-uuid-1",
		MaxScore:           100,
		SearchQuery:        "go",
		SortBy:             "date_desc",
		IncludeDescription: false,
		Limit:              20,
		Offset:             0,
	})

	if !strings.Contains(sqlQuery, "j_s.search_tsv @@ to_tsquery('english'") {
		t.Errorf("expected search_tsv predicate for short query 'go'")
	}
	if strings.Contains(sqlQuery, "j_t.title ILIKE") {
		t.Errorf("expected short 2-char search to skip ILIKE trigram branch")
	}
	if strings.Contains(sqlQuery, "COALESCE(j.raw_desc, '')") {
		t.Errorf("expected raw_desc selection to be omitted when IncludeDescription=false")
	}
	if !strings.Contains(sqlQuery, "ORDER BY j.scraped_at DESC") {
		t.Errorf("expected explicit sort_by=date_desc to be preserved")
	}
}

/*
TestBuildMatchedJobsSQLATSFilters verifies work models, employment types, salary USD, YoE, easy apply, and tailored filters.
*/
func TestBuildMatchedJobsSQLATSFilters(t *testing.T) {
	sqlQuery, args := handlers.BuildMatchedJobsSQL(handlers.MatchedJobsQueryOptions{
		UserID:              "user-uuid-2",
		MaxScore:            100,
		WorkModels:          []string{"remote", "hybrid"},
		EmploymentTypes:     []string{"full_time", "intern_ppo"},
		Seniorities:         []string{"entry", "mid"},
		SalaryMinUSD:        50000,
		SalaryDisclosedOnly: true,
		MaxRequiredYoE:      3,
		EasyApplyOnly:       true,
		TailoredOnly:        true,
		CriteriaMetOnly:     true,
		SortBy:              "salary_desc",
		Limit:               30,
		Offset:              0,
	})

	requiredFragments := []string{
		"LOWER(COALESCE(j.work_model",
		"LOWER(COALESCE(j.employment_type, j.job_type, ''))",
		"LEFT JOIN currency_exchange_rates fx",
		"j.salary_min_usd",
		"j.salary_max_usd",
		"j.inferred_required_yoe",
		"j.is_easy_apply = true",
		"resume_versions",
		"COALESCE(ujm.notification_criteria_met, false) = true",
	}
	for _, fragment := range requiredFragments {
		if !strings.Contains(sqlQuery, fragment) {
			t.Errorf("expected SQL fragment %q in generated query:\n%s", fragment, sqlQuery)
		}
	}
	if len(args) < 6 {
		t.Errorf("expected bound SQL arguments for ATS filters, got %d", len(args))
	}
}

/*
TestBuildMatchedJobsSQLOnTheFlyFXConversion verifies any-currency salary filtering computes annualized USD via live exchange rates.
*/
func TestBuildMatchedJobsSQLOnTheFlyFXConversion(t *testing.T) {
	sqlQuery, args := handlers.BuildMatchedJobsSQL(handlers.MatchedJobsQueryOptions{
		UserID:         "user-uuid-inr",
		MaxScore:       100,
		SalaryMin:      1700000,
		SalaryCurrency: "INR",
		SalaryPeriod:   "yearly",
		CurrencyRates: map[string]float64{
			"USD": 1.0,
			"INR": 85.0,
		},
		SortBy: "salary_desc",
		Limit:  20,
		Offset: 0,
	})

	if !strings.Contains(sqlQuery, "LEFT JOIN currency_exchange_rates fx ON fx.currency_code = UPPER(COALESCE(NULLIF(TRIM(j.currency), ''), 'USD'))") {
		t.Fatalf("expected live FX table join in SQL query:\n%s", sqlQuery)
	}
	if !strings.Contains(sqlQuery, "COALESCE(fx.rate_from_usd, 1.0)") && !strings.Contains(sqlQuery, "fx.rate_from_usd") {
		t.Fatalf("expected live FX rate divisor expression in SQL query:\n%s", sqlQuery)
	}

	foundConvertedUSD := false
	for _, arg := range args {
		if intVal, ok := arg.(int); ok && intVal == 20000 {
			foundConvertedUSD = true
			break
		}
	}
	if !foundConvertedUSD {
		t.Fatalf("expected 1700000 INR/yearly at 85 INR/USD to bind 20000 USD filter threshold, args=%v", args)
	}
}

/*
TestMatchedStatsCacheHitExpiryAndInvalidation verifies per-user stats TTL caching and targeted invalidation.
*/
func TestMatchedStatsCacheHitExpiryAndInvalidation(t *testing.T) {
	currentNow := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	cache := handlers.NewMatchedStatsCache(30 * time.Second)
	cache.SetNowFunc(func() time.Time { return currentNow })

	var computeCalls int32
	compute := func() (map[string]interface{}, error) {
		count := atomic.AddInt32(&computeCalls, 1)
		return map[string]interface{}{"total_evaluated": int(count * 100)}, nil
	}

	first, err := cache.GetOrCompute("user-1", 30, false, compute)
	if err != nil || first["total_evaluated"] != 100 {
		t.Fatalf("expected first compute 100, got (%v, %v)", first, err)
	}

	currentNow = currentNow.Add(15 * time.Second)
	second, err := cache.GetOrCompute("user-1", 30, false, compute)
	if err != nil || second["total_evaluated"] != 100 || atomic.LoadInt32(&computeCalls) != 1 {
		t.Fatalf("expected cache hit without recompute, got (%v, calls=%d)", second, computeCalls)
	}

	currentNow = currentNow.Add(20 * time.Second)
	third, err := cache.GetOrCompute("user-1", 30, false, compute)
	if err != nil || third["total_evaluated"] != 200 || atomic.LoadInt32(&computeCalls) != 2 {
		t.Fatalf("expected cache expiry recompute 200, got (%v, calls=%d)", third, computeCalls)
	}

	cache.InvalidateUser("user-1")
	fourth, err := cache.GetOrCompute("user-1", 30, false, compute)
	if err != nil || fourth["total_evaluated"] != 300 || atomic.LoadInt32(&computeCalls) != 3 {
		t.Fatalf("expected invalidated recompute 300, got (%v, calls=%d)", fourth, computeCalls)
	}
}

/*
TestMatchedStatsCacheSingleflightDeduplicatesConcurrentRequests verifies concurrent cold misses share a single computation.
*/
func TestMatchedStatsCacheSingleflightDeduplicatesConcurrentRequests(t *testing.T) {
	cache := handlers.NewMatchedStatsCache(60 * time.Second)
	var computeCalls int32
	releaseGate := make(chan struct{})

	var wg sync.WaitGroup
	results := make([]int, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload, err := cache.GetOrCompute("user-concurrent", 30, false, func() (map[string]interface{}, error) {
				atomic.AddInt32(&computeCalls, 1)
				<-releaseGate
				return map[string]interface{}{"total_evaluated": 777}, nil
			})
			if err != nil {
				t.Errorf("unexpected error in worker %d: %v", idx, err)
				return
			}
			results[idx] = payload["total_evaluated"].(int)
		}(i)
	}

	time.Sleep(25 * time.Millisecond)
	close(releaseGate)
	wg.Wait()

	if atomic.LoadInt32(&computeCalls) != 1 {
		t.Fatalf("expected singleflight to run 1 computation, got %d", computeCalls)
	}
	for i, val := range results {
		if val != 777 {
			t.Errorf("expected worker %d result 777, got %d", i, val)
		}
	}
}

/*
TestMatchedStatsCacheStaleWhileRevalidate verifies stale entries serve immediately and trigger a single background refresh.
*/
func TestMatchedStatsCacheStaleWhileRevalidate(t *testing.T) {
	currentNow := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	cache := handlers.NewMatchedStatsCacheWithStale(30*time.Second, 10*time.Minute)
	cache.SetNowFunc(func() time.Time { return currentNow })

	var computeCalls int32
	refreshGate := make(chan struct{})

	first, err := cache.GetOrCompute("user-swr", 30, false, func() (map[string]interface{}, error) {
		atomic.AddInt32(&computeCalls, 1)
		return map[string]interface{}{"total_evaluated": 100}, nil
	})
	if err != nil || first["total_evaluated"] != 100 {
		t.Fatalf("expected initial 100, got (%v, %v)", first, err)
	}

	currentNow = currentNow.Add(45 * time.Second)
	staleServed, err := cache.GetOrCompute("user-swr", 30, false, func() (map[string]interface{}, error) {
		atomic.AddInt32(&computeCalls, 1)
		<-refreshGate
		return map[string]interface{}{"total_evaluated": 250}, nil
	})
	if err != nil || staleServed["total_evaluated"] != 100 {
		t.Fatalf("expected stale snapshot 100 immediately while background refresh runs, got (%v, %v)", staleServed, err)
	}

	currentNow = currentNow.Add(1 * time.Second)
	staleAgain, err := cache.GetOrCompute("user-swr", 30, false, func() (map[string]interface{}, error) {
		atomic.AddInt32(&computeCalls, 1)
		return map[string]interface{}{"total_evaluated": 999}, nil
	})
	if err != nil || staleAgain["total_evaluated"] != 100 {
		t.Fatalf("expected singleflight stale response 100, got (%v, %v)", staleAgain, err)
	}

	close(refreshGate)
	time.Sleep(25 * time.Millisecond)

	if atomic.LoadInt32(&computeCalls) != 2 {
		t.Fatalf("expected exact 1 initial + 1 background refresh call, got %d", computeCalls)
	}

	refreshed, err := cache.GetOrCompute("user-swr", 30, false, func() (map[string]interface{}, error) {
		atomic.AddInt32(&computeCalls, 1)
		return map[string]interface{}{"total_evaluated": 300}, nil
	})
	if err != nil || refreshed["total_evaluated"] != 250 {
		t.Fatalf("expected warmed background payload 250, got (%v, %v)", refreshed, err)
	}
}

/*
TestBuildMatchStatusQueriesExcludesUnenrichedLinkedInStubs verifies match-status pending counts ignore LinkedIn stubs missing JDs while still tracking them separately.
*/
func TestBuildMatchStatusQueriesExcludesUnenrichedLinkedInStubs(t *testing.T) {
	eligiblePendingSQL, missingLinkedInSQL := handlers.BuildMatchStatusQueries()

	if !strings.Contains(eligiblePendingSQL, "source != 'linkedin'") {
		t.Fatalf("expected eligible pending SQL to allow non-LinkedIn sources, got:\n%s", eligiblePendingSQL)
	}
	if !strings.Contains(eligiblePendingSQL, "LENGTH(COALESCE(raw_desc, '')) >= 80") {
		t.Fatalf("expected eligible pending SQL to require >= 80 chars for LinkedIn JDs, got:\n%s", eligiblePendingSQL)
	}
	if !strings.Contains(eligiblePendingSQL, "INTERVAL '2 days'") {
		t.Fatalf("expected 2-day cutoff in eligible pending SQL, got:\n%s", eligiblePendingSQL)
	}
	if !strings.Contains(missingLinkedInSQL, "source = 'linkedin'") {
		t.Fatalf("expected missing LinkedIn SQL to filter source = 'linkedin', got:\n%s", missingLinkedInSQL)
	}
	if !strings.Contains(missingLinkedInSQL, "LENGTH(COALESCE(raw_desc, '')) < 80") {
		t.Fatalf("expected missing LinkedIn SQL to count short/empty LinkedIn JDs (< 80 chars), got:\n%s", missingLinkedInSQL)
	}
}
