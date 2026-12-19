package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dhruv1249/Job-cruiser/backend/models"
	"github.com/Dhruv1249/Job-cruiser/backend/utils"
)

/*
JobSourceOption represents a distinct job board or ATS source available for filtering.
*/
type JobSourceOption struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	TotalJobs int64  `json:"total_jobs"`
}

/*
JobHandler serves endpoints for raw jobs, master keywords, job sources, and user job actions.
*/
type JobHandler struct {
	DB           *pgxpool.Pool
	FetchSources func(ctx context.Context) ([]JobSourceOption, error)
}

var knownJobSourceLabels = map[string]string{
	"linkedin":        "LinkedIn",
	"indeed":          "Indeed",
	"oracle_cloud":    "Oracle Cloud HCM",
	"google_careers":  "Google Careers",
	"amazon":          "Amazon",
	"microsoft":       "Microsoft",
	"greenhouse":      "Greenhouse",
	"lever":           "Lever",
	"ashby":           "Ashby",
	"workable":        "Workable",
	"rippling":        "Rippling",
	"breezy":          "BreezyHR",
	"workday":         "Workday",
	"icims":           "iCIMS",
	"successfactors":  "SAP SuccessFactors",
	"smartrecruiters": "SmartRecruiters",
	"dice":            "Dice",
	"hn_hiring":       "Hacker News",
	"remoteok":        "RemoteOK",
	"weworkremotely":  "WeWorkRemotely",
	"yc_startup":      "YC Startups",
	"themuse":         "The Muse",
	"himalayas":       "Himalayas",
	"remotive":        "Remotive",
	"arbeitnow":       "Arbeitnow",
	"jobicy":          "Jobicy",
	"working_nomads":  "Working Nomads",
	"jobspresso":      "Jobspresso",
	"direct_careers":  "Direct Careers",
	"unknown":         "Unknown",
}

/*
FormatJobSourceLabel converts a raw job source identifier into a user-friendly display label.
*/
func FormatJobSourceLabel(rawSource string) string {
	normalized := strings.ToLower(strings.TrimSpace(rawSource))
	if normalized == "" {
		return "Unknown"
	}
	if label, ok := knownJobSourceLabels[normalized]; ok {
		return label
	}
	spaced := strings.ReplaceAll(strings.ReplaceAll(normalized, "_", " "), "-", " ")
	words := strings.Fields(spaced)
	for i, word := range words {
		if len(word) == 0 {
			continue
		}
		words[i] = strings.ToUpper(word[:1]) + strings.ToLower(word[1:])
	}
	if len(words) == 0 {
		return "Unknown"
	}
	return strings.Join(words, " ")
}

/*
GetJobSources returns all known job sources from the incremental job_sources summary table.
*/
func (h *JobHandler) GetJobSources(c *gin.Context) {
	ctx := c.Request.Context()
	var rawSources []JobSourceOption
	var err error

	if h.FetchSources != nil {
		rawSources, err = h.FetchSources(ctx)
	} else if h.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database connection unavailable"})
		return
	} else {
		rows, queryErr := h.DB.Query(
			ctx,
			`SELECT source, total_jobs FROM job_sources ORDER BY total_jobs DESC, source ASC;`,
		)
		if queryErr != nil {
			err = queryErr
		} else {
			defer rows.Close()
			for rows.Next() {
				var item JobSourceOption
				if scanErr := rows.Scan(&item.Key, &item.TotalJobs); scanErr == nil {
					rawSources = append(rawSources, item)
				}
			}
			if rowsErr := rows.Err(); rowsErr != nil {
				err = rowsErr
			}
		}
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch job sources"})
		return
	}

	seen := make(map[string]bool, len(rawSources))
	sources := make([]JobSourceOption, 0, len(rawSources))
	for _, item := range rawSources {
		key := strings.ToLower(strings.TrimSpace(item.Key))
		if key == "" || key == "all" || seen[key] {
			continue
		}
		seen[key] = true
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = FormatJobSourceLabel(key)
		}
		sources = append(sources, JobSourceOption{
			Key:       key,
			Label:     label,
			TotalJobs: item.TotalJobs,
		})
	}

	c.JSON(http.StatusOK, gin.H{"sources": sources})
}

/*
GetJobs fetches scraped jobs from the database supporting pagination, search query, and source filtering.
*/
func (h *JobHandler) GetJobs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	searchQuery := strings.TrimSpace(c.DefaultQuery("search", ""))
	sourceParam := strings.TrimSpace(c.DefaultQuery("source", "all"))

	if limit > 100 {
		limit = 100
	}
	if page < 1 {
		page = 1
	}

	offset := (page - 1) * limit

	var conditions []string
	var queryArguments []interface{}

	conditions = append(conditions, "j.scraped_at >= NOW() - INTERVAL '14 days'")

	if sourceParam != "all" && sourceParam != "" {
		sourceTokens := strings.Split(sourceParam, ",")
		var sourceClauses []string
		for _, token := range sourceTokens {
			cleanedSource := strings.ToLower(strings.TrimSpace(token))
			if cleanedSource != "" {
				queryArguments = append(queryArguments, cleanedSource)
				sourceClauses = append(sourceClauses, fmt.Sprintf("LOWER(j.source) = $%d", len(queryArguments)))
			}
		}
		if len(sourceClauses) > 0 {
			conditions = append(conditions, "("+strings.Join(sourceClauses, " OR ")+")")
		}
	}

	ctePrefix := ""
	fromClause := "FROM jobs j"
	if searchQuery != "" {
		tsQuery := utils.BuildSearchTSQuery(searchQuery)
		var unionBranches []string
		if tsQuery != "" {
			queryArguments = append(queryArguments, tsQuery)
			tsIndex := len(queryArguments)
			unionBranches = append(unionBranches, fmt.Sprintf("SELECT j_s.id FROM jobs j_s WHERE j_s.search_tsv @@ to_tsquery('english', $%d)", tsIndex))
		}
		if len([]rune(searchQuery)) >= 3 {
			queryArguments = append(queryArguments, "%"+searchQuery+"%")
			likeIndex := len(queryArguments)
			unionBranches = append(
				unionBranches,
				fmt.Sprintf("SELECT j_t.id FROM jobs j_t WHERE j_t.title ILIKE $%d", likeIndex),
				fmt.Sprintf("SELECT j_c.id FROM jobs j_c JOIN companies c_s ON c_s.id = j_c.company_id WHERE c_s.name ILIKE $%d", likeIndex),
			)
		}
		if len(unionBranches) > 0 {
			ctePrefix = fmt.Sprintf("matched_search_ids AS (\n\t\t\t%s\n\t\t),\n\t\t", strings.Join(unionBranches, "\n\t\t\tUNION\n\t\t\t"))
			fromClause = "FROM matched_search_ids msi\n\t\tJOIN jobs j ON j.id = msi.id"
		}
	}

	whereClause := "WHERE " + strings.Join(conditions, " AND ")

	queryArguments = append(queryArguments, limit)
	limitIndex := len(queryArguments)
	queryArguments = append(queryArguments, offset)
	offsetIndex := len(queryArguments)

	query := fmt.Sprintf(`
		WITH %spaged_jobs AS (
			SELECT j.id AS job_id, j.scraped_at AS scraped_at_raw
			%s
			%s
			ORDER BY j.scraped_at DESC
			LIMIT $%d OFFSET $%d
		)
		SELECT j.id, j.company_id, COALESCE(comp.name, ''), j.title, j.location, j.salary_min, j.salary_max, j.currency,
		       j.salary_period, COALESCE(j.employment_type, j.job_type),
		       j.experience_required, j.job_type, j.is_easy_apply, j.is_remote, j.source,
		       j.url, j.posted_date, j.tags, COALESCE(j.summary, ''), COALESCE(j.raw_desc, ''), j.scraped_at
		FROM paged_jobs pj
		JOIN jobs j ON j.id = pj.job_id
		LEFT JOIN companies comp ON j.company_id = comp.id
		ORDER BY pj.scraped_at_raw DESC;
	`, ctePrefix, fromClause, whereClause, limitIndex, offsetIndex)

	rows, err := h.DB.Query(context.Background(), query, queryArguments...)

	if err != nil {
		log.Printf("DATABASE ERROR IN GETJOBS: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch jobs"})
		return
	}
	defer rows.Close()

	var jobs []models.Job
	for rows.Next() {
		var j models.Job
		err := rows.Scan(
			&j.ID, &j.CompanyID, &j.Company, &j.Title, &j.Location, &j.SalaryMin, &j.SalaryMax, &j.Currency,
			&j.SalaryPeriod, &j.EmploymentType,
			&j.ExperienceRequired, &j.JobType, &j.IsEasyApply, &j.IsRemote, &j.Source,
			&j.URL, &j.PostedDate, &j.Tags, &j.Summary, &j.RawDescription, &j.ScrapedAt,
		)
		if err != nil {
			log.Printf("Row scan error: %v", err)
			continue
		}
		jobs = append(jobs, j)
	}

	if jobs == nil {
		jobs = []models.Job{}
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  jobs,
		"page":  page,
		"limit": limit,
	})
}

/*
GetMasterKeywords returns all approved master keywords for scraping and search matching.
*/
func (h *JobHandler) GetMasterKeywords(c *gin.Context) {
	query := `SELECT keyword FROM master_keywords ORDER BY keyword ASC;`
	rows, err := h.DB.Query(c.Request.Context(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch master keywords"})
		return
	}
	defer rows.Close()

	var keywords []string
	for rows.Next() {
		var kw string
		if err := rows.Scan(&kw); err == nil {
			keywords = append(keywords, kw)
		}
	}
	if keywords == nil {
		keywords = []string{}
	}

	c.JSON(http.StatusOK, gin.H{"data": keywords})
}

/*
MarkJobViewed records that the authenticated user viewed a specific job detail page.
*/
func (h *JobHandler) MarkJobViewed(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	jobID := c.Param("id")
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Job ID required"})
		return
	}

	query := `
		INSERT INTO user_job_views (user_id, job_id, viewed_at)
		VALUES ($1, $2, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, job_id) DO NOTHING;
	`
	_, err := h.DB.Exec(context.Background(), query, userID, jobID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record job view"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Job marked as viewed", "job_id": jobID})
}

/*
DismissJob hides a single job from the user's feed while preserving it in the database.
*/
func (h *JobHandler) DismissJob(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	jobID := c.Param("id")
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Job ID required"})
		return
	}

	query := `
		INSERT INTO user_job_matches (user_id, job_id, is_dismissed)
		VALUES ($1, $2, true)
		ON CONFLICT (user_id, job_id)
		DO UPDATE SET is_dismissed = true;
	`
	_, err := h.DB.Exec(c.Request.Context(), query, userID, jobID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to dismiss job"})
		return
	}

	_, _ = h.DB.Exec(c.Request.Context(), "DELETE FROM applications WHERE user_id = $1 AND job_id = $2;", userID, jobID)

	c.JSON(http.StatusOK, gin.H{"message": "Job dismissed successfully", "job_id": jobID})
}

/*
UndismissJob restores a previously dismissed job to the user's feed.
*/
func (h *JobHandler) UndismissJob(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	jobID := c.Param("id")
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Job ID required"})
		return
	}

	query := `
		UPDATE user_job_matches
		SET is_dismissed = false
		WHERE user_id = $1 AND job_id = $2;
	`
	_, err := h.DB.Exec(c.Request.Context(), query, userID, jobID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to restore job"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Job restored successfully", "job_id": jobID})
}

type matchFeedbackRequest struct {
	Feedback string   `json:"feedback"`
	Reason   string   `json:"reason"`
	Tags     []string `json:"tags"`
}

/*
SubmitMatchFeedback records explicit positive ('good') or negative ('bad') AI match quality feedback and dimension tags for calibration.
*/
func (h *JobHandler) SubmitMatchFeedback(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	jobID := strings.TrimSpace(c.Param("id"))
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Job ID required"})
		return
	}

	var req matchFeedbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid feedback payload"})
		return
	}

	normalized := strings.ToLower(strings.TrimSpace(req.Feedback))
	if normalized == "clear" || normalized == "none" {
		normalized = ""
	}
	if normalized != "" && normalized != "good" && normalized != "bad" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Feedback must be 'good', 'bad', or 'clear'"})
		return
	}

	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 500 {
		reason = reason[:500]
	}
	if normalized != "bad" {
		reason = ""
	}

	allowedTags := map[string]bool{
		"location":        true,
		"yoe":             true,
		"salary":          true,
		"employment_type": true,
		"role_domain":     true,
		"stack":           true,
		"other":           true,
	}
	cleanTags := make([]string, 0, len(req.Tags))
	seenTags := make(map[string]bool, len(req.Tags))
	if normalized == "bad" {
		for _, rawTag := range req.Tags {
			t := strings.ToLower(strings.TrimSpace(rawTag))
			if allowedTags[t] && !seenTags[t] {
				seenTags[t] = true
				cleanTags = append(cleanTags, t)
			}
		}
	}
	tagsJSONBytes, _ := json.Marshal(cleanTags)

	query := `
		INSERT INTO user_job_matches (user_id, job_id, user_feedback, feedback_reason, feedback_tags, feedback_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, job_id)
		DO UPDATE SET
			user_feedback = EXCLUDED.user_feedback,
			feedback_reason = EXCLUDED.feedback_reason,
			feedback_tags = EXCLUDED.feedback_tags,
			feedback_at = CURRENT_TIMESTAMP;
	`
	if _, err := h.DB.Exec(c.Request.Context(), query, userID, jobID, normalized, reason, string(tagsJSONBytes)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save match feedback"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":         "Match feedback recorded",
		"job_id":          jobID,
		"user_feedback":   normalized,
		"feedback_reason": reason,
		"feedback_tags":   cleanTags,
	})
}
