package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Dhruv1249/Job-cruiser/backend/utils"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

/*
UnmarshalStringJSON parses JSON encoded as a string into the target pointer.
*/
func UnmarshalStringJSON(raw string, target interface{}) error {
	return json.Unmarshal([]byte(raw), target)
}

/*
MatchedJobsHandler serves personalized matched job feeds and job detail queries.
*/
type MatchedJobsHandler struct {
	DB *pgxpool.Pool
}

/*
MatchedJobResponse represents the serialized JSON response shape for a matched job listing.
*/
type MatchedJobResponse struct {
	JobID             string   `json:"job_id"`
	Title             string   `json:"title"`
	Company           string   `json:"company"`
	Location          string   `json:"location"`
	IsRemote          bool     `json:"is_remote"`
	Source            string   `json:"source"`
	URL               string   `json:"url"`
	PostedDate        string   `json:"posted_date"`
	ScrapedAt         string   `json:"scraped_at"`
	Seniority         string   `json:"seniority"`
	Summary           string   `json:"summary"`
	RawDescription    string   `json:"raw_description"`
	MatchScore        int      `json:"match_score"`
	MatchReasoning    string   `json:"match_reasoning"`
	TechStack         []string `json:"tech_stack"`
	IsMatched         bool     `json:"is_matched"`
	SalaryMin         *int     `json:"salary_min"`
	SalaryMax         *int     `json:"salary_max"`
	Currency          string   `json:"currency"`
	SalaryPeriod      *string  `json:"salary_period"`
	EmploymentType    *string  `json:"employment_type"`
	JobType           *string  `json:"job_type"`
	IsViewed          bool     `json:"is_viewed"`
	ApplicationStatus string   `json:"application_status"`
	ViewedAt          *string  `json:"viewed_at"`
	IsNew             bool     `json:"is_new"`
	HasTailoredDocs   bool     `json:"has_tailored_docs"`
	AIModel           string   `json:"ai_model"`
}

/*
MatchedJobsQueryOptions captures all filtering, search, pagination, and projection parameters for BuildMatchedJobsSQL.
*/
type MatchedJobsQueryOptions struct {
	UserID             interface{}
	MinScore           int
	MaxScore           int
	HoursFilter        int
	DaysFilter         int
	MatchScope         string
	RemoteOnly         bool
	ViewedOnly         bool
	UnviewedOnly       bool
	SortBy             string
	ApplicationStatus  string
	SourceParam        string
	SearchQuery        string
	IncludeDescription bool
	Limit              int
	Offset             int
}

/*
BuildMatchedJobsSQL builds a deferred-join PostgreSQL query combining active filters with weighted full-text and trigram search.
*/
func BuildMatchedJobsSQL(opts MatchedJobsQueryOptions) (string, []interface{}) {
	var conditions []string
	var args []interface{}
	args = append(args, opts.UserID)

	if opts.HoursFilter > 0 {
		conditions = append(conditions, fmt.Sprintf("j.scraped_at >= NOW() - INTERVAL '%d hours'", opts.HoursFilter))
	} else if opts.DaysFilter > 0 {
		conditions = append(conditions, fmt.Sprintf("j.scraped_at >= NOW() - INTERVAL '%d days'", opts.DaysFilter))
	}
	conditions = append(conditions, "COALESCE(ujm.is_dismissed, false) = false")

	if opts.UnviewedOnly {
		conditions = append(conditions, "ujv.viewed_at IS NULL")
	} else if opts.ViewedOnly {
		conditions = append(conditions, "ujv.viewed_at IS NOT NULL")
	}

	if opts.MatchScope == "matched_only" {
		conditions = append(conditions, "(COALESCE(ujm.is_ai_matched, false) = true OR COALESCE(ujm.match_score, 0) > 0)")
	} else if opts.MatchScope == "unmatched_only" {
		conditions = append(conditions, "(ujm.match_score IS NULL OR ujm.match_score = 0)")
	}

	if opts.MinScore > 0 {
		args = append(args, opts.MinScore)
		conditions = append(conditions, fmt.Sprintf("COALESCE(ujm.match_score, 0) >= $%d", len(args)))
	}

	if opts.MaxScore < 100 {
		args = append(args, opts.MaxScore)
		conditions = append(conditions, fmt.Sprintf("COALESCE(ujm.match_score, 0) <= $%d", len(args)))
	}

	if opts.RemoteOnly {
		conditions = append(conditions, "j.is_remote = true")
	}

	if opts.ApplicationStatus == "unapplied" {
		conditions = append(conditions, "(app.status IS NULL OR app.status = 'unapplied')")
	} else if opts.ApplicationStatus != "" && opts.ApplicationStatus != "all" {
		args = append(args, opts.ApplicationStatus)
		conditions = append(conditions, fmt.Sprintf("app.status = $%d", len(args)))
	}

	sourceParam := strings.TrimSpace(opts.SourceParam)
	if sourceParam != "all" && sourceParam != "" {
		sourceTokens := strings.Split(sourceParam, ",")
		var sourceConditions []string
		for _, token := range sourceTokens {
			cleanedSource := strings.ToLower(strings.TrimSpace(token))
			if cleanedSource != "" {
				args = append(args, cleanedSource)
				sourceConditions = append(sourceConditions, fmt.Sprintf("LOWER(j.source) = $%d", len(args)))
			}
		}
		if len(sourceConditions) > 0 {
			conditions = append(conditions, "("+strings.Join(sourceConditions, " OR ")+")")
		}
	}

	ctePrefix := ""
	fromClause := "FROM jobs j"
	searchRankExpr := "0::float8"
	trimmedSearch := strings.TrimSpace(opts.SearchQuery)
	if trimmedSearch != "" {
		tsQuery := utils.BuildSearchTSQuery(trimmedSearch)
		var unionBranches []string

		if tsQuery != "" {
			args = append(args, tsQuery)
			tsIdx := len(args)
			unionBranches = append(unionBranches, fmt.Sprintf("SELECT j_s.id FROM jobs j_s WHERE j_s.search_tsv @@ to_tsquery('english', $%d)", tsIdx))
		}

		if len([]rune(trimmedSearch)) >= 3 {
			args = append(args, "%"+trimmedSearch+"%")
			likeIdx := len(args)
			unionBranches = append(
				unionBranches,
				fmt.Sprintf("SELECT j_t.id FROM jobs j_t WHERE j_t.title ILIKE $%d", likeIdx),
				fmt.Sprintf("SELECT j_c.id FROM jobs j_c JOIN companies c_s ON c_s.id = j_c.company_id WHERE c_s.name ILIKE $%d", likeIdx),
			)
			searchRankExpr = fmt.Sprintf("CASE WHEN j.title ILIKE $%d THEN 30.0 WHEN COALESCE(j.summary, '') ILIKE $%d THEN 10.0 ELSE 0.0 END::float8", likeIdx, likeIdx)
		} else if tsQuery != "" {
			args = append(args, tsQuery)
			shortTSIdx := len(args)
			searchRankExpr = fmt.Sprintf("CASE WHEN to_tsvector('english', COALESCE(j.title, '')) @@ to_tsquery('english', $%d) THEN 30.0 ELSE 0.0 END::float8", shortTSIdx)
		}

		if len(unionBranches) > 0 {
			ctePrefix = fmt.Sprintf("matched_search_ids AS (\n\t\t\t%s\n\t\t),\n\t\t", strings.Join(unionBranches, "\n\t\t\tUNION\n\t\t\t"))
			fromClause = "FROM matched_search_ids msi\n\t\t\tJOIN jobs j ON j.id = msi.id"
		}
	}
	searchRankSelect := searchRankExpr + " AS search_rank"

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	args = append(args, opts.Limit)
	limitParamIndex := fmt.Sprintf("$%d", len(args))
	args = append(args, opts.Offset)
	offsetParamIndex := fmt.Sprintf("$%d", len(args))

	var innerOrderBy string
	var outerOrderBy string
	if opts.ViewedOnly {
		innerOrderBy = "ORDER BY ujv.viewed_at DESC"
		outerOrderBy = "ORDER BY pj.viewed_at_raw DESC"
	} else {
		switch opts.SortBy {
		case "date_desc":
			innerOrderBy = "ORDER BY j.scraped_at DESC"
			outerOrderBy = "ORDER BY pj.scraped_at_raw DESC"
		case "date_asc":
			innerOrderBy = "ORDER BY j.scraped_at ASC"
			outerOrderBy = "ORDER BY pj.scraped_at_raw ASC"
		case "salary_desc":
			innerOrderBy = "ORDER BY COALESCE(j.salary_max, j.salary_min, 0) DESC, j.scraped_at DESC"
			outerOrderBy = "ORDER BY COALESCE(j.salary_max, j.salary_min, 0) DESC, pj.scraped_at_raw DESC"
		case "relevance":
			innerOrderBy = fmt.Sprintf("ORDER BY (%s) DESC, COALESCE(ujm.match_score, 0) DESC, j.scraped_at DESC", searchRankExpr)
			outerOrderBy = "ORDER BY pj.search_rank DESC, pj.match_score DESC, pj.scraped_at_raw DESC"
		default:
			if trimmedSearch != "" {
				innerOrderBy = fmt.Sprintf("ORDER BY ((%s) + COALESCE(ujm.match_score, 0)) DESC, CASE WHEN ujv.viewed_at IS NULL THEN 0 ELSE 1 END ASC, j.scraped_at DESC", searchRankExpr)
				outerOrderBy = "ORDER BY (pj.search_rank + pj.match_score) DESC, CASE WHEN pj.is_viewed THEN 1 ELSE 0 END ASC, pj.scraped_at_raw DESC"
			} else {
				innerOrderBy = "ORDER BY COALESCE(ujm.match_score, 0) DESC, CASE WHEN ujv.viewed_at IS NULL THEN 0 ELSE 1 END ASC, j.scraped_at DESC"
				outerOrderBy = "ORDER BY pj.match_score DESC, CASE WHEN pj.is_viewed THEN 1 ELSE 0 END ASC, pj.scraped_at_raw DESC"
			}
		}
	}

	rawDescSelection := "'' AS raw_description"
	if opts.IncludeDescription {
		rawDescSelection = "COALESCE(j.raw_desc, '') AS raw_description"
	}

	query := fmt.Sprintf(`
		WITH %spaged_jobs AS (
			SELECT
				j.id AS job_id,
				j.scraped_at AS scraped_at_raw,
				COALESCE(ujm.match_score, 0) AS match_score,
				COALESCE(ujm.is_ai_matched, false) AS is_matched,
				(ujv.viewed_at IS NOT NULL) AS is_viewed,
				ujv.viewed_at AS viewed_at_raw,
				COALESCE(app.status, 'unapplied') AS application_status,
				%s
			%s
			LEFT JOIN user_job_matches ujm ON ujm.job_id = j.id AND ujm.user_id = $1
			LEFT JOIN user_job_views ujv ON ujv.user_id = $1 AND ujv.job_id = j.id
			LEFT JOIN applications app ON app.user_id = $1 AND app.job_id = j.id
			%s
			%s
			LIMIT %s OFFSET %s
		)
		SELECT
			j.id,
			j.title,
			COALESCE(comp.name, ''),
			COALESCE(j.location, ''),
			j.is_remote,
			COALESCE(j.source, ''),
			j.url,
			COALESCE(j.posted_date, ''),
			COALESCE(pj.scraped_at_raw::text, ''),
			COALESCE(ujm.seniority, ''),
			COALESCE(j.summary, ''),
			%s,
			pj.match_score,
			COALESCE(ujm.match_reasoning, ''),
			COALESCE(ujm.tech_stack::text, '[]'),
			pj.is_matched,
			j.salary_min,
			j.salary_max,
			COALESCE(j.currency, 'USD'),
			j.salary_period,
			COALESCE(j.employment_type, j.job_type),
			j.job_type,
			pj.is_viewed,
			pj.application_status,
			pj.viewed_at_raw::text AS viewed_at,
			(pj.scraped_at_raw >= NOW() - INTERVAL '24 hours' AND NOT pj.is_viewed) AS is_new,
			(EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.user_id = $1 AND rv.job_id = j.id AND rv.status != 'failed') OR EXISTS (SELECT 1 FROM cover_letter_versions clv WHERE clv.user_id = $1 AND clv.job_id = j.id AND clv.status != 'failed')) AS has_tailored_docs,
			COALESCE(ujm.ai_model, '') AS ai_model
		FROM paged_jobs pj
		JOIN jobs j ON j.id = pj.job_id
		LEFT JOIN user_job_matches ujm ON ujm.job_id = j.id AND ujm.user_id = $1
		LEFT JOIN companies comp ON j.company_id = comp.id
		%s;
	`, ctePrefix, searchRankSelect, fromClause, whereClause, innerOrderBy, limitParamIndex, offsetParamIndex, rawDescSelection, outerOrderBy)

	return query, args
}

/*
GetMatchedJobs returns jobs evaluated for the authenticated user within the retention window.
Supports dynamic filtering by min_score, max_score, days, match_scope, remote_only, viewed status, search, and sort_by.
*/
func (h *MatchedJobsHandler) GetMatchedJobs(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	minScoreParam := c.DefaultQuery("min_score", "0")
	minScore, minScoreErr := strconv.Atoi(minScoreParam)
	if minScoreErr != nil || minScore < 0 || minScore > 100 {
		minScore = 0
	}

	maxScoreParam := c.DefaultQuery("max_score", "100")
	maxScore, maxScoreErr := strconv.Atoi(maxScoreParam)
	if maxScoreErr != nil || maxScore < 0 || maxScore > 100 {
		maxScore = 100
	}

	hoursParam := c.DefaultQuery("hours", "0")
	hoursFilter, hoursErr := strconv.Atoi(hoursParam)
	if hoursErr != nil || hoursFilter < 0 {
		hoursFilter = 0
	}

	daysParam := c.DefaultQuery("days", "0")
	daysFilter, daysErr := strconv.Atoi(daysParam)
	if daysErr != nil || daysFilter < 0 {
		daysFilter = 0
	}

	limitParam := c.DefaultQuery("limit", "50")
	limit, limitErr := strconv.Atoi(limitParam)
	if limitErr != nil || limit <= 0 || limit > 200 {
		limit = 50
	}

	offsetParam := c.DefaultQuery("offset", "0")
	offset, offsetErr := strconv.Atoi(offsetParam)
	if offsetErr != nil || offset < 0 {
		offset = 0
	}

	includeDescription := c.DefaultQuery("include_description", "true") != "false"

	query, args := BuildMatchedJobsSQL(MatchedJobsQueryOptions{
		UserID:             userID,
		MinScore:           minScore,
		MaxScore:           maxScore,
		HoursFilter:        hoursFilter,
		DaysFilter:         daysFilter,
		MatchScope:         c.DefaultQuery("match_scope", "all"),
		RemoteOnly:         c.DefaultQuery("remote_only", "false") == "true",
		ViewedOnly:         c.DefaultQuery("viewed_only", "false") == "true",
		UnviewedOnly:       c.DefaultQuery("unviewed_only", "false") == "true",
		SortBy:             c.DefaultQuery("sort_by", "score_desc"),
		ApplicationStatus:  c.DefaultQuery("application_status", "all"),
		SourceParam:        c.DefaultQuery("source", "all"),
		SearchQuery:        strings.TrimSpace(c.DefaultQuery("search", "")),
		IncludeDescription: includeDescription,
		Limit:              limit,
		Offset:             offset,
	})

	rows, err := h.DB.Query(context.Background(), query, args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to query matched jobs: " + err.Error()})
		return
	}
	defer rows.Close()

	var matchedJobs []MatchedJobResponse
	for rows.Next() {
		var job MatchedJobResponse
		var techStackRaw string
		if err := rows.Scan(
			&job.JobID,
			&job.Title,
			&job.Company,
			&job.Location,
			&job.IsRemote,
			&job.Source,
			&job.URL,
			&job.PostedDate,
			&job.ScrapedAt,
			&job.Seniority,
			&job.Summary,
			&job.RawDescription,
			&job.MatchScore,
			&job.MatchReasoning,
			&techStackRaw,
			&job.IsMatched,
			&job.SalaryMin,
			&job.SalaryMax,
			&job.Currency,
			&job.SalaryPeriod,
			&job.EmploymentType,
			&job.JobType,
			&job.IsViewed,
			&job.ApplicationStatus,
			&job.ViewedAt,
			&job.IsNew,
			&job.HasTailoredDocs,
			&job.AIModel,
		); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to scan matched job row: " + err.Error()})
			return
		}

		if err := UnmarshalStringJSON(techStackRaw, &job.TechStack); err != nil {
			job.TechStack = []string{}
		}

		if job.SalaryMin == nil && job.SalaryMax == nil {
			salMin, salMax := utils.ExtractSalaryFromText(job.RawDescription)
			if salMin != nil && salMax != nil {
				job.SalaryMin = salMin
				job.SalaryMax = salMax
			}
		}

		matchedJobs = append(matchedJobs, job)
	}

	if matchedJobs == nil {
		matchedJobs = []MatchedJobResponse{}
	}

	c.JSON(http.StatusOK, gin.H{
		"jobs":  matchedJobs,
		"count": len(matchedJobs),
	})
}

/*
GetMatchStatus checks whether AI matching evaluations are pending or active for recent jobs.
*/
func (h *MatchedJobsHandler) GetMatchStatus(c *gin.Context) {
	if h.DB == nil {
		c.JSON(http.StatusOK, gin.H{
			"is_evaluating": false,
			"pending_count": 0,
		})
		return
	}

	var count int
	query := `
		SELECT COUNT(*) 
		FROM jobs 
		WHERE ai_evaluated = false 
		  AND scraped_at >= NOW() - INTERVAL '14 days';
	`
	queryError := h.DB.QueryRow(c.Request.Context(), query).Scan(&count)

	if queryError != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"is_evaluating": false,
			"pending_count": 0,
			"error":         "Failed to query match engine status",
		})
		return
	}

	isEvaluating := count > 0
	c.JSON(http.StatusOK, gin.H{
		"is_evaluating": isEvaluating,
		"pending_count": count,
	})
}

/*
GetMatchedJobByID retrieves full details and match metadata for a single specific job.
*/
func (h *MatchedJobsHandler) GetMatchedJobByID(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}
	jobID := c.Param("id")

	query := `
		SELECT
			j.id,
			j.title,
			COALESCE(comp.name, ''),
			COALESCE(j.location, ''),
			j.is_remote,
			COALESCE(j.source, ''),
			j.url,
			COALESCE(j.posted_date, ''),
			COALESCE(j.scraped_at::text, ''),
			COALESCE(ujm.seniority, ''),
			COALESCE(j.summary, ''),
			COALESCE(j.raw_desc, ''),
			COALESCE(ujm.match_score, 0) AS match_score,
			COALESCE(ujm.match_reasoning, ''),
			COALESCE(ujm.tech_stack::text, '[]'),
			COALESCE(ujm.is_ai_matched, false) AS is_matched,
			j.salary_min,
			j.salary_max,
			COALESCE(j.currency, 'USD'),
			j.salary_period,
			COALESCE(j.employment_type, j.job_type),
			j.job_type,
			(ujv.viewed_at IS NOT NULL) AS is_viewed,
			COALESCE(app.status, 'unapplied') AS application_status,
			ujv.viewed_at::text AS viewed_at,
			(j.scraped_at >= NOW() - INTERVAL '24 hours' AND ujv.viewed_at IS NULL) AS is_new,
			(EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.user_id = $1 AND rv.job_id = j.id AND rv.status != 'failed') OR EXISTS (SELECT 1 FROM cover_letter_versions clv WHERE clv.user_id = $1 AND clv.job_id = j.id AND clv.status != 'failed')) AS has_tailored_docs,
			COALESCE(ujm.ai_model, '') AS ai_model
		FROM jobs j
		LEFT JOIN user_job_matches ujm ON ujm.job_id = j.id AND ujm.user_id = $1
		LEFT JOIN companies comp ON j.company_id = comp.id
		LEFT JOIN user_job_views ujv ON ujv.user_id = $1 AND ujv.job_id = j.id
		LEFT JOIN applications app ON app.user_id = $1 AND app.job_id = j.id
		WHERE j.id = $2
		LIMIT 1;
	`

	var job MatchedJobResponse
	var techStackRaw string
	err := h.DB.QueryRow(c.Request.Context(), query, userID, jobID).Scan(
		&job.JobID,
		&job.Title,
		&job.Company,
		&job.Location,
		&job.IsRemote,
		&job.Source,
		&job.URL,
		&job.PostedDate,
		&job.ScrapedAt,
		&job.Seniority,
		&job.Summary,
		&job.RawDescription,
		&job.MatchScore,
		&job.MatchReasoning,
		&techStackRaw,
		&job.IsMatched,
		&job.SalaryMin,
		&job.SalaryMax,
		&job.Currency,
		&job.SalaryPeriod,
		&job.EmploymentType,
		&job.JobType,
		&job.IsViewed,
		&job.ApplicationStatus,
		&job.ViewedAt,
		&job.IsNew,
		&job.HasTailoredDocs,
		&job.AIModel,
	)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	if techStackRaw != "" {
		_ = UnmarshalStringJSON(techStackRaw, &job.TechStack)
	}
	if job.TechStack == nil {
		job.TechStack = []string{}
	}

	c.JSON(http.StatusOK, gin.H{"data": job})
}
