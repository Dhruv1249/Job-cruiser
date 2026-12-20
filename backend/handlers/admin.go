package handlers

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
	"github.com/Dhruv1249/Job-cruiser/backend/utils"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

/*
AdminHandler provides handlers for Master Admin control and caches scraper telemetry.
*/
type AdminHandler struct {
	DB              *pgxpool.Pool
	MatchService    services.BatchMatchEvaluator
	statsMu         sync.RWMutex
	statsCache      gin.H
	statsCachedAt   time.Time
	statsRefreshing bool
}

/*
SourceVolumeAggregate represents per-source job counts across active or archived intervals.
*/
type SourceVolumeAggregate struct {
	Source      string
	TotalJobs   int
	JobsLast24h int
	JobsLast7d  int
	RemoteJobs  int
	OnsiteJobs  int
}

type sourceQualityAggregate struct {
	Source         string
	EvaluatedCount int
	EliteMatches   int
	GoodMatches    int
	LowMatches     int
	ScoreSum       int64
}

/*
LinkedInEnrichmentHealth summarizes recent LinkedIn job description extraction coverage and pipeline health.
*/
type LinkedInEnrichmentHealth struct {
	Status         string  `json:"status"`
	Total24h       int     `json:"total_24h"`
	Enriched24h    int     `json:"enriched_24h"`
	MissingDesc24h int     `json:"missing_desc_24h"`
	CoveragePct24h float64 `json:"coverage_pct_24h"`
	Total7d        int     `json:"total_7d"`
	MissingDesc7d  int     `json:"missing_desc_7d"`
}

/*
EvaluateLinkedInEnrichmentHealth classifies 24-hour LinkedIn JD extraction coverage into idle, healthy, degraded, or failing.
*/
func EvaluateLinkedInEnrichmentHealth(total24h, enriched24h, missing24h, total7d, missing7d int) LinkedInEnrichmentHealth {
	coveragePct := 100.0
	status := "idle"
	if total24h > 0 {
		coveragePct = math.Round((float64(enriched24h)/float64(total24h))*1000) / 10
		status = "healthy"
		if total24h >= 5 && (enriched24h == 0 || coveragePct < 50.0) {
			status = "failing"
		} else if total24h >= 5 && coveragePct < 80.0 {
			status = "degraded"
		}
	}
	return LinkedInEnrichmentHealth{
		Status:         status,
		Total24h:       total24h,
		Enriched24h:    enriched24h,
		MissingDesc24h: missing24h,
		CoveragePct24h: coveragePct,
		Total7d:        total7d,
		MissingDesc7d:  missing7d,
	}
}

type archivedGlobalStats struct {
	TotalJobs     int
	RemoteJobs    int
	EvaluatedJobs int
	Tier90To100   int
	Tier80To89    int
	Tier60To79    int
	TierBelow60   int
	ScoreSum      int64
}

const (
	scraperStatsCacheTTL       = 60 * time.Second
	scraperStatsRefreshCadence = 5 * time.Minute
	scraperStatsCacheKey       = "scraper_stats"
)

/*
InvalidateScraperStatsCache clears the in-memory and persistent telemetry snapshot cache.
*/
func (h *AdminHandler) InvalidateScraperStatsCache() {
	h.statsMu.Lock()
	h.statsCache = nil
	h.statsCachedAt = time.Time{}
	h.statsMu.Unlock()
	if h.DB != nil {
		_, _ = h.DB.Exec(context.Background(), `DELETE FROM admin_stats_cache WHERE cache_key = $1`, scraperStatsCacheKey)
	}
}

/*
EnsureMasterAdmin verifies that the authenticated user is a master admin.
*/
func (h *AdminHandler) EnsureMasterAdmin(c *gin.Context) bool {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return false
	}

	if h.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database connection not initialized"})
		return false
	}

	var isMasterAdmin bool
	query := `SELECT COALESCE(is_master_admin, false) FROM users WHERE id = $1;`
	err := h.DB.QueryRow(context.Background(), query, userID).Scan(&isMasterAdmin)
	if err != nil || !isMasterAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Action requires Master Admin permissions"})
		return false
	}

	return true
}

/*
GetWhitelistedEmails retrieves all whitelisted email addresses.
*/
func (h *AdminHandler) GetWhitelistedEmails(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	query := `SELECT id, email, COALESCE(notes, ''), created_at::text FROM whitelisted_emails ORDER BY created_at DESC;`
	rows, err := h.DB.Query(context.Background(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch whitelisted emails"})
		return
	}
	defer rows.Close()

	var emails []gin.H
	for rows.Next() {
		var id, email, notes, createdAt string
		if err := rows.Scan(&id, &email, &notes, &createdAt); err != nil {
			continue
		}
		emails = append(emails, gin.H{
			"id":         id,
			"email":      email,
			"notes":      notes,
			"created_at": createdAt,
		})
	}

	if emails == nil {
		emails = []gin.H{}
	}

	c.JSON(http.StatusOK, gin.H{"data": emails})
}

type AddWhitelistRequest struct {
	Email string `json:"email" binding:"required,email"`
	Notes string `json:"notes"`
}

/*
AddWhitelistedEmail adds a new email to the access whitelist.
*/
func (h *AdminHandler) AddWhitelistedEmail(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	var req AddWhitelistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid input"})
		return
	}

	query := `
		INSERT INTO whitelisted_emails (email, notes)
		VALUES (LOWER($1), $2)
		ON CONFLICT (email) DO NOTHING
		RETURNING id;
	`

	var id string
	err := h.DB.QueryRow(context.Background(), query, req.Email, req.Notes).Scan(&id)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Email already whitelisted"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "Email added to whitelist", "id": id})
}

/*
DeleteWhitelistedEmail removes an email from the whitelist.
*/
func (h *AdminHandler) DeleteWhitelistedEmail(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	id := c.Param("id")
	query := `DELETE FROM whitelisted_emails WHERE id = $1;`
	_, err := h.DB.Exec(context.Background(), query, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove email"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Whitelisted email removed"})
}

/*
GetPendingKeywords retrieves AI-suggested keywords awaiting approval.
*/
func (h *AdminHandler) GetPendingKeywords(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	query := `
		SELECT id, keyword, status, created_at::text
		FROM pending_keyword_suggestions
		WHERE status = 'pending'
		ORDER BY created_at DESC;
	`

	rows, err := h.DB.Query(context.Background(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch pending keywords"})
		return
	}
	defer rows.Close()

	var keywords []gin.H
	for rows.Next() {
		var id, keyword, status, createdAt string
		if err := rows.Scan(&id, &keyword, &status, &createdAt); err != nil {
			continue
		}
		keywords = append(keywords, gin.H{
			"id":         id,
			"keyword":    keyword,
			"status":     status,
			"created_at": createdAt,
		})
	}

	if keywords == nil {
		keywords = []gin.H{}
	}

	c.JSON(http.StatusOK, gin.H{"data": keywords})
}

type ApproveKeywordRequest struct {
	SuggestionID string `json:"suggestion_id" binding:"required"`
	Approve      bool   `json:"approve"`
}

/*
ApproveKeyword processes a pending keyword suggestion.
*/
func (h *AdminHandler) ApproveKeyword(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	var req ApproveKeywordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid input"})
		return
	}

	if req.Approve {
		var keyword string
		err := h.DB.QueryRow(context.Background(), "SELECT keyword FROM pending_keyword_suggestions WHERE id = $1", req.SuggestionID).Scan(&keyword)
		if err == nil {
			h.DB.Exec(context.Background(), "INSERT INTO master_keywords (keyword) VALUES ($1) ON CONFLICT DO NOTHING", keyword)
		}
		h.DB.Exec(context.Background(), "UPDATE pending_keyword_suggestions SET status = 'approved' WHERE id = $1", req.SuggestionID)
	} else {
		h.DB.Exec(context.Background(), "UPDATE pending_keyword_suggestions SET status = 'rejected' WHERE id = $1", req.SuggestionID)
	}

	c.JSON(http.StatusOK, gin.H{"message": "Keyword recommendation updated"})
}

type AddMasterKeywordRequest struct {
	Keyword  string `json:"keyword" binding:"required"`
	Category string `json:"category"`
}

/*
GetMasterKeywordsForAdmin retrieves all current master keywords from the dictionary.
*/
func (h *AdminHandler) GetMasterKeywordsForAdmin(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	query := `
		SELECT id, keyword, category, created_at::text
		FROM master_keywords
		ORDER BY keyword ASC;
	`
	rows, err := h.DB.Query(c.Request.Context(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch master keywords"})
		return
	}
	defer rows.Close()

	var list []gin.H
	for rows.Next() {
		var id int
		var kw, category, createdAt string
		if err := rows.Scan(&id, &kw, &category, &createdAt); err == nil {
			list = append(list, gin.H{
				"id":         id,
				"keyword":    kw,
				"category":   category,
				"created_at": createdAt,
			})
		}
	}
	if list == nil {
		list = []gin.H{}
	}

	c.JSON(http.StatusOK, gin.H{"data": list})
}

/*
AddMasterKeyword manually inserts a new keyword into the master dictionary.
Supports single keywords or multiple keywords separated by commas.
*/
func (h *AdminHandler) AddMasterKeyword(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	var req AddMasterKeywordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Keyword required"})
		return
	}

	rawKeyword := strings.TrimSpace(req.Keyword)
	if rawKeyword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Keyword cannot be empty"})
		return
	}

	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		cat = "scraper"
	}

	tokens := strings.Split(rawKeyword, ",")
	var added []string
	var duplicates []string
	var lastID int

	for _, token := range tokens {
		cleanKeyword := strings.ToLower(strings.TrimSpace(token))
		if cleanKeyword == "" {
			continue
		}

		var existingID int
		checkErr := h.DB.QueryRow(c.Request.Context(), "SELECT id FROM master_keywords WHERE LOWER(keyword) = $1 LIMIT 1;", cleanKeyword).Scan(&existingID)
		if checkErr == nil {
			duplicates = append(duplicates, cleanKeyword)
			continue
		}

		query := `
			INSERT INTO master_keywords (keyword, category)
			VALUES ($1, $2)
			ON CONFLICT (keyword) DO NOTHING
			RETURNING id;
		`
		var id int
		err := h.DB.QueryRow(c.Request.Context(), query, cleanKeyword, cat).Scan(&id)
		if err != nil {
			duplicates = append(duplicates, cleanKeyword)
			continue
		}
		lastID = id
		added = append(added, cleanKeyword)
	}

	if len(added) == 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error":      "Keyword(s) already exist in master dictionary",
			"duplicates": duplicates,
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message":     "Master keyword(s) added successfully",
		"id":          lastID,
		"keyword":     strings.Join(added, ", "),
		"added":       added,
		"duplicates":  duplicates,
		"added_count": len(added),
	})
}

/*
DeleteMasterKeyword removes a keyword from the master dictionary by ID.
*/
func (h *AdminHandler) DeleteMasterKeyword(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	id := c.Param("id")
	query := `DELETE FROM master_keywords WHERE id = $1;`
	_, err := h.DB.Exec(c.Request.Context(), query, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete keyword"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Master keyword deleted"})
}

type ToggleAIMatchingRequest struct {
	Enabled bool `json:"enabled"`
}

/*
ToggleUserAIMatching enables or disables AI matching evaluation for a specified user.
*/
func (h *AdminHandler) ToggleUserAIMatching(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	targetUserID := c.Param("id")
	var req ToggleAIMatchingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid input"})
		return
	}

	query := `UPDATE users SET ai_matching_enabled = $1 WHERE id = $2;`
	_, err := h.DB.Exec(context.Background(), query, req.Enabled, targetUserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update AI matching state"})
		return
	}

	if req.Enabled && h.MatchService != nil {
		go func() {
			log.Printf("[AdminHandler] AI matching enabled for user %s — triggering single-user evaluation.", targetUserID)
			h.MatchService.EvaluateForSingleUser(context.Background(), targetUserID)
		}()
	}

	c.JSON(http.StatusOK, gin.H{"message": "User AI matching state updated"})
}

/*
GetUsers lists registered users with their AI matching status for Master Admin control.
*/
func (h *AdminHandler) GetUsers(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	query := `
		SELECT u.id, u.primary_email, COALESCE(up.full_name, ''), COALESCE(u.ai_matching_enabled, false), COALESCE(u.is_master_admin, false), u.created_at
		FROM users u
		LEFT JOIN user_preferences up ON u.id = up.user_id
		ORDER BY u.created_at DESC;
	`

	rows, err := h.DB.Query(context.Background(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
		return
	}
	defer rows.Close()

	var usersList []gin.H
	for rows.Next() {
		var id, email, fullName string
		var aiMatchingEnabled, isMasterAdmin bool
		var createdAt time.Time
		if err := rows.Scan(&id, &email, &fullName, &aiMatchingEnabled, &isMasterAdmin, &createdAt); err != nil {
			continue
		}
		usersList = append(usersList, gin.H{
			"id":                  id,
			"primary_email":       email,
			"full_name":           fullName,
			"ai_matching_enabled": aiMatchingEnabled,
			"is_master_admin":     isMasterAdmin,
			"created_at":          createdAt.Format(time.RFC3339),
		})
	}

	if usersList == nil {
		usersList = []gin.H{}
	}

	c.JSON(http.StatusOK, gin.H{"data": usersList})
}

/*
ResetAndReevaluateMatches clears all user_job_matches and resets jobs.ai_evaluated to false,
then triggers a fresh batch evaluation pass across all active users.
*/
func (h *AdminHandler) ResetAndReevaluateMatches(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	ctx := context.Background()

	// 1. Clear old matches
	_, err := h.DB.Exec(ctx, "DELETE FROM user_job_matches;")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to clear user_job_matches: " + err.Error()})
		return
	}

	// 2. Reset ai_evaluated flag on jobs
	_, err = h.DB.Exec(ctx, "UPDATE jobs SET ai_evaluated = false;")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reset jobs.ai_evaluated: " + err.Error()})
		return
	}

	if h.MatchService != nil {
		if h.MatchService.IsPipelinePermanentlyStopped() {
			h.MatchService.ResetPipeline()
		}
		go func() {
			log.Println("[AdminHandler] Reset completed. Triggering fresh multi-candidate evaluation pass.")
			h.MatchService.EvaluatePendingForAllUsers(context.Background())
		}()
	}

	h.InvalidateScraperStatsCache()

	c.JSON(http.StatusOK, gin.H{
		"message": "Successfully cleared old matches and reset evaluation flag. Fresh AI evaluation pipeline triggered in background.",
	})
}

/*
GetAIPipelineStatus returns the operational status of the AI matching pipeline.
*/
func (h *AdminHandler) GetAIPipelineStatus(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	isPermanentlyStopped := false
	if h.MatchService != nil {
		isPermanentlyStopped = h.MatchService.IsPipelinePermanentlyStopped()
	}

	statusText := "active"
	if isPermanentlyStopped {
		statusText = "stopped"
	}

	c.JSON(http.StatusOK, gin.H{
		"is_permanently_stopped": isPermanentlyStopped,
		"status":                 statusText,
	})
}

/*
RestartAIPipeline resets circuit breaker error counters and re-enables the AI matching pipeline.
*/
func (h *AdminHandler) RestartAIPipeline(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	if h.MatchService != nil {
		h.MatchService.ResetPipeline()
		go func() {
			log.Println("[AdminHandler] AI matching pipeline reset by admin. Triggering evaluation pass.")
			h.MatchService.EvaluatePendingForAllUsers(context.Background())
		}()
	}

	c.JSON(http.StatusOK, gin.H{
		"message":                "AI matching pipeline has been reset and resumed successfully",
		"is_permanently_stopped": false,
		"status":                 "active",
	})
}

/*
MergeLifetimeSourceVolumes combines active and archived per-source volume metrics and sorts by total volume descending.
*/
func MergeLifetimeSourceVolumes(
	active map[string]SourceVolumeAggregate,
	archived map[string]SourceVolumeAggregate,
) ([]gin.H, string, int, int) {
	combined := make(map[string]SourceVolumeAggregate, len(active)+len(archived))
	for sourceName, item := range archived {
		item.Source = sourceName
		combined[sourceName] = item
	}
	for sourceName, item := range active {
		existing := combined[sourceName]
		existing.Source = sourceName
		existing.TotalJobs += item.TotalJobs
		existing.JobsLast24h += item.JobsLast24h
		existing.JobsLast7d += item.JobsLast7d
		existing.RemoteJobs += item.RemoteJobs
		existing.OnsiteJobs += item.OnsiteJobs
		combined[sourceName] = existing
	}

	sortedList := make([]SourceVolumeAggregate, 0, len(combined))
	totalJobs := 0
	remoteJobs := 0
	for _, entry := range combined {
		sortedList = append(sortedList, entry)
		totalJobs += entry.TotalJobs
		remoteJobs += entry.RemoteJobs
	}

	sort.Slice(sortedList, func(i, j int) bool {
		if sortedList[i].TotalJobs != sortedList[j].TotalJobs {
			return sortedList[i].TotalJobs > sortedList[j].TotalJobs
		}
		return sortedList[i].Source < sortedList[j].Source
	})

	result := make([]gin.H, 0, len(sortedList))
	topSource := ""
	for _, entry := range sortedList {
		if topSource == "" {
			topSource = entry.Source
		}
		var sharePct float64
		if totalJobs > 0 {
			sharePct = math.Round((float64(entry.TotalJobs)/float64(totalJobs))*1000) / 10
		}
		result = append(result, gin.H{
			"source":        entry.Source,
			"total_jobs":    entry.TotalJobs,
			"jobs_last_24h": entry.JobsLast24h,
			"jobs_last_7d":  entry.JobsLast7d,
			"remote_jobs":   entry.RemoteJobs,
			"onsite_jobs":   entry.OnsiteJobs,
			"share_pct":     sharePct,
		})
	}

	return result, topSource, totalJobs, remoteJobs
}

/*
MergeLifetimeTopCompanies combines active and archived company job counts and returns the top-N entries.
*/
func MergeLifetimeTopCompanies(
	active map[string]int,
	archived map[string]int,
	limit int,
) []gin.H {
	combined := make(map[string]int, len(active)+len(archived))
	for name, cnt := range archived {
		if name != "" {
			combined[name] += cnt
		}
	}
	for name, cnt := range active {
		if name != "" {
			combined[name] += cnt
		}
	}

	type companyTotal struct {
		Name  string
		Count int
	}
	list := make([]companyTotal, 0, len(combined))
	for name, cnt := range combined {
		list = append(list, companyTotal{Name: name, Count: cnt})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].Name < list[j].Name
	})

	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}

	result := make([]gin.H, 0, len(list))
	for _, entry := range list {
		result = append(result, gin.H{
			"company_name": entry.Name,
			"job_count":    entry.Count,
		})
	}
	return result
}

func (h *AdminHandler) triggerBackgroundStatsRefresh() {
	if h.DB == nil {
		return
	}
	h.statsMu.Lock()
	if h.statsRefreshing {
		h.statsMu.Unlock()
		return
	}
	h.statsRefreshing = true
	h.statsMu.Unlock()

	go func() {
		defer func() {
			h.statsMu.Lock()
			h.statsRefreshing = false
			h.statsMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, _ = h.computeAndStoreScraperStats(ctx)
	}()
}

/*
StartScraperStatsRefresher warms scraper telemetry on startup and refreshes the snapshot periodically in the background.
*/
func (h *AdminHandler) StartScraperStatsRefresher(ctx context.Context) {
	if h.DB == nil {
		return
	}
	go func() {
		warmCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		_, _ = h.computeAndStoreScraperStats(warmCtx)
		cancel()

		ticker := time.NewTicker(scraperStatsRefreshCadence)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				refreshCtx, refreshCancel := context.WithTimeout(ctx, 2*time.Minute)
				_, _ = h.computeAndStoreScraperStats(refreshCtx)
				refreshCancel()
			}
		}
	}()
}

func (h *AdminHandler) loadPersistedStatsCache(ctx context.Context) (gin.H, time.Time, bool) {
	if h.DB == nil {
		return nil, time.Time{}, false
	}
	var rawPayload []byte
	var updatedAt time.Time
	err := h.DB.QueryRow(
		ctx,
		`SELECT payload, updated_at FROM admin_stats_cache WHERE cache_key = $1`,
		scraperStatsCacheKey,
	).Scan(&rawPayload, &updatedAt)
	if err != nil || len(rawPayload) == 0 {
		return nil, time.Time{}, false
	}
	var decoded gin.H
	if unmarshalErr := json.Unmarshal(rawPayload, &decoded); unmarshalErr != nil {
		return nil, time.Time{}, false
	}
	return decoded, updatedAt, true
}

func (h *AdminHandler) computeAndStoreScraperStats(ctx context.Context) (gin.H, error) {
	var uniqueCompanies int
	var jobsLast24h, jobsLast7d int
	activeSources := make(map[string]SourceVolumeAggregate)
	archivedSources := make(map[string]SourceVolumeAggregate)
	activeQuality := make(map[string]sourceQualityAggregate)
	archivedQuality := make(map[string]sourceQualityAggregate)
	archivedGlobal := archivedGlobalStats{}
	dailyCounts := make(map[string]int)
	var activeTier90, activeTier80, activeTier60, activeTierBelow60 int
	var activeScoreSum int64
	activeCompanyCounts := make(map[string]int)
	archivedCompanyCounts := make(map[string]int)
	var runs []gin.H
	var aiTelemetrySummary services.AIAPITelemetrySummary
	linkedInHealth := EvaluateLinkedInEnrichmentHealth(0, 0, 0, 0, 0)

	var waitGroup sync.WaitGroup
	waitGroup.Add(11)

	go func() {
		defer waitGroup.Done()
		var total24h, enriched24h, missing24h, total7d, missing7d int
		errLinkedIn := h.DB.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '24 hours')::int,
			       COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '24 hours' AND LENGTH(COALESCE(raw_desc, '')) >= 80)::int,
			       COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '24 hours' AND LENGTH(COALESCE(raw_desc, '')) < 80)::int,
			       COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '7 days')::int,
			       COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '7 days' AND LENGTH(COALESCE(raw_desc, '')) < 80)::int
			FROM jobs
			WHERE source = 'linkedin';
		`).Scan(&total24h, &enriched24h, &missing24h, &total7d, &missing7d)
		if errLinkedIn == nil {
			linkedInHealth = EvaluateLinkedInEnrichmentHealth(total24h, enriched24h, missing24h, total7d, missing7d)
		}
	}()

	go func() {
		defer waitGroup.Done()
		summary, errTelemetry := services.FetchAIAPITelemetrySummary(ctx, h.DB, 30)
		if errTelemetry == nil {
			aiTelemetrySummary = summary
		} else {
			aiTelemetrySummary = services.BuildAIAPITelemetrySummary(nil, nil, time.Now())
		}
	}()

	go func() {
		defer waitGroup.Done()
		rows, err := h.DB.Query(ctx, `
			SELECT COALESCE(NULLIF(source, ''), 'unknown'),
			       COUNT(*)::int AS total_jobs,
			       COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '24 hours')::int AS jobs_24h,
			       COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '7 days')::int AS jobs_7d,
			       COUNT(*) FILTER (WHERE is_remote = true)::int AS remote_jobs,
			       COUNT(*) FILTER (WHERE is_remote = false)::int AS onsite_jobs
			FROM jobs
			GROUP BY 1;
		`)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var item SourceVolumeAggregate
			if scanErr := rows.Scan(&item.Source, &item.TotalJobs, &item.JobsLast24h, &item.JobsLast7d, &item.RemoteJobs, &item.OnsiteJobs); scanErr == nil {
				activeSources[item.Source] = item
				jobsLast24h += item.JobsLast24h
				jobsLast7d += item.JobsLast7d
			}
		}
	}()

	go func() {
		defer waitGroup.Done()
		rows, err := h.DB.Query(ctx, `
			SELECT source, total_jobs::int, remote_jobs::int, onsite_jobs::int,
			       evaluated_jobs::int, elite_matches::int, good_matches::int, low_matches::int, score_sum
			FROM scraper_archived_source_stats;
		`)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var vol SourceVolumeAggregate
			var qual sourceQualityAggregate
			if scanErr := rows.Scan(&vol.Source, &vol.TotalJobs, &vol.RemoteJobs, &vol.OnsiteJobs, &qual.EvaluatedCount, &qual.EliteMatches, &qual.GoodMatches, &qual.LowMatches, &qual.ScoreSum); scanErr == nil {
				qual.Source = vol.Source
				archivedSources[vol.Source] = vol
				if qual.EvaluatedCount > 0 {
					archivedQuality[qual.Source] = qual
				}
			}
		}
	}()

	go func() {
		defer waitGroup.Done()
		_ = h.DB.QueryRow(ctx, `
			SELECT total_jobs::int, remote_jobs::int, evaluated_jobs::int,
			       tier_90_100::int, tier_80_89::int, tier_60_79::int, tier_below_60::int, score_sum
			FROM scraper_archived_global_stats
			WHERE id = 1;
		`).Scan(
			&archivedGlobal.TotalJobs,
			&archivedGlobal.RemoteJobs,
			&archivedGlobal.EvaluatedJobs,
			&archivedGlobal.Tier90To100,
			&archivedGlobal.Tier80To89,
			&archivedGlobal.Tier60To79,
			&archivedGlobal.TierBelow60,
			&archivedGlobal.ScoreSum,
		)
	}()

	go func() {
		defer waitGroup.Done()
		_ = h.DB.QueryRow(ctx, `SELECT COUNT(*) FROM companies;`).Scan(&uniqueCompanies)
	}()

	go func() {
		defer waitGroup.Done()
		rows, err := h.DB.Query(ctx, `
			SELECT COALESCE(NULLIF(j.source, ''), 'unknown'),
			       COUNT(m.job_id)::int AS evaluated_count,
			       COUNT(*) FILTER (WHERE m.match_score >= 80)::int AS elite_matches,
			       COUNT(*) FILTER (WHERE m.match_score >= 60 AND m.match_score < 80)::int AS good_matches,
			       COUNT(*) FILTER (WHERE m.match_score < 60)::int AS low_matches,
			       COALESCE(SUM(m.match_score), 0)::bigint AS score_sum
			FROM jobs j
			JOIN user_job_matches m ON j.id = m.job_id
			GROUP BY 1;
		`)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var item sourceQualityAggregate
			if scanErr := rows.Scan(&item.Source, &item.EvaluatedCount, &item.EliteMatches, &item.GoodMatches, &item.LowMatches, &item.ScoreSum); scanErr == nil {
				activeQuality[item.Source] = item
			}
		}
	}()

	go func() {
		defer waitGroup.Done()
		rows, err := h.DB.Query(ctx, `
			SELECT TO_CHAR(scraped_at, 'YYYY-MM-DD') AS scrape_date, COUNT(*)::int
			FROM jobs
			WHERE scraped_at >= NOW() - INTERVAL '14 days'
			GROUP BY 1
			UNION ALL
			SELECT TO_CHAR(scrape_date, 'YYYY-MM-DD') AS scrape_date, jobs_count::int
			FROM scraper_archived_daily_stats
			WHERE scrape_date >= (CURRENT_DATE - INTERVAL '14 days');
		`)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var dateStr string
			var cnt int
			if scanErr := rows.Scan(&dateStr, &cnt); scanErr == nil {
				dailyCounts[dateStr] += cnt
			}
		}
	}()

	go func() {
		defer waitGroup.Done()
		_ = h.DB.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE match_score >= 90)::int,
			       COUNT(*) FILTER (WHERE match_score >= 80 AND match_score < 90)::int,
			       COUNT(*) FILTER (WHERE match_score >= 60 AND match_score < 80)::int,
			       COUNT(*) FILTER (WHERE match_score < 60)::int,
			       COALESCE(SUM(match_score), 0)::bigint
			FROM user_job_matches;
		`).Scan(&activeTier90, &activeTier80, &activeTier60, &activeTierBelow60, &activeScoreSum)
	}()

	go func() {
		defer waitGroup.Done()
		activeRows, activeErr := h.DB.Query(ctx, `
			SELECT c.name, counts.cnt
			FROM (
				SELECT company_id, COUNT(*)::int AS cnt
				FROM jobs
				WHERE company_id IS NOT NULL
				GROUP BY company_id
				ORDER BY cnt DESC
				LIMIT 25
			) counts
			JOIN companies c ON c.id = counts.company_id;
		`)
		if activeErr == nil {
			defer activeRows.Close()
			for activeRows.Next() {
				var name string
				var cnt int
				if scanErr := activeRows.Scan(&name, &cnt); scanErr == nil {
					activeCompanyCounts[name] = cnt
				}
			}
		}

		archivedRows, archivedErr := h.DB.Query(ctx, `
			SELECT company_name, total_jobs::int
			FROM scraper_archived_company_stats
			ORDER BY total_jobs DESC
			LIMIT 25;
		`)
		if archivedErr == nil {
			defer archivedRows.Close()
			for archivedRows.Next() {
				var name string
				var cnt int
				if scanErr := archivedRows.Scan(&name, &cnt); scanErr == nil {
					archivedCompanyCounts[name] = cnt
				}
			}
		}
	}()

	go func() {
		defer waitGroup.Done()
		runsRows, runsErr := h.DB.Query(ctx, `
			SELECT id,
			       started_at AT TIME ZONE 'Asia/Kolkata',
			       COALESCE(finished_at, started_at) AT TIME ZONE 'Asia/Kolkata',
			       status, jobs_added,
			       COALESCE(sources_hit::text, '[]'),
			       COALESCE(error_message, ''),
			       EXTRACT(EPOCH FROM (COALESCE(finished_at, started_at) - started_at))::INT AS duration_seconds,
			       COALESCE(companies_hit::text, '[]')
			FROM scraper_runs
			ORDER BY started_at DESC
			LIMIT 50;
		`)
		if runsErr == nil {
			defer runsRows.Close()
			for runsRows.Next() {
				var runID, status, sourcesRaw, errorMessage, companiesRaw string
				var startedAt, finishedAt time.Time
				var jobsAdded, durationSeconds int
				if scanErr := runsRows.Scan(&runID, &startedAt, &finishedAt, &status, &jobsAdded, &sourcesRaw, &errorMessage, &durationSeconds, &companiesRaw); scanErr == nil {
					if len(sourcesRaw) > 0 && strings.Contains(sourcesRaw, ":") {
						if aggregatedBytes, aggregationError := utils.AggregateSourceStatistics([]byte(sourcesRaw)); aggregationError == nil && len(aggregatedBytes) > 2 {
							sourcesRaw = string(aggregatedBytes)
						}
					}
					runs = append(runs, gin.H{
						"run_id":           runID,
						"started_at":       startedAt.Format(time.RFC3339),
						"finished_at":      finishedAt.Format(time.RFC3339),
						"status":           status,
						"jobs_added":       jobsAdded,
						"sources_hit":      sourcesRaw,
						"companies_hit":    companiesRaw,
						"error_message":    errorMessage,
						"duration_seconds": durationSeconds,
					})
				}
			}
		}
	}()

	waitGroup.Wait()

	sourcesVolume, topVolumeSource, mergedSourcesTotal, mergedRemoteTotal := MergeLifetimeSourceVolumes(activeSources, archivedSources)

	activeJobsTotal := 0
	activeRemoteTotal := 0
	for _, item := range activeSources {
		activeJobsTotal += item.TotalJobs
		activeRemoteTotal += item.RemoteJobs
	}

	totalJobs := activeJobsTotal + archivedGlobal.TotalJobs
	if mergedSourcesTotal > totalJobs {
		totalJobs = mergedSourcesTotal
	}
	remoteJobsCount := activeRemoteTotal + archivedGlobal.RemoteJobs
	if mergedRemoteTotal > remoteJobsCount {
		remoteJobsCount = mergedRemoteTotal
	}

	var remoteJobsPct float64
	if totalJobs > 0 {
		remoteJobsPct = math.Round((float64(remoteJobsCount)/float64(totalJobs))*1000) / 10
	}

	combinedQuality := make(map[string]sourceQualityAggregate, len(activeQuality)+len(archivedQuality))
	for sourceName, q := range archivedQuality {
		combinedQuality[sourceName] = q
	}
	for sourceName, q := range activeQuality {
		existing := combinedQuality[sourceName]
		existing.Source = sourceName
		existing.EvaluatedCount += q.EvaluatedCount
		existing.EliteMatches += q.EliteMatches
		existing.GoodMatches += q.GoodMatches
		existing.LowMatches += q.LowMatches
		existing.ScoreSum += q.ScoreSum
		combinedQuality[sourceName] = existing
	}

	sourcesQuality := make([]gin.H, 0, len(combinedQuality))
	type scoredSourceItem struct {
		entry    gin.H
		avgScore float64
		elite    int
		source   string
	}
	scoredSources := make([]scoredSourceItem, 0, len(combinedQuality))
	for _, item := range combinedQuality {
		var avgScore, highMatchYieldPct float64
		if item.EvaluatedCount > 0 {
			avgScore = math.Round((float64(item.ScoreSum)/float64(item.EvaluatedCount))*10) / 10
			highMatchYieldPct = math.Round((float64(item.EliteMatches)/float64(item.EvaluatedCount))*1000) / 10
		}
		scoredSources = append(scoredSources, scoredSourceItem{
			avgScore: avgScore,
			elite:    item.EliteMatches,
			source:   item.Source,
			entry: gin.H{
				"source":               item.Source,
				"evaluated_count":      item.EvaluatedCount,
				"avg_score":            avgScore,
				"elite_matches":        item.EliteMatches,
				"good_matches":         item.GoodMatches,
				"low_matches":          item.LowMatches,
				"high_match_yield_pct": highMatchYieldPct,
			},
		})
	}
	sort.Slice(scoredSources, func(i, j int) bool {
		if scoredSources[i].avgScore != scoredSources[j].avgScore {
			return scoredSources[i].avgScore > scoredSources[j].avgScore
		}
		if scoredSources[i].elite != scoredSources[j].elite {
			return scoredSources[i].elite > scoredSources[j].elite
		}
		return scoredSources[i].source < scoredSources[j].source
	})
	topQualitySource := ""
	for _, item := range scoredSources {
		evalCount, _ := item.entry["evaluated_count"].(int)
		if topQualitySource == "" && evalCount >= 3 {
			topQualitySource = item.source
		}
		sourcesQuality = append(sourcesQuality, item.entry)
	}

	sortedDates := make([]string, 0, len(dailyCounts))
	for dateStr := range dailyCounts {
		sortedDates = append(sortedDates, dateStr)
	}
	sort.Strings(sortedDates)
	ingestionTimeline := make([]gin.H, 0, len(sortedDates))
	for _, dateStr := range sortedDates {
		ingestionTimeline = append(ingestionTimeline, gin.H{
			"date":       dateStr,
			"jobs_count": dailyCounts[dateStr],
		})
	}

	topCompanies := MergeLifetimeTopCompanies(activeCompanyCounts, archivedCompanyCounts, 10)
	if runs == nil {
		runs = []gin.H{}
	}

	tier90To100 := activeTier90 + archivedGlobal.Tier90To100
	tier80To89 := activeTier80 + archivedGlobal.Tier80To89
	tier60To79 := activeTier60 + archivedGlobal.Tier60To79
	tierBelow60 := activeTierBelow60 + archivedGlobal.TierBelow60
	evaluatedJobsCount := tier90To100 + tier80To89 + tier60To79 + tierBelow60
	totalScoreSum := activeScoreSum + archivedGlobal.ScoreSum

	var overallAvgScore float64
	if evaluatedJobsCount > 0 {
		overallAvgScore = math.Round((float64(totalScoreSum)/float64(evaluatedJobsCount))*10) / 10
	}

	unevaluatedCount := totalJobs - evaluatedJobsCount
	if unevaluatedCount < 0 {
		unevaluatedCount = 0
	}

	var evaluationCoveragePct float64
	if totalJobs > 0 {
		evaluationCoveragePct = math.Round((float64(evaluatedJobsCount)/float64(totalJobs))*1000) / 10
	}

	scoreDistribution := gin.H{
		"tier_90_100":       tier90To100,
		"tier_80_89":        tier80To89,
		"tier_60_79":        tier60To79,
		"tier_below_60":     tierBelow60,
		"unevaluated_count": unevaluatedCount,
		"avg_score":         overallAvgScore,
	}

	runHealth := CalculateRunHealth(runs)

	kpis := gin.H{
		"total_jobs":              totalJobs,
		"jobs_last_24h":           jobsLast24h,
		"jobs_last_7d":            jobsLast7d,
		"unique_companies":        uniqueCompanies,
		"evaluated_jobs_count":    evaluatedJobsCount,
		"evaluation_coverage_pct": evaluationCoveragePct,
		"overall_avg_match_score": overallAvgScore,
		"remote_jobs_count":       remoteJobsCount,
		"remote_jobs_pct":         remoteJobsPct,
		"top_volume_source":       topVolumeSource,
		"top_quality_source":      topQualitySource,
	}

	responsePayload := gin.H{
		"total_jobs":         totalJobs,
		"jobs_last_24h":      jobsLast24h,
		"jobs_last_7d":       jobsLast7d,
		"unique_companies":   uniqueCompanies,
		"kpis":               kpis,
		"sources_volume":     sourcesVolume,
		"sources_quality":    sourcesQuality,
		"ingestion_timeline": ingestionTimeline,
		"score_distribution": scoreDistribution,
		"run_health":         runHealth,
		"top_companies":            topCompanies,
		"runs":                     runs,
		"ai_api_telemetry":         aiTelemetrySummary,
		"linkedin_enrichment_health": linkedInHealth,
	}

	h.statsMu.Lock()
	h.statsCache = responsePayload
	h.statsCachedAt = time.Now()
	h.statsMu.Unlock()

	if serialized, marshalErr := json.Marshal(responsePayload); marshalErr == nil {
		_, _ = h.DB.Exec(
			ctx,
			`INSERT INTO admin_stats_cache (cache_key, payload, updated_at)
			 VALUES ($1, $2::jsonb, CURRENT_TIMESTAMP)
			 ON CONFLICT (cache_key) DO UPDATE SET payload = EXCLUDED.payload, updated_at = CURRENT_TIMESTAMP;`,
			scraperStatsCacheKey,
			string(serialized),
		)
	}

	return responsePayload, nil
}

/*
GetScraperStats retrieves comprehensive lifetime and active scraper telemetry from cache or indexed aggregations.
*/
func (h *AdminHandler) GetScraperStats(c *gin.Context) {
	if !h.EnsureMasterAdmin(c) {
		return
	}

	forceRefresh := c.DefaultQuery("force", "false") == "true"
	if !forceRefresh {
		h.statsMu.RLock()
		cached := h.statsCache
		cachedAt := h.statsCachedAt
		h.statsMu.RUnlock()

		if cached != nil {
			if time.Since(cachedAt) >= scraperStatsCacheTTL {
				h.triggerBackgroundStatsRefresh()
			}
			c.JSON(http.StatusOK, cached)
			return
		}

		if persisted, updatedAt, ok := h.loadPersistedStatsCache(c.Request.Context()); ok {
			h.statsMu.Lock()
			h.statsCache = persisted
			h.statsCachedAt = updatedAt
			h.statsMu.Unlock()
			if time.Since(updatedAt) >= scraperStatsCacheTTL {
				h.triggerBackgroundStatsRefresh()
			}
			c.JSON(http.StatusOK, persisted)
			return
		}
	}

	responsePayload, _ := h.computeAndStoreScraperStats(c.Request.Context())
	c.JSON(http.StatusOK, responsePayload)
}

/*
CalculateRunHealth computes overall execution reliability and duration statistics
across a list of scraper runs.
*/
func CalculateRunHealth(runs []gin.H) gin.H {
	totalRunsRecorded := len(runs)
	var successfulRunsCount, failedRunsCount int
	var totalDurationSeconds int

	for _, runItem := range runs {
		statusString, _ := runItem["status"].(string)
		normalizedStatus := strings.ToLower(strings.TrimSpace(statusString))
		if normalizedStatus == "success" || normalizedStatus == "completed" || normalizedStatus == "finished" {
			successfulRunsCount++
		} else if normalizedStatus == "failed" || normalizedStatus == "error" {
			failedRunsCount++
		}
		if durationSeconds, ok := runItem["duration_seconds"].(int); ok {
			totalDurationSeconds += durationSeconds
		}
	}

	var successRatePercentage float64
	var averageDurationSeconds int
	if totalRunsRecorded > 0 {
		successRatePercentage = math.Round((float64(successfulRunsCount)/float64(totalRunsRecorded))*1000) / 10
		averageDurationSeconds = totalDurationSeconds / totalRunsRecorded
	}

	return gin.H{
		"total_runs_recorded":  totalRunsRecorded,
		"successful_runs":      successfulRunsCount,
		"failed_runs":          failedRunsCount,
		"success_rate_pct":     successRatePercentage,
		"avg_duration_seconds": averageDurationSeconds,
	}
}
