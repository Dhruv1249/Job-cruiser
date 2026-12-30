package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
	"github.com/Dhruv1249/Job-cruiser/backend/utils"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type IngestHandler struct {
	DB           *pgxpool.Pool
	MatchService services.BatchMatchEvaluator
	FCMService   *services.FCMService
}

type StartRunResponse struct {
	RunID string `json:"run_id"`
}

type IngestJobPayload struct {
	JobID           interface{} `json:"job_id"`
	Title           string      `json:"title"`
	Company         string      `json:"company"`
	Source          string      `json:"source"`
	UpdatedAt       string      `json:"updated_at"`
	AbsoluteURL     string      `json:"absolute_url"`
	Location        string      `json:"location"`
	Departments     []string    `json:"departments"`
	Offices         []string    `json:"offices"`
	DescriptionText string      `json:"description_text"`
	Seniority       string      `json:"seniority"`
	Summary         string      `json:"summary"`
	TechStack       []string    `json:"tech_stack"`
	SalaryMin       float64     `json:"salary_min"`
	SalaryMax       float64     `json:"salary_max"`
	Currency        string      `json:"currency"`
}

type IngestRawRequest struct {
	RunID string             `json:"run_id" binding:"required"`
	Jobs  []IngestJobPayload `json:"jobs" binding:"required"`
}

type FinishRequest struct {
	RunID        string          `json:"run_id" binding:"required"`
	Status       string          `json:"status" binding:"required"`
	ErrorMessage string          `json:"error_message"`
	SourcesHit   json.RawMessage `json:"sources_hit"`
}

/*
BuildStaleRunCancelQuery returns the SQL statement that auto-cancels stale scraper runs
that have remained in 'running' state for longer than 7 hours.
*/
func BuildStaleRunCancelQuery() string {
	return `
		UPDATE scraper_runs
		SET status = 'cancelled',
		    finished_at = CURRENT_TIMESTAMP,
		    error_message = 'Auto-cancelled: run exceeded 7-hour timeout without receiving a finish signal'
		WHERE status = 'running'
		  AND started_at < CURRENT_TIMESTAMP - INTERVAL '7 hours';
	`
}

/*
StartRun registers a new scraper run in the telemetry tracking tables after auto-cancelling
any existing runs that have been in 'running' status for longer than 7 hours.
*/
func (h *IngestHandler) StartRun(c *gin.Context) {
	ctx := context.Background()

	staleRunCancelQuery := BuildStaleRunCancelQuery()
	if _, cancelErr := h.DB.Exec(ctx, staleRunCancelQuery); cancelErr != nil {
		log.Printf("StartRun: failed to auto-cancel stale runs: %v", cancelErr)
	}

	var runID string
	query := `
		INSERT INTO scraper_runs (started_at, status, jobs_added, sources_hit)
		VALUES (CURRENT_TIMESTAMP, 'running', 0, '[]'::jsonb)
		RETURNING id;
	`
	err := h.DB.QueryRow(ctx, query).Scan(&runID)
	if err != nil {
		log.Printf("Failed to start scraper run: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start scraper run recording"})
		return
	}

	c.JSON(http.StatusOK, StartRunResponse{RunID: runID})
}

/*
NormalizedIngestJob represents a sanitized, deduplicated job payload ready for bulk database insertion.
*/
type NormalizedIngestJob struct {
	CompanyName    string
	InferredDomain string
	Title          string
	Location       string
	IsRemote       bool
	Source         string
	AbsoluteURL    string
	URLHash        []byte
	TagsJSON       []byte
	TagsText       string
	Description    string
	JobType        string
	SalaryMin      *float64
	SalaryMax      *float64
	Currency       string
}

/*
PrepareNormalizedIngestJobs normalizes, sanitizes UTF-8, extracts salary, and deduplicates incoming jobs by URL.
*/
func PrepareNormalizedIngestJobs(jobs []IngestJobPayload) []NormalizedIngestJob {
	seenURLs := make(map[string]struct{}, len(jobs))
	normalized := make([]NormalizedIngestJob, 0, len(jobs))

	for _, job := range jobs {
		cleanURL := strings.ToValidUTF8(strings.TrimSpace(job.AbsoluteURL), "")
		if cleanURL == "" {
			continue
		}
		if _, duplicate := seenURLs[cleanURL]; duplicate {
			continue
		}
		seenURLs[cleanURL] = struct{}{}

		cleanTitle := strings.ToValidUTF8(strings.TrimSpace(job.Title), "")
		cleanCompanyInput := strings.ToValidUTF8(strings.TrimSpace(job.Company), "")
		cleanLocation := strings.ToValidUTF8(strings.TrimSpace(job.Location), "")
		cleanDescription := strings.ToValidUTF8(job.DescriptionText, "")

		companyName := utils.ExtractCompanyName(cleanCompanyInput, cleanURL, cleanTitle)
		inferredDomain := utils.ExtractCompanyDomain(cleanURL)

		locLower := strings.ToLower(cleanLocation)
		isRemote := strings.Contains(locLower, "remote") ||
			strings.Contains(locLower, "anywhere") ||
			strings.Contains(locLower, "wfh")

		source := strings.ToLower(strings.TrimSpace(job.Source))
		if source == "" {
			source = "unknown"
		}

		var tags []string
		for _, dep := range job.Departments {
			cleanedTag := strings.ToLower(strings.TrimSpace(strings.ToValidUTF8(dep, "")))
			if cleanedTag != "" {
				tags = append(tags, cleanedTag)
			}
		}
		for _, ts := range job.TechStack {
			cleanedTag := strings.ToLower(strings.TrimSpace(strings.ToValidUTF8(ts, "")))
			if cleanedTag != "" {
				tags = append(tags, cleanedTag)
			}
		}
		if tags == nil {
			tags = []string{}
		}
		tagsJSON, _ := json.Marshal(tags)
		tagsText := strings.Join(tags, " ")

		jobType := "Full-time"
		titleLower := strings.ToLower(cleanTitle)
		if strings.Contains(titleLower, "intern") || strings.Contains(titleLower, "co-op") {
			jobType = "Internship"
		} else if strings.Contains(titleLower, "contract") {
			jobType = "Contract"
		}

		var salMinParam, salMaxParam *float64
		if job.SalaryMin > 0 {
			val := job.SalaryMin
			salMinParam = &val
		}
		if job.SalaryMax > 0 {
			val := job.SalaryMax
			salMaxParam = &val
		}
		if salMinParam == nil && salMaxParam == nil && cleanDescription != "" {
			extractedMin, extractedMax := utils.ExtractSalaryFromText(cleanDescription)
			if extractedMin != nil && extractedMax != nil {
				minFloat := float64(*extractedMin)
				maxFloat := float64(*extractedMax)
				salMinParam = &minFloat
				salMaxParam = &maxFloat
			}
		}

		curr := strings.TrimSpace(job.Currency)
		if curr == "" {
			curr = "USD"
		}

		normalized = append(normalized, NormalizedIngestJob{
			CompanyName:    companyName,
			InferredDomain: inferredDomain,
			Title:          cleanTitle,
			Location:       cleanLocation,
			IsRemote:       isRemote,
			Source:         source,
			AbsoluteURL:    cleanURL,
			URLHash:        utils.ComputeURLHash(cleanURL),
			TagsJSON:       tagsJSON,
			TagsText:       tagsText,
			Description:    cleanDescription,
			JobType:        jobType,
			SalaryMin:      salMinParam,
			SalaryMax:      salMaxParam,
			Currency:       curr,
		})
	}

	return normalized
}

/*
IngestRaw deduplicates scraped jobs against seen_job_urls, bulk-resolves companies, and inserts new jobs with precomputed search vectors.
*/
func (h *IngestHandler) IngestRaw(c *gin.Context) {
	var req IngestRawRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid input payload: " + err.Error()})
		return
	}

	ctx := context.Background()

	var currentStatus string
	checkRunQuery := `SELECT status FROM scraper_runs WHERE id = $1`
	err := h.DB.QueryRow(ctx, checkRunQuery, req.RunID).Scan(&currentStatus)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Scraper run not found"})
		return
	}
	if currentStatus != "running" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Scraper run is not active"})
		return
	}

	normalizedJobs := PrepareNormalizedIngestJobs(req.Jobs)

	tx, err := h.DB.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to begin transaction"})
		return
	}
	defer tx.Rollback(ctx)

	insertedCount := 0
	batchSourceFound := make(map[string]int)
	batchSourceAdded := make(map[string]int)
	batchCompanyAdded := make(map[string]int)

	for _, job := range normalizedJobs {
		batchSourceFound[job.Source]++
	}

	var newJobs []NormalizedIngestJob
	if len(normalizedJobs) > 0 {
		urlHashes := make([][]byte, 0, len(normalizedJobs))
		for _, job := range normalizedJobs {
			urlHashes = append(urlHashes, job.URLHash)
		}

		unseenSet := make(map[string]bool)
		dedupRows, dedupErr := tx.Query(
			ctx,
			`INSERT INTO seen_job_urls (url_hash)
			 SELECT u FROM unnest($1::bytea[]) AS u
			 ON CONFLICT (url_hash) DO NOTHING
			 RETURNING url_hash;`,
			urlHashes,
		)
		if dedupErr == nil {
			for dedupRows.Next() {
				var hashBytes []byte
				if scanErr := dedupRows.Scan(&hashBytes); scanErr == nil {
					unseenSet[string(hashBytes)] = true
				}
			}
			dedupRows.Close()
			for _, job := range normalizedJobs {
				if unseenSet[string(job.URLHash)] {
					newJobs = append(newJobs, job)
				}
			}
		} else {
			newJobs = normalizedJobs
		}
	}

	if len(newJobs) > 0 {
		companyCache, companyErr := resolveBatchCompanies(ctx, tx, newJobs)
		if companyErr != nil {
			log.Printf("IngestRaw: bulk company resolution failed, falling back per-job: %v", companyErr)
			companyCache = make(map[string]string)
		}

		bulkInserted, bulkErr := bulkInsertNewJobs(ctx, tx, newJobs, companyCache)
		if bulkErr != nil {
			log.Printf("IngestRaw: bulk insert failed (%v), falling back to savepoint loop", bulkErr)
			for jobIndex, job := range newJobs {
				savepointName := fmt.Sprintf("sp_%d", jobIndex)
				if _, spErr := tx.Exec(ctx, fmt.Sprintf("SAVEPOINT %s", savepointName)); spErr != nil {
					continue
				}
				jobInserted, insertErr := insertNormalizedJob(ctx, tx, job, companyCache)
				if insertErr != nil {
					if _, rbErr := tx.Exec(ctx, fmt.Sprintf("ROLLBACK TO SAVEPOINT %s", savepointName)); rbErr != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit raw job ingestion"})
						return
					}
					continue
				}
				_, _ = tx.Exec(ctx, fmt.Sprintf("RELEASE SAVEPOINT %s", savepointName))
				if jobInserted {
					insertedCount++
					batchSourceAdded[job.Source]++
					if job.CompanyName != "" {
						batchCompanyAdded[job.CompanyName]++
					}
				}
			}
		} else {
			insertedCount = len(bulkInserted)
			for _, insertedURL := range bulkInserted {
				for _, job := range newJobs {
					if job.AbsoluteURL == insertedURL {
						batchSourceAdded[job.Source]++
						if job.CompanyName != "" {
							batchCompanyAdded[job.CompanyName]++
						}
						break
					}
				}
			}
		}
	}

	if sourceErr := upsertJobSources(ctx, tx, batchSourceAdded); sourceErr != nil {
		log.Printf("IngestRaw: failed to upsert job_sources: %v", sourceErr)
	}

	var existingSourcesJSON, existingCompaniesJSON []byte
	_ = tx.QueryRow(ctx, `SELECT COALESCE(sources_hit, '{}'::jsonb), COALESCE(companies_hit, '[]'::jsonb) FROM scraper_runs WHERE id = $1`, req.RunID).Scan(&existingSourcesJSON, &existingCompaniesJSON)

	cumulativeSources := make(map[string]utils.ScraperPlatformMetric)
	if len(existingSourcesJSON) > 0 {
		var rawMap map[string]interface{}
		if unmarshalErr := json.Unmarshal(existingSourcesJSON, &rawMap); unmarshalErr == nil {
			for sourceName, val := range rawMap {
				metric := utils.ScraperPlatformMetric{}
				if numCount, isNum := val.(float64); isNum {
					metric.JobsFound = int(numCount)
				} else if m, isMap := val.(map[string]interface{}); isMap {
					if jf, ok := m["jobs_found"].(float64); ok {
						metric.JobsFound = int(jf)
					}
					if ja, ok := m["jobs_added"].(float64); ok {
						metric.JobsAdded = int(ja)
					}
					if ds, ok := m["duration_seconds"].(float64); ok {
						metric.DurationSeconds = ds
					}
					if qc, ok := m["query_count"].(float64); ok {
						metric.QueryCount = int(qc)
					}
				}
				cumulativeSources[sourceName] = metric
			}
		}
	}
	for sourceName, foundCount := range batchSourceFound {
		metric := cumulativeSources[sourceName]
		metric.JobsFound += foundCount
		metric.JobsAdded += batchSourceAdded[sourceName]
		if metric.QueryCount == 0 {
			metric.QueryCount = 1
		}
		cumulativeSources[sourceName] = metric
	}
	updatedSourcesJSON, _ := json.Marshal(cumulativeSources)

	cumulativeCompanies := make(map[string]int)
	if len(existingCompaniesJSON) > 0 {
		var compList []struct {
			CompanyName string `json:"company_name"`
			JobsAdded   int    `json:"jobs_added"`
		}
		if unmarshalErr := json.Unmarshal(existingCompaniesJSON, &compList); unmarshalErr == nil {
			for _, item := range compList {
				cumulativeCompanies[item.CompanyName] += item.JobsAdded
			}
		}
	}
	for compName, addCount := range batchCompanyAdded {
		cumulativeCompanies[compName] += addCount
	}

	type companyCountItem struct {
		CompanyName string `json:"company_name"`
		JobsAdded   int    `json:"jobs_added"`
	}
	var topCompanyList []companyCountItem
	for compName, count := range cumulativeCompanies {
		topCompanyList = append(topCompanyList, companyCountItem{CompanyName: compName, JobsAdded: count})
	}
	sort.Slice(topCompanyList, func(i, j int) bool {
		return topCompanyList[i].JobsAdded > topCompanyList[j].JobsAdded
	})
	if len(topCompanyList) > 30 {
		topCompanyList = topCompanyList[:30]
	}
	updatedCompaniesJSON, _ := json.Marshal(topCompanyList)

	updateRunQuery := `
		UPDATE scraper_runs
		SET jobs_added = jobs_added + $1,
		    sources_hit = $2,
		    companies_hit = $3
		WHERE id = $4;
	`
	if _, execErr := tx.Exec(ctx, updateRunQuery, insertedCount, updatedSourcesJSON, updatedCompaniesJSON, req.RunID); execErr != nil {
		log.Printf("IngestRaw: failed to update run telemetry: %v", execErr)
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit raw job ingestion"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":    "Raw jobs ingested successfully",
		"jobs_added": insertedCount,
	})
}

func resolveBatchCompanies(ctx context.Context, tx pgx.Tx, jobs []NormalizedIngestJob) (map[string]string, error) {
	companyCache := make(map[string]string)
	lowerToCanonical := make(map[string]string)
	lowerToDomain := make(map[string]string)

	for _, job := range jobs {
		lowerKey := strings.ToLower(job.CompanyName)
		if _, exists := lowerToCanonical[lowerKey]; !exists {
			lowerToCanonical[lowerKey] = job.CompanyName
		}
		if job.InferredDomain != "" && lowerToDomain[lowerKey] == "" {
			lowerToDomain[lowerKey] = job.InferredDomain
		}
	}

	lowerNames := make([]string, 0, len(lowerToCanonical))
	for lowerName := range lowerToCanonical {
		lowerNames = append(lowerNames, lowerName)
	}

	rows, err := tx.Query(ctx, `SELECT id, LOWER(name) FROM companies WHERE LOWER(name) = ANY($1);`, lowerNames)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, lowerName string
		if scanErr := rows.Scan(&id, &lowerName); scanErr == nil {
			companyCache[lowerName] = id
		}
	}
	rows.Close()

	for _, lowerName := range lowerNames {
		if _, found := companyCache[lowerName]; !found {
			var insertedID string
			insertErr := tx.QueryRow(
				ctx,
				`INSERT INTO companies (name) VALUES ($1) RETURNING id;`,
				lowerToCanonical[lowerName],
			).Scan(&insertedID)
			if insertErr != nil {
				return nil, insertErr
			}
			companyCache[lowerName] = insertedID
		}
	}

	for lowerName, domain := range lowerToDomain {
		companyID := companyCache[lowerName]
		if companyID != "" && domain != "" {
			_, _ = tx.Exec(
				ctx,
				`UPDATE companies
				 SET domain = $1
				 WHERE id = $2
				   AND (domain IS NULL OR domain = '')
				   AND NOT EXISTS (SELECT 1 FROM companies WHERE domain = $1);`,
				domain,
				companyID,
			)
		}
	}

	return companyCache, nil
}

func bulkInsertNewJobs(ctx context.Context, tx pgx.Tx, jobs []NormalizedIngestJob, companyCache map[string]string) ([]string, error) {
	if _, err := tx.Exec(ctx, `SAVEPOINT sp_bulk_jobs`); err != nil {
		return nil, err
	}

	companyIDs := make([]string, len(jobs))
	companyNames := make([]string, len(jobs))
	titles := make([]string, len(jobs))
	locations := make([]string, len(jobs))
	isRemotes := make([]bool, len(jobs))
	sources := make([]string, len(jobs))
	urls := make([]string, len(jobs))
	tagsJSONList := make([][]byte, len(jobs))
	tagsTexts := make([]string, len(jobs))
	descriptions := make([]string, len(jobs))
	jobTypes := make([]string, len(jobs))
	salMins := make([]*float64, len(jobs))
	salMaxs := make([]*float64, len(jobs))
	currencies := make([]string, len(jobs))

	for i, job := range jobs {
		companyID := companyCache[strings.ToLower(job.CompanyName)]
		if companyID == "" {
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT sp_bulk_jobs`)
			return nil, fmt.Errorf("missing company_id for %q", job.CompanyName)
		}
		companyIDs[i] = companyID
		companyNames[i] = job.CompanyName
		titles[i] = job.Title
		locations[i] = job.Location
		isRemotes[i] = job.IsRemote
		sources[i] = job.Source
		urls[i] = job.AbsoluteURL
		tagsJSONList[i] = job.TagsJSON
		tagsTexts[i] = job.TagsText
		descriptions[i] = job.Description
		jobTypes[i] = job.JobType
		salMins[i] = job.SalaryMin
		salMaxs[i] = job.SalaryMax
		currencies[i] = job.Currency
	}

	bulkQuery := `
		INSERT INTO jobs (
			company_id, title, location, is_remote, source, url, tags, raw_desc, job_type,
			salary_min, salary_max, currency, scraped_at, ai_evaluated, search_tsv
		)
		SELECT
			b.company_id,
			b.title,
			b.location,
			b.is_remote,
			b.source,
			b.url,
			b.tags_json,
			b.raw_desc,
			b.job_type,
			b.salary_min,
			b.salary_max,
			b.currency,
			CURRENT_TIMESTAMP,
			false,
			setweight(to_tsvector('english', COALESCE(b.title, '')), 'A') ||
			setweight(to_tsvector('english', COALESCE(b.company_name, '') || ' ' || COALESCE(b.tags_text, '')), 'B') ||
			setweight(to_tsvector('english', COALESCE(b.location, '')), 'C') ||
			setweight(to_tsvector('english', LEFT(COALESCE(b.raw_desc, ''), 50000)), 'D')
		FROM unnest(
			$1::uuid[],
			$2::text[],
			$3::text[],
			$4::text[],
			$5::bool[],
			$6::text[],
			$7::text[],
			$8::jsonb[],
			$9::text[],
			$10::text[],
			$11::text[],
			$12::float8[],
			$13::float8[],
			$14::text[]
		) AS b(
			company_id, company_name, title, location, is_remote, source, url,
			tags_json, tags_text, raw_desc, job_type, salary_min, salary_max, currency
		)
		ON CONFLICT (url) DO NOTHING
		RETURNING url;
	`

	rows, err := tx.Query(
		ctx,
		bulkQuery,
		companyIDs, companyNames, titles, locations, isRemotes, sources, urls,
		tagsJSONList, tagsTexts, descriptions, jobTypes, salMins, salMaxs, currencies,
	)
	if err != nil {
		_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT sp_bulk_jobs`)
		return nil, err
	}

	var insertedURLs []string
	for rows.Next() {
		var u string
		if scanErr := rows.Scan(&u); scanErr == nil {
			insertedURLs = append(insertedURLs, u)
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT sp_bulk_jobs`)
		return nil, rowsErr
	}
	rows.Close()

	_, _ = tx.Exec(ctx, `RELEASE SAVEPOINT sp_bulk_jobs`)
	return insertedURLs, nil
}

func insertNormalizedJob(ctx context.Context, tx pgx.Tx, job NormalizedIngestJob, companyCache map[string]string) (bool, error) {
	var companyID string
	cacheKey := strings.ToLower(job.CompanyName)
	if cachedID, exists := companyCache[cacheKey]; exists {
		companyID = cachedID
	} else {
		compLookup := `SELECT id FROM companies WHERE LOWER(name) = LOWER($1)`
		compErr := tx.QueryRow(ctx, compLookup, job.CompanyName).Scan(&companyID)
		if compErr != nil {
			insertCompQuery := `INSERT INTO companies (name) VALUES ($1) RETURNING id`
			if scanErr := tx.QueryRow(ctx, insertCompQuery, job.CompanyName).Scan(&companyID); scanErr != nil {
				return false, fmt.Errorf("upsert company %q: %w", job.CompanyName, scanErr)
			}
		}
		companyCache[cacheKey] = companyID
	}

	if job.InferredDomain != "" {
		updateDomainQuery := `
			UPDATE companies
			SET domain = $1
			WHERE id = $2
			  AND (domain IS NULL OR domain = '')
			  AND NOT EXISTS (SELECT 1 FROM companies WHERE domain = $1)
		`
		_, _ = tx.Exec(ctx, updateDomainQuery, job.InferredDomain, companyID)
	}

	upsertQuery := `
		INSERT INTO jobs (
			company_id, title, location, is_remote, source, url, tags, raw_desc, job_type,
			salary_min, salary_max, currency, scraped_at, ai_evaluated, search_tsv
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, CURRENT_TIMESTAMP, false,
			setweight(to_tsvector('english', COALESCE($2, '')), 'A') ||
			setweight(to_tsvector('english', COALESCE($13, '') || ' ' || COALESCE($14, '')), 'B') ||
			setweight(to_tsvector('english', COALESCE($3, '')), 'C') ||
			setweight(to_tsvector('english', LEFT(COALESCE($8, ''), 50000)), 'D')
		)
		ON CONFLICT (url) DO NOTHING
		RETURNING id;
	`
	var insertedID string
	execErr := tx.QueryRow(
		ctx,
		upsertQuery,
		companyID, job.Title, job.Location, job.IsRemote, job.Source, job.AbsoluteURL,
		job.TagsJSON, job.Description, job.JobType, job.SalaryMin, job.SalaryMax, job.Currency,
		job.CompanyName, job.TagsText,
	).Scan(&insertedID)
	if execErr != nil && execErr.Error() != "no rows in result set" {
		return false, fmt.Errorf("upsert job %q: %w", job.AbsoluteURL, execErr)
	}
	return insertedID != "", nil
}

/*
FinishRun marks a scraper run as completed and triggers AI evaluation in the background.
*/
func (h *IngestHandler) FinishRun(c *gin.Context) {
	var req FinishRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid input payload"})
		return
	}

	statusClean := strings.ToLower(req.Status)
	if statusClean != "success" && statusClean != "failed" {
		statusClean = "finished"
	}

	var err error
	var runSourcesMap map[string]utils.ScraperPlatformMetric
	if len(req.SourcesHit) > 0 && string(req.SourcesHit) != "null" {
		aggregatedSourcesPayload, aggregationError := utils.AggregateSourceStatistics(req.SourcesHit)
		if aggregationError == nil {
			_ = json.Unmarshal(aggregatedSourcesPayload, &runSourcesMap)
		}
	}
	if runSourcesMap == nil {
		runSourcesMap = make(map[string]utils.ScraperPlatformMetric)
	}

	var existingSourcesJSON, existingCompaniesJSON []byte
	_ = h.DB.QueryRow(context.Background(), `
		SELECT COALESCE(sources_hit, '{}'::jsonb), COALESCE(companies_hit, '[]'::jsonb)
		FROM scraper_runs WHERE id = $1
	`, req.RunID).Scan(&existingSourcesJSON, &existingCompaniesJSON)

	if len(existingSourcesJSON) > 0 {
		var existingMap map[string]utils.ScraperPlatformMetric
		if unmarshalErr := json.Unmarshal(existingSourcesJSON, &existingMap); unmarshalErr == nil {
			for src, metric := range existingMap {
				m := runSourcesMap[src]
				if m.JobsAdded == 0 {
					m.JobsAdded = metric.JobsAdded
				}
				if m.JobsFound == 0 {
					m.JobsFound = metric.JobsFound
				}
				runSourcesMap[src] = m
			}
		}
	}

	sourceCountsRows, srcErr := h.DB.Query(context.Background(), `
		SELECT LOWER(TRIM(source)), count(*)
		FROM jobs
		WHERE scraped_at >= (SELECT started_at - INTERVAL '2 minute' FROM scraper_runs WHERE id = $1)
		GROUP BY LOWER(TRIM(source));
	`, req.RunID)
	if srcErr == nil {
		for sourceCountsRows.Next() {
			var srcName string
			var count int
			if scanErr := sourceCountsRows.Scan(&srcName, &count); scanErr == nil && srcName != "" {
				metric := runSourcesMap[srcName]
				metric.JobsAdded = count
				if metric.JobsFound == 0 {
					metric.JobsFound = count
				}
				if metric.QueryCount == 0 {
					metric.QueryCount = 1
				}
				runSourcesMap[srcName] = metric
			}
		}
		sourceCountsRows.Close()
	}

	type companyCountItem struct {
		CompanyName string `json:"company_name"`
		JobsAdded   int    `json:"jobs_added"`
	}
	var topCompanyList []companyCountItem
	compRows, compErr := h.DB.Query(context.Background(), `
		SELECT c.name, count(*)
		FROM jobs j
		JOIN companies c ON j.company_id = c.id
		WHERE j.scraped_at >= (SELECT started_at - INTERVAL '2 minute' FROM scraper_runs WHERE id = $1)
		GROUP BY c.name
		ORDER BY count(*) DESC
		LIMIT 30;
	`, req.RunID)
	if compErr == nil {
		for compRows.Next() {
			var compName string
			var count int
			if scanErr := compRows.Scan(&compName, &count); scanErr == nil && strings.TrimSpace(compName) != "" {
				topCompanyList = append(topCompanyList, companyCountItem{
					CompanyName: compName,
					JobsAdded:   count,
				})
			}
		}
		compRows.Close()
	}
	if len(topCompanyList) == 0 && len(existingCompaniesJSON) > 0 {
		_ = json.Unmarshal(existingCompaniesJSON, &topCompanyList)
	}

	finalSourcesJSON, _ := json.Marshal(runSourcesMap)
	finalCompaniesJSON, _ := json.Marshal(topCompanyList)

	query := `
		UPDATE scraper_runs
		SET status = $1,
		    finished_at = CURRENT_TIMESTAMP,
		    error_message = $2,
		    sources_hit = $3,
		    companies_hit = $4
		WHERE id = $5;
	`
	_, err = h.DB.Exec(context.Background(), query, statusClean, req.ErrorMessage, finalSourcesJSON, finalCompaniesJSON, req.RunID)
	if err != nil {
		log.Printf("Failed to finish scraper run: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update scraper run closure status"})
		return
	}

	if statusClean == "success" {
		go h.checkLinkedInEnrichmentHealthAndAlert(req.RunID)
		if h.MatchService != nil {
			go func() {
				log.Printf("[IngestHandler] Triggering AI evaluation pass.")
				h.MatchService.EvaluatePendingForAllUsers(context.Background())
			}()
		}
	}

	c.JSON(http.StatusOK, gin.H{"message": "Scraper run recorded as completed"})
}

// GetATSSlugs retrieves all active ATS platform and slug configurations.
func (handler *IngestHandler) GetATSSlugs(contextInstance *gin.Context) {
	rows, queryError := handler.DB.Query(
		context.Background(),
		`SELECT platform, slug FROM company_ats_boards WHERE is_active = true ORDER BY platform, slug`,
	)
	if queryError != nil {
		contextInstance.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to query ATS slugs"})
		return
	}
	defer rows.Close()

	platformSlugMap := make(map[string][]string)
	for rows.Next() {
		var platformName string
		var companySlug string
		if scanError := rows.Scan(&platformName, &companySlug); scanError != nil {
			continue
		}
		platformSlugMap[platformName] = append(platformSlugMap[platformName], companySlug)
	}

	contextInstance.JSON(http.StatusOK, gin.H{"data": platformSlugMap})
}

var atsSlugValidationRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,98}[a-zA-Z0-9]$|^[a-zA-Z0-9]$`)

// RegisterATSSlug registers or reactivates an ATS board slug.
func (handler *IngestHandler) RegisterATSSlug(contextInstance *gin.Context) {
	var requestPayload struct {
		Platform string `json:"platform" binding:"required"`
		Slug     string `json:"slug" binding:"required"`
	}
	if bindError := contextInstance.ShouldBindJSON(&requestPayload); bindError != nil {
		contextInstance.JSON(http.StatusBadRequest, gin.H{"error": "platform and slug are required"})
		return
	}

	cleanSlug := strings.TrimSpace(requestPayload.Slug)
	if !atsSlugValidationRegex.MatchString(cleanSlug) {
		contextInstance.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ATS slug format"})
		return
	}

	_, executionError := handler.DB.Exec(
		context.Background(),
		`INSERT INTO company_ats_boards (platform, slug, company_id)
		 VALUES ($1, $2, COALESCE(
		     (SELECT id FROM companies WHERE LOWER(name) = LOWER($2) LIMIT 1),
		     (SELECT id FROM companies WHERE domain ILIKE $2 || '.%' LIMIT 1)
		 ))
		 ON CONFLICT (platform, slug) DO UPDATE
		     SET is_active = true,
		         company_id = COALESCE(company_ats_boards.company_id, EXCLUDED.company_id),
		         last_seen_at = CURRENT_TIMESTAMP`,
		requestPayload.Platform,
		cleanSlug,
	)
	if executionError != nil {
		contextInstance.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to register ATS slug"})
		return
	}

	contextInstance.JSON(http.StatusOK, gin.H{"message": "ATS slug registered successfully"})
}

// CompanyProbeTarget represents a company entry with optional domain for career page probing.
type CompanyProbeTarget struct {
	Name   string `json:"name"`
	Domain string `json:"domain,omitempty"`
}

/*
BuildUnmappedCompanyProbeQuery constructs an atomic SQL statement that selects the next batch
of unmapped companies (prioritizing unprobed companies, verified domains, and companies with existing jobs)
and stamps ats_probed_at so subsequent runs rotate across the full company catalog.
*/
func BuildUnmappedCompanyProbeQuery() string {
	return `
		WITH selected AS (
			SELECT c.id, c.name, COALESCE(c.domain, '') AS domain
			FROM companies c
			WHERE c.name != ''
			  AND NOT EXISTS (
			      SELECT 1 FROM company_ats_boards b
			      WHERE b.company_id = c.id OR LOWER(b.slug) = LOWER(c.name)
			  )
			ORDER BY c.ats_probed_at ASC NULLS FIRST,
			         (c.domain IS NOT NULL AND c.domain != '') DESC,
			         EXISTS (SELECT 1 FROM jobs j WHERE j.company_id = c.id) DESC,
			         c.name
			LIMIT $1
		)
		UPDATE companies AS target
		SET ats_probed_at = CURRENT_TIMESTAMP
		FROM selected
		WHERE target.id = selected.id
		RETURNING selected.name, selected.domain;
	`
}

const (
	defaultCompanyProbeLimit = 500
	maxCompanyProbeLimit     = 10000
)

/*
ParseCompanyProbeLimit parses the requested unmapped company probe batch size, enforcing bounds up to 10000.
*/
func ParseCompanyProbeLimit(rawLimit string) int {
	parsedLimit, conversionError := strconv.Atoi(strings.TrimSpace(rawLimit))
	if conversionError != nil || parsedLimit <= 0 || parsedLimit > maxCompanyProbeLimit {
		return defaultCompanyProbeLimit
	}
	return parsedLimit
}

// GetAllCompanyNames retrieves and claims the next rotation batch of unmapped companies for career page probing.
func (handler *IngestHandler) GetAllCompanyNames(contextInstance *gin.Context) {
	queryLimit := ParseCompanyProbeLimit(contextInstance.DefaultQuery("limit", "500"))

	queryStatement := BuildUnmappedCompanyProbeQuery()
	rows, queryError := handler.DB.Query(contextInstance.Request.Context(), queryStatement, queryLimit)
	if queryError != nil {
		contextInstance.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to query companies"})
		return
	}
	defer rows.Close()

	var targetsList []CompanyProbeTarget
	for rows.Next() {
		var target CompanyProbeTarget
		if scanError := rows.Scan(&target.Name, &target.Domain); scanError == nil && target.Name != "" {
			targetsList = append(targetsList, target)
		}
	}

	contextInstance.JSON(http.StatusOK, gin.H{"data": targetsList, "count": len(targetsList)})
}

// ==========================================================
// TECH STACK KEYWORD EXTRACTION HELPERS
// ==========================================================

var knownTechKeywords = []string{
	"go", "golang", "python", "java", "javascript", "typescript", "react", "vue", "angular",
	"node", "nodejs", "rust", "c++", "c#", ".net", "ruby", "rails", "php", "aws", "gcp", "azure",
	"docker", "kubernetes", "postgres", "postgresql", "mysql", "redis", "mongodb", "sqlite",
	"kafka", "graphql", "rest", "grpc", "microservices", "swift", "kotlin", "flutter", "dart",
	"terraform", "pytorch", "tensorflow", "ci/cd", "html", "css", "sql", "nosql", "django",
	"flask", "spring", "spark", "hadoop",
}

func ExtractTechTags(title, description string) []string {
	text := strings.ToLower(title + " " + description)
	var tags []string

	for _, kw := range knownTechKeywords {
		if ContainsWord(text, kw) {
			tags = append(tags, kw)
		}
	}
	return tags
}

func ContainsWord(text, word string) bool {
	index := 0
	for {
		i := strings.Index(text[index:], word)
		if i == -1 {
			return false
		}
		start := index + i
		end := start + len(word)

		startOk := start == 0 || !IsAlphanumeric(text[start-1])
		endOk := end == len(text) || !IsAlphanumeric(text[end])

		if startOk && endOk {
			return true
		}
		index = end
		if index >= len(text) {
			break
		}
	}
	return false
}

func IsAlphanumeric(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '#' || c == '/' || c == '-'
}

// ==========================================================
// EXPERIENCE EXTRACTION HELPERS
// ==========================================================

var rangeRegex = regexp.MustCompile(`\b(\d+)\s*(?:-|to)\s*(\d+)\s*(?:years?|yrs?)\b`)
var plusRegex = regexp.MustCompile(`\b(\d+)\s*\+\s*(?:years?|yrs?)\b`)
var minRegex = regexp.MustCompile(`(?i)\b(?:at\s+least|minimum\s+of|requires?|with)\s+(\d+)\s*(?:years?|yrs?)\b`)
var simpleRegex = regexp.MustCompile(`(?i)\b(\d+)\s*(?:years?|yrs?)(?:\s+of)?\s+experience\b`)

func ExtractExperience(title, description string) string {
	text := strings.ToLower(title + " " + description)

	// 1. Try ranges first (e.g. "3-5 years")
	if loc := rangeRegex.FindStringSubmatch(text); len(loc) == 3 {
		return fmt.Sprintf("%s-%s years", loc[1], loc[2])
	}

	// 2. Try plus format (e.g. "5+ years")
	if loc := plusRegex.FindStringSubmatch(text); len(loc) == 2 {
		return fmt.Sprintf("%s+ years", loc[1])
	}

	// 3. Try minimum prefix matches (e.g. "at least 3 years")
	if loc := minRegex.FindStringSubmatch(text); len(loc) == 2 {
		return fmt.Sprintf("%s+ years", loc[1])
	}

	// 4. Try simple suffix matches (e.g. "5 years of experience")
	if loc := simpleRegex.FindStringSubmatch(text); len(loc) == 2 {
		return fmt.Sprintf("%s+ years", loc[1])
	}

	return ""
}

type JobWithoutDescriptionItem struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

type EnrichJobDescriptionItem struct {
	ID              string `json:"id" binding:"required"`
	DescriptionText string `json:"description_text" binding:"required"`
}

type EnrichJobDescriptionsRequest struct {
	Updates    []EnrichJobDescriptionItem `json:"updates"`
	ExpiredIDs []string                   `json:"expired_ids"`
}

func (h *IngestHandler) GetJobsWithoutDescription(c *gin.Context) {
	source := c.DefaultQuery("source", "linkedin")
	limitStr := c.DefaultQuery("limit", "100")
	limit := 100
	if parsedLimit, err := strconv.Atoi(limitStr); err == nil && parsedLimit > 0 && parsedLimit <= 200 {
		limit = parsedLimit
	}

	sinceMinutesStr := c.DefaultQuery("since_minutes", "120")
	sinceMinutes := 120
	if parsedSinceMinutes, err := strconv.Atoi(sinceMinutesStr); err == nil && parsedSinceMinutes > 0 {
		sinceMinutes = parsedSinceMinutes
	}

	offsetStr := c.DefaultQuery("offset", "0")
	offset := 0
	if parsedOffset, err := strconv.Atoi(offsetStr); err == nil && parsedOffset > 0 {
		offset = parsedOffset
	}

	query := `
		SELECT id, url, title
		FROM jobs
		WHERE source = $1 
		  AND (raw_desc IS NULL OR LENGTH(TRIM(raw_desc)) < 80)
		  AND scraped_at >= NOW() - ($3 || ' minutes')::interval
		ORDER BY scraped_at DESC
		LIMIT $2 OFFSET $4;
	`
	rows, err := h.DB.Query(c.Request.Context(), query, source, limit, strconv.Itoa(sinceMinutes), offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to query pending description jobs"})
		return
	}
	defer rows.Close()

	var jobs []JobWithoutDescriptionItem
	for rows.Next() {
		var item JobWithoutDescriptionItem
		if scanErr := rows.Scan(&item.ID, &item.URL, &item.Title); scanErr == nil {
			jobs = append(jobs, item)
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": jobs})
}

func (h *IngestHandler) EnrichJobDescriptions(c *gin.Context) {
	var req EnrichJobDescriptionsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid payload: " + err.Error()})
		return
	}

	ctx := c.Request.Context()
	var ids []string
	var descriptions []string
	for _, updateItem := range req.Updates {
		if updateItem.ID != "" && updateItem.DescriptionText != "" {
			ids = append(ids, updateItem.ID)
			descriptions = append(descriptions, updateItem.DescriptionText)
		}
	}

	expiredSeen := make(map[string]struct{}, len(req.ExpiredIDs))
	var expiredIDs []string
	for _, rawID := range req.ExpiredIDs {
		trimmedID := strings.TrimSpace(rawID)
		if trimmedID == "" {
			continue
		}
		if _, exists := expiredSeen[trimmedID]; !exists {
			expiredSeen[trimmedID] = struct{}{}
			expiredIDs = append(expiredIDs, trimmedID)
		}
	}

	if len(ids) == 0 && len(expiredIDs) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"message":       "No valid updates or expired postings provided",
			"updated_count": 0,
			"pruned_count":  0,
		})
		return
	}

	var updatedIDs []string
	if len(ids) > 0 {
		query := `
			UPDATE jobs
			SET raw_desc = batch_data.description,
			    ai_evaluated = CASE
			        WHEN COALESCE(LENGTH(TRIM(jobs.raw_desc)), 0) < 80 AND LENGTH(TRIM(batch_data.description)) >= 80 THEN false
			        ELSE jobs.ai_evaluated
			    END,
			    ai_evaluated_at = CASE
			        WHEN COALESCE(LENGTH(TRIM(jobs.raw_desc)), 0) < 80 AND LENGTH(TRIM(batch_data.description)) >= 80 THEN NULL
			        ELSE jobs.ai_evaluated_at
			    END,
			    search_tsv = setweight(to_tsvector('english', COALESCE(jobs.title, '')), 'A') ||
			                 setweight(to_tsvector('english', COALESCE((SELECT c.name FROM companies c WHERE c.id = jobs.company_id), '') || ' ' || COALESCE(jobs.tags::text, '')), 'B') ||
			                 setweight(to_tsvector('english', COALESCE(jobs.summary, '') || ' ' || COALESCE(jobs.location, '')), 'C') ||
			                 setweight(to_tsvector('english', LEFT(COALESCE(batch_data.description, ''), 50000)), 'D')
			FROM (
				SELECT unnest($1::uuid[]) AS id, unnest($2::text[]) AS description
			) AS batch_data
			WHERE jobs.id = batch_data.id
			RETURNING jobs.id;
		`
		rowsUpdated, execErr := h.DB.Query(ctx, query, ids, descriptions)
		if execErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update descriptions: " + execErr.Error()})
			return
		}
		for rowsUpdated.Next() {
			var updatedID string
			if scanErr := rowsUpdated.Scan(&updatedID); scanErr == nil {
				updatedIDs = append(updatedIDs, updatedID)
			}
		}
		rowsUpdated.Close()

		if len(updatedIDs) > 0 {
			_, _ = h.DB.Exec(ctx, `
				DELETE FROM user_job_matches ujm
				WHERE ujm.job_id = ANY($1::uuid[])
				  AND COALESCE(ujm.user_feedback, '') = ''
				  AND COALESCE(ujm.is_dismissed, false) = false
				  AND NOT EXISTS (
					SELECT 1 FROM applications a
					WHERE a.job_id = ujm.job_id AND a.user_id = ujm.user_id
				  );
			`, updatedIDs)
		}
	}

	var prunedCount int64
	if len(expiredIDs) > 0 {
		var pruneErr error
		prunedCount, pruneErr = pruneExpiredLinkedInJobs(ctx, h.DB, expiredIDs)
		if pruneErr != nil {
			log.Printf("[EnrichJobDescriptions] Failed to prune expired LinkedIn postings: %v", pruneErr)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message":       "Descriptions processed successfully",
		"updated_count": len(updatedIDs),
		"pruned_count":  prunedCount,
	})
}

func pruneExpiredLinkedInJobs(ctx context.Context, db *pgxpool.Pool, expiredIDs []string) (int64, error) {
	if db == nil || len(expiredIDs) == 0 {
		return 0, nil
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}

	if _, tmpErr := tx.Exec(ctx, `
		CREATE TEMP TABLE tmp_expired_li ON COMMIT DROP AS
		SELECT j.id, sha256(convert_to(j.url, 'UTF8')) AS url_hash
		FROM jobs j
		WHERE j.id = ANY($1::uuid[])
		  AND j.source = 'linkedin'
		  AND j.ai_evaluated = false
		  AND LENGTH(COALESCE(j.raw_desc, '')) < 80
		  AND NOT EXISTS (SELECT 1 FROM applications a WHERE a.job_id = j.id)
		  AND NOT EXISTS (SELECT 1 FROM user_job_views v WHERE v.job_id = j.id)
		  AND NOT EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.job_id = j.id)
		  AND NOT EXISTS (SELECT 1 FROM cover_letter_versions clv WHERE clv.job_id = j.id);
	`, expiredIDs); tmpErr != nil {
		_ = tx.Rollback(ctx)
		return 0, tmpErr
	}

	if _, urlErr := tx.Exec(ctx, `
		INSERT INTO seen_job_urls (url_hash)
		SELECT url_hash FROM tmp_expired_li
		ON CONFLICT (url_hash) DO NOTHING;
	`); urlErr != nil {
		_ = tx.Rollback(ctx)
		return 0, urlErr
	}

	cmdTag, delErr := tx.Exec(ctx, `DELETE FROM jobs WHERE id IN (SELECT id FROM tmp_expired_li);`)
	if delErr != nil {
		_ = tx.Rollback(ctx)
		return 0, delErr
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return 0, commitErr
	}
	return cmdTag.RowsAffected(), nil
}

/*
EvaluateLinkedInEnrichmentAlert determines whether missing LinkedIn JD rates after a scraper run warrant an admin alert.
*/
func EvaluateLinkedInEnrichmentAlert(totalLinkedIn int, enrichedLinkedIn int, missingDescLinkedIn int) (bool, string, string) {
	if totalLinkedIn < 5 || missingDescLinkedIn <= 0 {
		return false, "", ""
	}
	totalFailure := enrichedLinkedIn == 0 && totalLinkedIn >= 5
	majorityDegraded := totalLinkedIn >= 10 && missingDescLinkedIn*100 >= totalLinkedIn*50
	if !totalFailure && !majorityDegraded {
		return false, "", ""
	}
	title := "Alert: LinkedIn JD Extraction Failing"
	message := fmt.Sprintf(
		"%d of %d LinkedIn jobs in the latest run have missing descriptions (<80 chars) and will not be AI-evaluated. Check scrape_all.py selectors or proxies.",
		missingDescLinkedIn, totalLinkedIn,
	)
	return true, title, message
}

func (h *IngestHandler) checkLinkedInEnrichmentHealthAndAlert(runID string) {
	if h.DB == nil || strings.TrimSpace(runID) == "" {
		return
	}
	ctx := context.Background()
	var totalLinkedIn, enrichedLinkedIn, missingDescLinkedIn int
	queryErr := h.DB.QueryRow(ctx, `
		SELECT COUNT(*)::int,
		       COUNT(*) FILTER (WHERE LENGTH(COALESCE(raw_desc, '')) >= 80)::int,
		       COUNT(*) FILTER (WHERE LENGTH(COALESCE(raw_desc, '')) < 80)::int
		FROM jobs
		WHERE source = 'linkedin'
		  AND scraped_at >= (SELECT started_at - INTERVAL '2 minutes' FROM scraper_runs WHERE id = $1);
	`, runID).Scan(&totalLinkedIn, &enrichedLinkedIn, &missingDescLinkedIn)
	if queryErr != nil {
		return
	}

	shouldAlert, title, message := EvaluateLinkedInEnrichmentAlert(totalLinkedIn, enrichedLinkedIn, missingDescLinkedIn)
	if !shouldAlert {
		return
	}

	log.Printf("[IngestHandler] %s: %s", title, message)
	h.dispatchAdminAlert(ctx, title, message)
}

func (h *IngestHandler) dispatchAdminAlert(ctx context.Context, title string, message string) {
	if h.DB == nil {
		return
	}
	masterAdminEmail := os.Getenv("MASTER_ADMIN_EMAIL")
	_, _ = h.DB.Exec(ctx, `
		INSERT INTO notifications (user_id, title, message, is_read)
		SELECT id, $1, $2, false
		FROM users
		WHERE is_master_admin = true OR (primary_email = $3 AND $3 != '');
	`, title, message, masterAdminEmail)

	if h.FCMService != nil {
		adminRows, errTokens := h.DB.Query(ctx, `
			SELECT COALESCE(fcm_token, '')
			FROM users
			WHERE (is_master_admin = true OR (primary_email = $1 AND $1 != ''))
			  AND fcm_token IS NOT NULL AND fcm_token != '';
		`, masterAdminEmail)
		if errTokens == nil {
			defer adminRows.Close()
			for adminRows.Next() {
				var deviceToken string
				if scanErr := adminRows.Scan(&deviceToken); scanErr == nil && deviceToken != "" {
					go func(token string) {
						_ = h.FCMService.SendPushNotification(
							context.Background(),
							token,
							title,
							message,
							map[string]string{"type": "admin_alert"},
						)
					}(deviceToken)
				}
			}
		}
	}
}

const (
	defaultScraperLongRunAlertHours         = 6.0
	defaultScraperLongRunCheckIntervalMins  = 5.0
)

/*
ResolveLongRunAlertThreshold returns the configured elapsed duration after which an active scraper run triggers an admin alert.
*/
func ResolveLongRunAlertThreshold() time.Duration {
	rawValue := strings.TrimSpace(os.Getenv("SCRAPER_LONG_RUN_ALERT_HOURS"))
	if rawValue == "" {
		return time.Duration(defaultScraperLongRunAlertHours * float64(time.Hour))
	}
	parsedHours, parseErr := strconv.ParseFloat(rawValue, 64)
	if parseErr != nil || parsedHours <= 0 {
		return time.Duration(defaultScraperLongRunAlertHours * float64(time.Hour))
	}
	return time.Duration(parsedHours * float64(time.Hour))
}

/*
ResolveLongRunAlertInterval returns the polling interval for checking active scraper runs against the long-run alert threshold.
*/
func ResolveLongRunAlertInterval() time.Duration {
	rawValue := strings.TrimSpace(os.Getenv("SCRAPER_LONG_RUN_CHECK_INTERVAL_MINUTES"))
	if rawValue == "" {
		return time.Duration(defaultScraperLongRunCheckIntervalMins * float64(time.Minute))
	}
	parsedMinutes, parseErr := strconv.ParseFloat(rawValue, 64)
	if parseErr != nil || parsedMinutes <= 0 {
		return time.Duration(defaultScraperLongRunCheckIntervalMins * float64(time.Minute))
	}
	return time.Duration(parsedMinutes * float64(time.Minute))
}

/*
EvaluateLongRunningScraperAlert determines whether an active scraper run has exceeded the allowed duration threshold.
*/
func EvaluateLongRunningScraperAlert(runID string, startedAt time.Time, now time.Time, threshold time.Duration, jobsAdded int) (bool, string, string) {
	if threshold <= 0 || strings.TrimSpace(runID) == "" {
		return false, "", ""
	}
	elapsed := now.Sub(startedAt)
	if elapsed < threshold {
		return false, "", ""
	}
	elapsedHours := int(elapsed / time.Hour)
	elapsedMinutes := int((elapsed % time.Hour) / time.Minute)
	thresholdHours := threshold.Hours()
	title := fmt.Sprintf("Alert: Scraper Run Exceeded %.0fh", thresholdHours)
	message := fmt.Sprintf(
		"Scraper run %s has been running for %dh %dm (threshold %.1fh) with %d jobs added so far. Check jobcruiser-scraper.service logs on the OCI VM.",
		runID, elapsedHours, elapsedMinutes, thresholdHours, jobsAdded,
	)
	return true, title, message
}

/*
CheckLongRunningScraperRuns inspects active scraper_runs rows and sends a single admin alert per run exceeding the threshold.
*/
func (h *IngestHandler) CheckLongRunningScraperRuns(ctx context.Context) {
	if h.DB == nil {
		return
	}
	threshold := ResolveLongRunAlertThreshold()
	if threshold <= 0 {
		return
	}
	thresholdSeconds := int64(threshold.Seconds())
	rows, queryErr := h.DB.Query(ctx, `
		SELECT id::text,
		       EXTRACT(EPOCH FROM (CURRENT_TIMESTAMP - started_at))::bigint,
		       COALESCE(jobs_added, 0)
		FROM scraper_runs
		WHERE status = 'running'
		  AND finished_at IS NULL
		  AND long_run_alert_sent_at IS NULL
		  AND started_at <= CURRENT_TIMESTAMP - ($1::bigint * INTERVAL '1 second')
		ORDER BY started_at ASC;
	`, thresholdSeconds)
	if queryErr != nil {
		log.Printf("[IngestHandler] Failed to query long-running scraper runs: %v", queryErr)
		return
	}
	type overdueRun struct {
		runID          string
		elapsedSeconds int64
		jobsAdded      int
	}
	var overdueRuns []overdueRun
	for rows.Next() {
		var candidate overdueRun
		if scanErr := rows.Scan(&candidate.runID, &candidate.elapsedSeconds, &candidate.jobsAdded); scanErr == nil {
			overdueRuns = append(overdueRuns, candidate)
		}
	}
	rows.Close()

	now := time.Now()
	for _, run := range overdueRuns {
		claimTag, updateErr := h.DB.Exec(ctx, `
			UPDATE scraper_runs
			SET long_run_alert_sent_at = CURRENT_TIMESTAMP
			WHERE id = $1::uuid
			  AND long_run_alert_sent_at IS NULL;
		`, run.runID)
		if updateErr != nil || claimTag.RowsAffected() == 0 {
			continue
		}
		elapsedStartedAt := now.Add(-time.Duration(run.elapsedSeconds) * time.Second)
		shouldAlert, title, message := EvaluateLongRunningScraperAlert(run.runID, elapsedStartedAt, now, threshold, run.jobsAdded)
		if shouldAlert {
			log.Printf("[IngestHandler] %s: %s", title, message)
			h.dispatchAdminAlert(ctx, title, message)
		}
	}
}

/*
StartLongRunAlertMonitor runs a background loop checking active scraper runs against SCRAPER_LONG_RUN_ALERT_HOURS.
*/
func (h *IngestHandler) StartLongRunAlertMonitor(ctx context.Context) {
	if h.DB == nil {
		return
	}
	checkInterval := ResolveLongRunAlertInterval()
	go func() {
		h.CheckLongRunningScraperRuns(ctx)
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.CheckLongRunningScraperRuns(ctx)
			}
		}
	}()
}

/*
BuildJobSourceUpsertArgs normalizes, deduplicates, and sorts source counts for bulk job_sources upserts.
*/
func BuildJobSourceUpsertArgs(sourceCounts map[string]int) ([]string, []int64) {
	if len(sourceCounts) == 0 {
		return []string{}, []int64{}
	}
	aggregated := make(map[string]int64, len(sourceCounts))
	for rawSource, count := range sourceCounts {
		normalized := strings.ToLower(strings.TrimSpace(rawSource))
		if normalized == "" || count <= 0 {
			continue
		}
		aggregated[normalized] += int64(count)
	}
	if len(aggregated) == 0 {
		return []string{}, []int64{}
	}

	keys := make([]string, 0, len(aggregated))
	for key := range aggregated {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	counts := make([]int64, len(keys))
	for i, key := range keys {
		counts[i] = aggregated[key]
	}
	return keys, counts
}

func upsertJobSources(ctx context.Context, tx pgx.Tx, sourceCounts map[string]int) error {
	keys, counts := BuildJobSourceUpsertArgs(sourceCounts)
	if len(keys) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT sp_job_sources`); err != nil {
		return err
	}
	query := `
		INSERT INTO job_sources (source, total_jobs, first_seen_at, last_seen_at)
		SELECT s, c, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
		FROM unnest($1::text[], $2::bigint[]) AS batch(s, c)
		ON CONFLICT (source) DO UPDATE SET
			total_jobs = job_sources.total_jobs + EXCLUDED.total_jobs,
			last_seen_at = CURRENT_TIMESTAMP;
	`
	if _, err := tx.Exec(ctx, query, keys, counts); err != nil {
		_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT sp_job_sources`)
		return err
	}
	_, _ = tx.Exec(ctx, `RELEASE SAVEPOINT sp_job_sources`)
	return nil
}
