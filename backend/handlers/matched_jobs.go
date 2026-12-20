package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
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

type cachedStatsEntry struct {
	payload     map[string]interface{}
	expiresAt   time.Time
	staleUntil  time.Time
}

type statsInFlightCall struct {
	done    chan struct{}
	payload map[string]interface{}
	err     error
}

/*
MatchedStatsCache caches per-user matched job analytics with stale-while-revalidate serving and singleflight deduplication.
*/
type MatchedStatsCache struct {
	mu               sync.Mutex
	ttl              time.Duration
	staleTTL         time.Duration
	nowFunc          func() time.Time
	entries          map[string]cachedStatsEntry
	inFlight         map[string]*statsInFlightCall
	refreshingKeys   map[string]bool
}

/*
NewMatchedStatsCache constructs an in-memory TTL cache for matched job statistics payloads.
*/
func NewMatchedStatsCache(ttl time.Duration) *MatchedStatsCache {
	return NewMatchedStatsCacheWithStale(ttl, 0)
}

/*
NewMatchedStatsCacheWithStale constructs a cache that serves stale snapshots within staleTTL while refreshing asynchronously.
*/
func NewMatchedStatsCacheWithStale(freshTTL time.Duration, staleTTL time.Duration) *MatchedStatsCache {
	if freshTTL <= 0 {
		freshTTL = 60 * time.Second
	}
	if staleTTL < 0 {
		staleTTL = 0
	}
	return &MatchedStatsCache{
		ttl:            freshTTL,
		staleTTL:       staleTTL,
		nowFunc:        time.Now,
		entries:        make(map[string]cachedStatsEntry),
		inFlight:       make(map[string]*statsInFlightCall),
		refreshingKeys: make(map[string]bool),
	}
}

/*
SetNowFunc overrides the clock function used for deterministic unit testing.
*/
func (cache *MatchedStatsCache) SetNowFunc(nowFunc func() time.Time) {
	if cache == nil || nowFunc == nil {
		return
	}
	cache.mu.Lock()
	cache.nowFunc = nowFunc
	cache.mu.Unlock()
}

/*
InvalidateUser removes all cached analytics windows for the given user identifier.
*/
func (cache *MatchedStatsCache) InvalidateUser(userID string) {
	if cache == nil {
		return
	}
	prefix := userID + ":"
	cache.mu.Lock()
	for cacheKey := range cache.entries {
		if strings.HasPrefix(cacheKey, prefix) {
			delete(cache.entries, cacheKey)
		}
	}
	cache.mu.Unlock()
}

/*
GetOrCompute returns fresh or stale-while-revalidate stats payloads and deduplicates concurrent recomputations via singleflight.
*/
func (cache *MatchedStatsCache) GetOrCompute(
	userID string,
	days int,
	forceRefresh bool,
	compute func() (map[string]interface{}, error),
) (map[string]interface{}, error) {
	cacheKey := fmt.Sprintf("%s:%d", userID, days)
	now := cache.nowFunc()

	cache.mu.Lock()
	if !forceRefresh {
		if cached, found := cache.entries[cacheKey]; found {
			if now.Before(cached.expiresAt) {
				cache.mu.Unlock()
				return cached.payload, nil
			}
			if cache.staleTTL > 0 && now.Before(cached.staleUntil) {
				shouldRefresh := !cache.refreshingKeys[cacheKey]
				if shouldRefresh {
					cache.refreshingKeys[cacheKey] = true
				}
				cache.mu.Unlock()
				if shouldRefresh {
					go func() {
						payload, computeErr := compute()
						cache.mu.Lock()
						delete(cache.refreshingKeys, cacheKey)
						if computeErr == nil && payload != nil {
							refreshNow := cache.nowFunc()
							cache.entries[cacheKey] = cachedStatsEntry{
								payload:    payload,
								expiresAt:  refreshNow.Add(cache.ttl),
								staleUntil: refreshNow.Add(cache.ttl + cache.staleTTL),
							}
						}
						cache.mu.Unlock()
					}()
				}
				return cached.payload, nil
			}
		}
	}
	if existingCall, running := cache.inFlight[cacheKey]; running {
		cache.mu.Unlock()
		<-existingCall.done
		return existingCall.payload, existingCall.err
	}
	call := &statsInFlightCall{done: make(chan struct{})}
	cache.inFlight[cacheKey] = call
	cache.mu.Unlock()

	payload, computeErr := compute()

	cache.mu.Lock()
	delete(cache.inFlight, cacheKey)
	if computeErr == nil && payload != nil {
		finishNow := cache.nowFunc()
		cache.entries[cacheKey] = cachedStatsEntry{
			payload:    payload,
			expiresAt:  finishNow.Add(cache.ttl),
			staleUntil: finishNow.Add(cache.ttl + cache.staleTTL),
		}
	}
	call.payload = payload
	call.err = computeErr
	close(call.done)
	cache.mu.Unlock()

	return payload, computeErr
}

func resolveStatsCacheTTL() time.Duration {
	return resolvePositiveSecondsEnv("STATS_CACHE_TTL_SECONDS", 60)
}

func resolveStatsStaleTTL() time.Duration {
	return resolvePositiveSecondsEnv("STATS_STALE_TTL_SECONDS", 1800)
}

func resolvePositiveSecondsEnv(envKey string, defaultSeconds int) time.Duration {
	rawSeconds := strings.TrimSpace(os.Getenv(envKey))
	if rawSeconds == "" {
		return time.Duration(defaultSeconds) * time.Second
	}
	parsedSeconds, err := strconv.Atoi(rawSeconds)
	if err != nil || parsedSeconds <= 0 {
		return time.Duration(defaultSeconds) * time.Second
	}
	return time.Duration(parsedSeconds) * time.Second
}

/*
MatchedJobsHandler serves personalized matched job feeds and job detail queries.
*/
type MatchedJobsHandler struct {
	DB              *pgxpool.Pool
	CurrencyService *services.CurrencyService
	StatsCache      *MatchedStatsCache
	statsCacheMu    sync.Mutex
}

func (h *MatchedJobsHandler) currencyService() *services.CurrencyService {
	if h.CurrencyService != nil {
		return h.CurrencyService
	}
	return services.NewCurrencyService(h.DB, "")
}

func (h *MatchedJobsHandler) statsCache() *MatchedStatsCache {
	h.statsCacheMu.Lock()
	defer h.statsCacheMu.Unlock()
	if h.StatsCache == nil {
		h.StatsCache = NewMatchedStatsCacheWithStale(resolveStatsCacheTTL(), resolveStatsStaleTTL())
	}
	return h.StatsCache
}

/*
StartMatchedStatsRefresher pre-warms per-user 30-day matched stats on startup and refreshes active user snapshots periodically.
*/
func (h *MatchedJobsHandler) StartMatchedStatsRefresher(ctx context.Context) {
	if h.DB == nil {
		return
	}
	refreshInterval := resolvePositiveSecondsEnv("MATCHED_STATS_REFRESH_SECONDS", 300)
	go func() {
		h.warmActiveUserStats(ctx)
		ticker := time.NewTicker(refreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.warmActiveUserStats(ctx)
			}
		}
	}()
}

func (h *MatchedJobsHandler) warmActiveUserStats(ctx context.Context) {
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := h.DB.Query(queryCtx, `SELECT id::text FROM users ORDER BY created_at DESC LIMIT 10`)
	if err != nil {
		return
	}
	defer rows.Close()

	var userIDs []string
	for rows.Next() {
		var uid string
		if scanErr := rows.Scan(&uid); scanErr == nil && uid != "" {
			userIDs = append(userIDs, uid)
		}
	}
	for _, uid := range userIDs {
		_, _ = h.statsCache().GetOrCompute(uid, 30, true, func() (map[string]interface{}, error) {
			return h.computeMatchedStatsPayload(uid, 30)
		})
	}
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
	SalaryMin         *float64 `json:"salary_min"`
	SalaryMax         *float64 `json:"salary_max"`
	Currency          string   `json:"currency"`
	SalaryPeriod      *string  `json:"salary_period"`
	EmploymentType    *string  `json:"employment_type"`
	JobType           *string  `json:"job_type"`
	IsViewed          bool     `json:"is_viewed"`
	ApplicationStatus string   `json:"application_status"`
	ViewedAt          *string  `json:"viewed_at"`
	IsNew                   bool     `json:"is_new"`
	HasTailoredDocs         bool     `json:"has_tailored_docs"`
	AIModel                 string   `json:"ai_model"`
	WorkModel               string   `json:"work_model"`
	InferredRequiredYoE     *int     `json:"inferred_required_yoe"`
	SalaryMinUSD            *int     `json:"salary_min_usd"`
	SalaryMaxUSD            *int     `json:"salary_max_usd"`
	NotificationCriteriaMet bool     `json:"notification_criteria_met"`
	IsEasyApply             bool     `json:"is_easy_apply"`
	UserFeedback            string   `json:"user_feedback"`
	FeedbackReason          string   `json:"feedback_reason"`
	FeedbackTags            []string `json:"feedback_tags"`
}

/*
MatchedJobsQueryOptions captures all filtering, search, pagination, and projection parameters for BuildMatchedJobsSQL.
*/
type MatchedJobsQueryOptions struct {
	UserID              interface{}
	MinScore            int
	MaxScore            int
	HoursFilter         int
	DaysFilter          int
	MatchScope          string
	RemoteOnly          bool
	ViewedOnly          bool
	UnviewedOnly        bool
	SortBy              string
	ApplicationStatus   string
	SourceParam         string
	SearchQuery         string
	IncludeDescription  bool
	WorkModels          []string
	EmploymentTypes     []string
	Seniorities         []string
	SalaryMin           int
	SalaryCurrency      string
	SalaryPeriod        string
	SalaryMinUSD        int
	CurrencyRates       map[string]float64
	SalaryDisclosedOnly bool
	MaxRequiredYoE      int
	EasyApplyOnly       bool
	TailoredOnly        bool
	CriteriaMetOnly     bool
	Limit               int
	Offset              int
}

func liveAnnualizedSalarySQLExpr(preferMax bool) string {
	usdCol := "COALESCE(NULLIF(j.salary_max_usd, 0), NULLIF(j.salary_min_usd, 0))"
	rawCol := "COALESCE(NULLIF(j.salary_max, 0), NULLIF(j.salary_min, 0), 0)"
	if !preferMax {
		usdCol = "NULLIF(j.salary_min_usd, 0)"
		rawCol = "COALESCE(NULLIF(j.salary_min, 0), NULLIF(j.salary_max, 0), 0)"
	}
	return fmt.Sprintf(`COALESCE(
		%s,
		CASE WHEN %s > 0 THEN
			ROUND(
				(%s)::numeric
				* (CASE
					WHEN NULLIF(LOWER(TRIM(COALESCE(j.salary_period, ''))), '') IS NOT NULL THEN
						CASE LOWER(TRIM(j.salary_period))
							WHEN 'hourly' THEN 2080.0
							WHEN 'hour' THEN 2080.0
							WHEN 'hr' THEN 2080.0
							WHEN 'daily' THEN 260.0
							WHEN 'day' THEN 260.0
							WHEN 'weekly' THEN 52.0
							WHEN 'week' THEN 52.0
							WHEN 'wk' THEN 52.0
							WHEN 'monthly' THEN 12.0
							WHEN 'month' THEN 12.0
							WHEN 'mo' THEN 12.0
							WHEN 'stipend' THEN 12.0
							ELSE 1.0
						END
					WHEN UPPER(COALESCE(NULLIF(TRIM(j.currency), ''), 'USD')) = 'INR' THEN
						CASE WHEN %s <= 2500 THEN 2080.0 WHEN %s < 200000 THEN 12.0 ELSE 1.0 END
					WHEN UPPER(COALESCE(NULLIF(TRIM(j.currency), ''), 'USD')) IN ('USD', 'EUR', 'GBP', 'CAD', 'AUD', 'SGD', 'CHF') THEN
						CASE WHEN %s <= 300 THEN 2080.0 WHEN %s <= 15000 THEN 12.0 ELSE 1.0 END
					ELSE 1.0
				END)
				/ COALESCE(NULLIF(fx.rate_from_usd, 0), 1.0)::numeric
			)::int
		ELSE 0 END
	)`, usdCol, rawCol, rawCol, rawCol, rawCol, rawCol, rawCol)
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

	if len(opts.WorkModels) > 0 {
		var wmConds []string
		for _, rawModel := range opts.WorkModels {
			cleaned := strings.ToLower(strings.TrimSpace(rawModel))
			if cleaned == "" || cleaned == "all" || cleaned == "any" {
				continue
			}
			args = append(args, "%"+cleaned+"%")
			idx := len(args)
			if cleaned == "remote" {
				wmConds = append(wmConds, fmt.Sprintf("(LOWER(COALESCE(j.work_model, '')) LIKE $%d OR j.is_remote = true)", idx))
			} else if cleaned == "onsite" {
				wmConds = append(wmConds, fmt.Sprintf("(LOWER(COALESCE(j.work_model, '')) LIKE $%d OR (COALESCE(j.work_model, '') = '' AND j.is_remote = false))", idx))
			} else {
				wmConds = append(wmConds, fmt.Sprintf("LOWER(COALESCE(j.work_model, '')) LIKE $%d", idx))
			}
		}
		if len(wmConds) > 0 {
			conditions = append(conditions, "("+strings.Join(wmConds, " OR ")+")")
		}
	}

	if len(opts.EmploymentTypes) > 0 {
		var empTypes []string
		for _, rawEmp := range opts.EmploymentTypes {
			cleaned := strings.ToLower(strings.TrimSpace(rawEmp))
			if cleaned != "" && cleaned != "all" {
				empTypes = append(empTypes, cleaned)
			}
		}
		if len(empTypes) > 0 {
			args = append(args, empTypes)
			conditions = append(conditions, fmt.Sprintf("LOWER(COALESCE(j.employment_type, j.job_type, '')) = ANY($%d)", len(args)))
		}
	}

	if len(opts.Seniorities) > 0 {
		var senConds []string
		for _, rawSen := range opts.Seniorities {
			cleaned := strings.ToLower(strings.TrimSpace(rawSen))
			if cleaned != "" && cleaned != "all" {
				args = append(args, "%"+cleaned+"%")
				idx := len(args)
				senConds = append(senConds, fmt.Sprintf("(LOWER(COALESCE(ujm.seniority, '')) LIKE $%d OR LOWER(j.title) LIKE $%d)", idx, idx))
			}
		}
		if len(senConds) > 0 {
			conditions = append(conditions, "("+strings.Join(senConds, " OR ")+")")
		}
	}

	annualizedMaxUSDExpr := liveAnnualizedSalarySQLExpr(true)
	if opts.SalaryDisclosedOnly {
		conditions = append(conditions, "(COALESCE(j.salary_min_usd, j.salary_max_usd, j.salary_min, j.salary_max, 0) > 0)")
	}
	effectiveSalaryMinUSD := opts.SalaryMinUSD
	if opts.SalaryMin > 0 {
		effectiveSalaryMinUSD = services.NormalizeAnnualSalaryToUSD(opts.SalaryMin, opts.SalaryCurrency, opts.SalaryPeriod, opts.CurrencyRates)
	}
	if effectiveSalaryMinUSD > 0 {
		args = append(args, effectiveSalaryMinUSD)
		conditions = append(conditions, fmt.Sprintf("%s >= $%d", annualizedMaxUSDExpr, len(args)))
	}
	if opts.MaxRequiredYoE > 0 {
		args = append(args, opts.MaxRequiredYoE)
		conditions = append(conditions, fmt.Sprintf("(j.inferred_required_yoe IS NULL OR j.inferred_required_yoe <= $%d)", len(args)))
	}
	if opts.EasyApplyOnly {
		conditions = append(conditions, "j.is_easy_apply = true")
	}
	if opts.TailoredOnly {
		conditions = append(conditions, "(EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.user_id = $1 AND rv.job_id = j.id AND rv.status != 'failed') OR EXISTS (SELECT 1 FROM cover_letter_versions clv WHERE clv.user_id = $1 AND clv.job_id = j.id AND clv.status != 'failed'))")
	}
	if opts.CriteriaMetOnly {
		conditions = append(conditions, "COALESCE(ujm.notification_criteria_met, false) = true")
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
			innerOrderBy = fmt.Sprintf("ORDER BY %s DESC, j.scraped_at DESC", annualizedMaxUSDExpr)
			outerOrderBy = "ORDER BY pj.annualized_salary_usd DESC, pj.scraped_at_raw DESC"
		case "yoe_asc":
			innerOrderBy = "ORDER BY COALESCE(j.inferred_required_yoe, 99) ASC, COALESCE(ujm.match_score, 0) DESC, j.scraped_at DESC"
			outerOrderBy = "ORDER BY COALESCE(pj.inferred_required_yoe, 99) ASC, pj.match_score DESC, pj.scraped_at_raw DESC"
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
				j.inferred_required_yoe AS inferred_required_yoe,
				%s AS annualized_salary_usd,
				%s
			%s
			LEFT JOIN user_job_matches ujm ON ujm.job_id = j.id AND ujm.user_id = $1
			LEFT JOIN user_job_views ujv ON ujv.user_id = $1 AND ujv.job_id = j.id
			LEFT JOIN applications app ON app.user_id = $1 AND app.job_id = j.id
			LEFT JOIN currency_exchange_rates fx ON fx.currency_code = UPPER(COALESCE(NULLIF(TRIM(j.currency), ''), 'USD'))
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
			COALESCE(ujm.ai_model, '') AS ai_model,
			COALESCE(NULLIF(j.work_model, ''), CASE WHEN j.is_remote THEN 'remote' ELSE 'onsite' END) AS work_model,
			j.inferred_required_yoe,
			j.salary_min_usd,
			j.salary_max_usd,
			COALESCE(ujm.notification_criteria_met, true) AS notification_criteria_met,
			COALESCE(j.is_easy_apply, false) AS is_easy_apply,
			COALESCE(ujm.user_feedback, '') AS user_feedback,
			COALESCE(ujm.feedback_reason, '') AS feedback_reason,
			COALESCE(ujm.feedback_tags::text, '[]') AS feedback_tags
		FROM paged_jobs pj
		JOIN jobs j ON j.id = pj.job_id
		LEFT JOIN user_job_matches ujm ON ujm.job_id = j.id AND ujm.user_id = $1
		LEFT JOIN companies comp ON j.company_id = comp.id
		%s;
	`, ctePrefix, annualizedMaxUSDExpr, searchRankSelect, fromClause, whereClause, innerOrderBy, limitParamIndex, offsetParamIndex, rawDescSelection, outerOrderBy)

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

	maxYoeParam := c.DefaultQuery("max_yoe", "0")
	maxYoe, maxYoeErr := strconv.Atoi(maxYoeParam)
	if maxYoeErr != nil || maxYoe < 0 {
		maxYoe = 0
	}

	salaryMinUSDParam := c.DefaultQuery("salary_min_usd", "0")
	salaryMinUSD, salErr := strconv.Atoi(salaryMinUSDParam)
	if salErr != nil || salaryMinUSD < 0 {
		salaryMinUSD = 0
	}
	salaryMinParam := c.DefaultQuery("salary_min", "0")
	salaryMinVal, salMinErr := strconv.Atoi(salaryMinParam)
	if salMinErr != nil || salaryMinVal < 0 {
		salaryMinVal = 0
	}
	salaryCurrencyParam := strings.ToUpper(strings.TrimSpace(c.DefaultQuery("salary_currency", "USD")))
	if salaryCurrencyParam == "" {
		salaryCurrencyParam = "USD"
	}
	salaryPeriodParam := strings.ToLower(strings.TrimSpace(c.DefaultQuery("salary_period", "yearly")))
	if salaryPeriodParam == "" {
		salaryPeriodParam = "yearly"
	}

	var fxRates map[string]float64
	if h.DB != nil {
		fxRates = h.currencyService().GetRates(c.Request.Context())
	}

	parseCSVList := func(raw string) []string {
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		parts := strings.Split(raw, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}

	includeDescription := c.DefaultQuery("include_description", "true") != "false"

	query, args := BuildMatchedJobsSQL(MatchedJobsQueryOptions{
		UserID:              userID,
		MinScore:            minScore,
		MaxScore:            maxScore,
		HoursFilter:         hoursFilter,
		DaysFilter:          daysFilter,
		MatchScope:          c.DefaultQuery("match_scope", "all"),
		RemoteOnly:          c.DefaultQuery("remote_only", "false") == "true",
		ViewedOnly:          c.DefaultQuery("viewed_only", "false") == "true",
		UnviewedOnly:        c.DefaultQuery("unviewed_only", "false") == "true",
		SortBy:              c.DefaultQuery("sort_by", "score_desc"),
		ApplicationStatus:   c.DefaultQuery("application_status", "all"),
		SourceParam:         c.DefaultQuery("source", "all"),
		SearchQuery:         strings.TrimSpace(c.DefaultQuery("search", "")),
		IncludeDescription:  includeDescription,
		WorkModels:          parseCSVList(c.DefaultQuery("work_models", "")),
		EmploymentTypes:     parseCSVList(c.DefaultQuery("employment_types", "")),
		Seniorities:         parseCSVList(c.DefaultQuery("seniorities", "")),
		SalaryMin:           salaryMinVal,
		SalaryCurrency:      salaryCurrencyParam,
		SalaryPeriod:        salaryPeriodParam,
		SalaryMinUSD:        salaryMinUSD,
		CurrencyRates:       fxRates,
		SalaryDisclosedOnly: c.DefaultQuery("salary_disclosed_only", "false") == "true",
		MaxRequiredYoE:      maxYoe,
		EasyApplyOnly:       c.DefaultQuery("easy_apply_only", "false") == "true",
		TailoredOnly:        c.DefaultQuery("tailored_only", "false") == "true",
		CriteriaMetOnly:     c.DefaultQuery("criteria_met_only", "false") == "true",
		Limit:               limit,
		Offset:              offset,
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
		var feedbackTagsRaw string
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
			&job.WorkModel,
			&job.InferredRequiredYoE,
			&job.SalaryMinUSD,
			&job.SalaryMaxUSD,
			&job.NotificationCriteriaMet,
			&job.IsEasyApply,
			&job.UserFeedback,
			&job.FeedbackReason,
			&feedbackTagsRaw,
		); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to scan matched job row: " + err.Error()})
			return
		}

		if err := UnmarshalStringJSON(techStackRaw, &job.TechStack); err != nil {
			job.TechStack = []string{}
		}
		if err := UnmarshalStringJSON(feedbackTagsRaw, &job.FeedbackTags); err != nil {
			job.FeedbackTags = []string{}
		}

		if job.SalaryMin == nil && job.SalaryMax == nil {
			salMin, salMax := utils.ExtractSalaryFromText(job.RawDescription)
			if salMin != nil && salMax != nil {
				minFloat := float64(*salMin)
				maxFloat := float64(*salMax)
				job.SalaryMin = &minFloat
				job.SalaryMax = &maxFloat
			}
		}
		populateJobUSDSalariesOnTheFly(&job, fxRates)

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
BuildMatchStatusQueries returns the parameterized-free SQL queries for eligible pending evaluations and LinkedIn jobs blocked by missing descriptions.
*/
func BuildMatchStatusQueries() (string, string) {
	eligiblePendingSQL := `
		SELECT COUNT(*)
		FROM jobs
		WHERE ai_evaluated = false
		  AND scraped_at >= NOW() - INTERVAL '2 days'
		  AND (
			source != 'linkedin'
			OR LENGTH(COALESCE(raw_desc, '')) >= 80
		  );
	`
	missingLinkedInDescSQL := `
		SELECT COUNT(*)
		FROM jobs
		WHERE ai_evaluated = false
		  AND scraped_at >= NOW() - INTERVAL '2 days'
		  AND source = 'linkedin'
		  AND LENGTH(COALESCE(raw_desc, '')) < 80;
	`
	return eligiblePendingSQL, missingLinkedInDescSQL
}

/*
GetMatchStatus checks whether AI matching evaluations are pending or active globally and for the calling user.
*/
func (h *MatchedJobsHandler) GetMatchStatus(c *gin.Context) {
	if h.DB == nil {
		c.JSON(http.StatusOK, gin.H{
			"is_evaluating":              false,
			"pending_count":              0,
			"user_evaluated_count":       0,
			"user_pending_count":         0,
			"linkedin_missing_desc_count": 0,
		})
		return
	}

	eligibleQuery, missingLinkedInQuery := BuildMatchStatusQueries()
	var count int
	queryError := h.DB.QueryRow(c.Request.Context(), eligibleQuery).Scan(&count)

	if queryError != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"is_evaluating": false,
			"pending_count": 0,
			"error":         "Failed to query match engine status",
		})
		return
	}

	linkedInMissingDescCount := 0
	_ = h.DB.QueryRow(c.Request.Context(), missingLinkedInQuery).Scan(&linkedInMissingDescCount)

	userEvaluatedCount := 0
	userPendingCount := count
	if userID, exists := c.Get("user_id"); exists {
		_ = h.DB.QueryRow(
			c.Request.Context(),
			`SELECT COUNT(*) FROM user_job_matches WHERE user_id = $1`,
			userID,
		).Scan(&userEvaluatedCount)
	}

	isEvaluating := count > 0
	c.JSON(http.StatusOK, gin.H{
		"is_evaluating":               isEvaluating,
		"pending_count":               count,
		"user_evaluated_count":        userEvaluatedCount,
		"user_pending_count":          userPendingCount,
		"linkedin_missing_desc_count": linkedInMissingDescCount,
	})
}

/*
GetMatchedJobsStats returns comprehensive ATS-grade analytics and AI calibration metrics for the authenticated user.
*/
func (h *MatchedJobsHandler) GetMatchedJobsStats(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}
	userIDStr := fmt.Sprintf("%v", userID)
	if h.DB == nil {
		c.JSON(http.StatusOK, gin.H{"total_evaluated": 0})
		return
	}

	daysParam, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if daysParam <= 0 || daysParam > 90 {
		daysParam = 30
	}

	forceRefresh := strings.ToLower(strings.TrimSpace(c.Query("refresh"))) == "true"
	statsPayload, computeErr := h.statsCache().GetOrCompute(userIDStr, daysParam, forceRefresh, func() (map[string]interface{}, error) {
		return h.computeMatchedStatsPayload(userIDStr, daysParam)
	})
	if computeErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to compute matched jobs statistics"})
		return
	}

	c.JSON(http.StatusOK, statsPayload)
}

func (h *MatchedJobsHandler) computeMatchedStatsPayload(userIDStr string, daysParam int) (map[string]interface{}, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fxSvc := h.currencyService()
	fxRates := fxSvc.GetRates(ctx)
	calibSvc := services.NewMatchCalibrationService(h.DB)

	userCurrency := "USD"
	userMinSalary := 0
	_ = h.DB.QueryRow(ctx, `SELECT COALESCE(NULLIF(currency, ''), 'USD'), COALESCE(min_salary, 0) FROM user_preferences WHERE user_id = $1`, userIDStr).Scan(&userCurrency, &userMinSalary)

	var totalEvaluated, totalMatched, new24h, new7d int
	var tier90, tier80, tier60, tier35, tierBelow35 int
	var viewedCount, appliedCount, tailoredCount, dismissedCount, easyApplyCount int
	var salaryDisclosedCount, criteriaMetCount int
	var avgScore float64
	var minSalaryUSD, medianSalaryUSD, p75SalaryUSD, maxSalaryUSD int

	var employmentBreakdown []gin.H
	var workModelBreakdown []gin.H
	var experienceBreakdown []gin.H
	var sourceBreakdown []gin.H
	var topCompanies []gin.H
	var conversionByTier []gin.H
	var calibrationSummary services.UserMatchCalibrationSummary

	querySemaphore := make(chan struct{}, 2)
	var wg sync.WaitGroup
	wg.Add(8)

	go func() {
		defer wg.Done()
		querySemaphore <- struct{}{}
		defer func() { <-querySemaphore }()
		_ = h.DB.QueryRow(ctx, `
			WITH base AS (
				SELECT
					COALESCE(ujm.is_ai_matched, false) AS is_ai_matched,
					ujm.match_score,
					COALESCE(ujm.is_dismissed, false) AS is_dismissed,
					COALESCE(ujm.notification_criteria_met, true) AS notification_criteria_met,
					j.scraped_at,
					COALESCE(j.is_easy_apply, false) AS is_easy_apply,
					(ujv.viewed_at IS NOT NULL) AS is_viewed,
					(app.job_id IS NOT NULL) AS is_applied,
					EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.user_id = $1 AND rv.job_id = ujm.job_id AND rv.status != 'failed') AS is_tailored,
					`+liveAnnualizedSalarySQLExpr(false)+` AS ann_min_usd,
					`+liveAnnualizedSalarySQLExpr(true)+` AS ann_max_usd
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				LEFT JOIN user_job_views ujv ON ujv.user_id = ujm.user_id AND ujv.job_id = ujm.job_id
				LEFT JOIN applications app ON app.user_id = ujm.user_id AND app.job_id = ujm.job_id
				LEFT JOIN currency_exchange_rates fx ON fx.currency_code = UPPER(COALESCE(NULLIF(TRIM(j.currency), ''), 'USD'))
				WHERE ujm.user_id = $1
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
			)
			SELECT
				COUNT(*)::int,
				COUNT(*) FILTER (WHERE is_ai_matched)::int,
				COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '24 hours')::int,
				COUNT(*) FILTER (WHERE scraped_at >= NOW() - INTERVAL '7 days')::int,
				COUNT(*) FILTER (WHERE match_score >= 90)::int,
				COUNT(*) FILTER (WHERE match_score >= 80 AND match_score < 90)::int,
				COUNT(*) FILTER (WHERE match_score >= 60 AND match_score < 80)::int,
				COUNT(*) FILTER (WHERE match_score >= 35 AND match_score < 60)::int,
				COUNT(*) FILTER (WHERE match_score < 35)::int,
				COALESCE(ROUND(AVG(match_score), 1), 0)::float8,
				COUNT(*) FILTER (WHERE is_viewed)::int,
				COUNT(*) FILTER (WHERE is_applied)::int,
				COUNT(*) FILTER (WHERE is_tailored)::int,
				COUNT(*) FILTER (WHERE is_dismissed)::int,
				COUNT(*) FILTER (WHERE is_easy_apply)::int,
				COUNT(*) FILTER (WHERE ann_min_usd > 0 OR ann_max_usd > 0)::int,
				COUNT(*) FILTER (WHERE notification_criteria_met)::int,
				COALESCE(MIN(ann_min_usd) FILTER (WHERE ann_min_usd > 0), 0)::int,
				COALESCE(PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY ann_min_usd) FILTER (WHERE ann_min_usd > 0), 0)::int,
				COALESCE(PERCENTILE_CONT(0.75) WITHIN GROUP (ORDER BY ann_max_usd) FILTER (WHERE ann_max_usd > 0), 0)::int,
				COALESCE(MAX(ann_max_usd) FILTER (WHERE ann_max_usd > 0), 0)::int
			FROM base;
		`, userIDStr, strconv.Itoa(daysParam)).Scan(
			&totalEvaluated, &totalMatched, &new24h, &new7d,
			&tier90, &tier80, &tier60, &tier35, &tierBelow35,
			&avgScore, &viewedCount, &appliedCount, &tailoredCount, &dismissedCount, &easyApplyCount,
			&salaryDisclosedCount, &criteriaMetCount,
			&minSalaryUSD, &medianSalaryUSD, &p75SalaryUSD, &maxSalaryUSD,
		)
	}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			rows, err := h.DB.Query(ctx, `
				SELECT COALESCE(NULLIF(LOWER(COALESCE(j.employment_type, j.job_type, '')), ''), 'unspecified') AS emp_type,
				       COUNT(*)::int,
				       COUNT(*) FILTER (WHERE ujm.match_score >= 80)::int,
				       COALESCE(ROUND(AVG(ujm.match_score), 1), 0)::float8,
				       COALESCE(ROUND(AVG(` + liveAnnualizedSalarySQLExpr(false) + `) FILTER (WHERE ` + liveAnnualizedSalarySQLExpr(false) + ` > 0)), 0)::int
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				LEFT JOIN currency_exchange_rates fx ON fx.currency_code = UPPER(COALESCE(NULLIF(TRIM(j.currency), ''), 'USD'))
				WHERE ujm.user_id = $1
				  AND COALESCE(ujm.is_dismissed, false) = false
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
				GROUP BY 1
				ORDER BY COUNT(*) DESC;
			`, userIDStr, strconv.Itoa(daysParam))
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var empType string
				var cnt, eliteCnt, avgSalUSD int
				var avgSc float64
				if scanErr := rows.Scan(&empType, &cnt, &eliteCnt, &avgSc, &avgSalUSD); scanErr == nil {
					employmentBreakdown = append(employmentBreakdown, gin.H{
						"employment_type": empType,
						"count":           cnt,
						"elite_count":     eliteCnt,
						"avg_score":       avgSc,
						"avg_salary_usd":  avgSalUSD,
						"avg_salary_user": services.ConvertCurrencyAmount(float64(avgSalUSD), "USD", userCurrency, fxRates),
					})
				}
			}
		}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			rows, err := h.DB.Query(ctx, `
				SELECT COALESCE(NULLIF(LOWER(j.work_model), ''), CASE WHEN j.is_remote THEN 'remote' ELSE 'onsite' END) AS wm,
				       COUNT(*)::int,
				       COUNT(*) FILTER (WHERE ujm.match_score >= 80)::int,
				       COALESCE(ROUND(AVG(ujm.match_score), 1), 0)::float8
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				WHERE ujm.user_id = $1
				  AND COALESCE(ujm.is_dismissed, false) = false
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
				GROUP BY 1
				ORDER BY COUNT(*) DESC;
			`, userIDStr, strconv.Itoa(daysParam))
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var wm string
				var cnt, eliteCnt int
				var avgSc float64
				if scanErr := rows.Scan(&wm, &cnt, &eliteCnt, &avgSc); scanErr == nil {
					workModelBreakdown = append(workModelBreakdown, gin.H{
						"work_model":  wm,
						"count":       cnt,
						"elite_count": eliteCnt,
						"avg_score":   avgSc,
					})
				}
			}
		}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			rows, err := h.DB.Query(ctx, `
				SELECT CASE
					WHEN j.inferred_required_yoe IS NULL THEN 'unspecified'
					WHEN j.inferred_required_yoe = 0 THEN '0_intern_fresher'
					WHEN j.inferred_required_yoe <= 2 THEN '1_2_entry'
					WHEN j.inferred_required_yoe <= 5 THEN '3_5_mid'
					ELSE '6_plus_senior'
				END AS yoe_band,
				       COUNT(*)::int,
				       COALESCE(ROUND(AVG(ujm.match_score), 1), 0)::float8
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				WHERE ujm.user_id = $1
				  AND COALESCE(ujm.is_dismissed, false) = false
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
				GROUP BY 1
				ORDER BY 1 ASC;
			`, userIDStr, strconv.Itoa(daysParam))
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var band string
				var cnt int
				var avgSc float64
				if scanErr := rows.Scan(&band, &cnt, &avgSc); scanErr == nil {
					experienceBreakdown = append(experienceBreakdown, gin.H{
						"band":      band,
						"count":     cnt,
						"avg_score": avgSc,
					})
				}
			}
		}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			rows, err := h.DB.Query(ctx, `
				SELECT COALESCE(NULLIF(j.source, ''), 'unknown'),
				       COUNT(*)::int,
				       COUNT(*) FILTER (WHERE ujm.match_score >= 80)::int,
				       COALESCE(ROUND(AVG(ujm.match_score), 1), 0)::float8,
				       COUNT(*) FILTER (WHERE app.job_id IS NOT NULL)::int
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				LEFT JOIN applications app ON app.user_id = ujm.user_id AND app.job_id = ujm.job_id
				WHERE ujm.user_id = $1
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
				GROUP BY 1
				ORDER BY COUNT(*) FILTER (WHERE ujm.match_score >= 80) DESC, COUNT(*) DESC
				LIMIT 12;
			`, userIDStr, strconv.Itoa(daysParam))
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var src string
				var cnt, eliteCnt, appCnt int
				var avgSc float64
				if scanErr := rows.Scan(&src, &cnt, &eliteCnt, &avgSc, &appCnt); scanErr == nil {
					sourceBreakdown = append(sourceBreakdown, gin.H{
						"source":        src,
						"count":         cnt,
						"elite_count":   eliteCnt,
						"avg_score":     avgSc,
						"applied_count": appCnt,
					})
				}
			}
		}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			rows, err := h.DB.Query(ctx, `
				SELECT c.name, COUNT(*)::int, COALESCE(ROUND(AVG(ujm.match_score), 1), 0)::float8
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				JOIN companies c ON c.id = j.company_id
				WHERE ujm.user_id = $1
				  AND ujm.match_score >= 70
				  AND COALESCE(ujm.is_dismissed, false) = false
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
				GROUP BY c.name
				ORDER BY COUNT(*) DESC, AVG(ujm.match_score) DESC
				LIMIT 10;
			`, userIDStr, strconv.Itoa(daysParam))
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var name string
				var cnt int
				var avgSc float64
				if scanErr := rows.Scan(&name, &cnt, &avgSc); scanErr == nil {
					topCompanies = append(topCompanies, gin.H{
						"company_name": name,
						"count":        cnt,
						"avg_score":    avgSc,
					})
				}
			}
		}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			rows, err := h.DB.Query(ctx, `
				SELECT CASE
					WHEN ujm.match_score >= 90 THEN '90-100'
					WHEN ujm.match_score >= 80 THEN '80-89'
					WHEN ujm.match_score >= 60 THEN '60-79'
					ELSE 'below_60'
				END AS tier,
				       COUNT(*)::int,
				       COUNT(*) FILTER (WHERE app.job_id IS NOT NULL)::int,
				       COUNT(*) FILTER (WHERE COALESCE(ujm.is_dismissed, false) = true)::int
				FROM user_job_matches ujm
				JOIN jobs j ON j.id = ujm.job_id
				LEFT JOIN applications app ON app.user_id = ujm.user_id AND app.job_id = ujm.job_id
				WHERE ujm.user_id = $1
				  AND j.scraped_at >= NOW() - ($2 || ' days')::interval
				GROUP BY 1;
			`, userIDStr, strconv.Itoa(daysParam))
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var tier string
				var totalCnt, appCnt, disCnt int
				if scanErr := rows.Scan(&tier, &totalCnt, &appCnt, &disCnt); scanErr == nil {
					conversionByTier = append(conversionByTier, gin.H{
						"tier":            tier,
						"total":           totalCnt,
						"applied_count":   appCnt,
						"dismissed_count": disCnt,
					})
				}
			}
		}()

		go func() {
			defer wg.Done()
			querySemaphore <- struct{}{}
			defer func() { <-querySemaphore }()
			calibrationSummary = calibSvc.ComputeUserCalibrationSummary(ctx, userIDStr)
		}()

		wg.Wait()

		if employmentBreakdown == nil {
			employmentBreakdown = []gin.H{}
		}
		if workModelBreakdown == nil {
			workModelBreakdown = []gin.H{}
		}
		if experienceBreakdown == nil {
			experienceBreakdown = []gin.H{}
		}
		if sourceBreakdown == nil {
			sourceBreakdown = []gin.H{}
		}
		if topCompanies == nil {
			topCompanies = []gin.H{}
		}
		if conversionByTier == nil {
			conversionByTier = []gin.H{}
		}

	return map[string]interface{}{
		"window_days":            daysParam,
		"total_evaluated":        totalEvaluated,
		"total_matched":          totalMatched,
		"new_last_24h":           new24h,
		"new_last_7d":            new7d,
		"avg_score":              avgScore,
		"viewed_count":           viewedCount,
		"applied_count":          appliedCount,
		"tailored_count":         tailoredCount,
		"dismissed_count":        dismissedCount,
		"easy_apply_count":       easyApplyCount,
		"salary_disclosed_count": salaryDisclosedCount,
		"criteria_met_count":     criteriaMetCount,
		"score_tiers": gin.H{
			"tier_90_100":   tier90,
			"tier_80_89":    tier80,
			"tier_60_79":    tier60,
			"tier_35_59":    tier35,
			"tier_below_35": tierBelow35,
		},
		"salary_summary": gin.H{
			"user_currency":        userCurrency,
			"user_min_salary":      userMinSalary,
			"disclosed_count":      salaryDisclosedCount,
			"min_usd":              minSalaryUSD,
			"median_usd":           medianSalaryUSD,
			"p75_usd":              p75SalaryUSD,
			"max_usd":              maxSalaryUSD,
			"median_user_currency": services.ConvertCurrencyAmount(float64(medianSalaryUSD), "USD", userCurrency, fxRates),
			"p75_user_currency":    services.ConvertCurrencyAmount(float64(p75SalaryUSD), "USD", userCurrency, fxRates),
		},
		"employment_breakdown":   employmentBreakdown,
		"work_model_breakdown":   workModelBreakdown,
		"experience_breakdown":   experienceBreakdown,
		"source_breakdown":       sourceBreakdown,
		"top_companies":          topCompanies,
		"conversion_by_tier":     conversionByTier,
		"ai_calibration_summary": calibrationSummary,
		"fx_rates":               fxRates,
	}, nil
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
			COALESCE(ujm.ai_model, '') AS ai_model,
			COALESCE(NULLIF(j.work_model, ''), CASE WHEN j.is_remote THEN 'remote' ELSE 'onsite' END) AS work_model,
			j.inferred_required_yoe,
			j.salary_min_usd,
			j.salary_max_usd,
			COALESCE(ujm.notification_criteria_met, true) AS notification_criteria_met,
			COALESCE(j.is_easy_apply, false) AS is_easy_apply,
			COALESCE(ujm.user_feedback, '') AS user_feedback,
			COALESCE(ujm.feedback_reason, '') AS feedback_reason,
			COALESCE(ujm.feedback_tags::text, '[]') AS feedback_tags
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
	var feedbackTagsRaw string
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
		&job.WorkModel,
		&job.InferredRequiredYoE,
		&job.SalaryMinUSD,
		&job.SalaryMaxUSD,
		&job.NotificationCriteriaMet,
		&job.IsEasyApply,
		&job.UserFeedback,
		&job.FeedbackReason,
		&feedbackTagsRaw,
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
	if feedbackTagsRaw != "" {
		_ = UnmarshalStringJSON(feedbackTagsRaw, &job.FeedbackTags)
	}
	if job.FeedbackTags == nil {
		job.FeedbackTags = []string{}
	}
	if h.DB != nil {
		fxRates := services.NewCurrencyService(h.DB, "").GetRates(c.Request.Context())
		populateJobUSDSalariesOnTheFly(&job, fxRates)
	}

	c.JSON(http.StatusOK, gin.H{"data": job})
}

func populateJobUSDSalariesOnTheFly(job *MatchedJobResponse, fxRates map[string]float64) {
	if job == nil {
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(job.Currency))
	if currency == "" {
		currency = "USD"
	}
	period := ""
	if job.SalaryPeriod != nil && strings.TrimSpace(*job.SalaryPeriod) != "" {
		period = strings.TrimSpace(*job.SalaryPeriod)
	} else {
		refVal := 0.0
		if job.SalaryMax != nil && *job.SalaryMax > 0 {
			refVal = *job.SalaryMax
		} else if job.SalaryMin != nil && *job.SalaryMin > 0 {
			refVal = *job.SalaryMin
		}
		if refVal > 0 {
			if currency == "INR" {
				if refVal <= 2500 {
					period = "hourly"
				} else if refVal < 200000 {
					period = "monthly"
				} else {
					period = "yearly"
				}
			} else if currency == "USD" || currency == "EUR" || currency == "GBP" || currency == "CAD" || currency == "AUD" || currency == "SGD" || currency == "CHF" {
				if refVal <= 300 {
					period = "hourly"
				} else if refVal <= 15000 {
					period = "monthly"
				} else {
					period = "yearly"
				}
			} else {
				period = "yearly"
			}
			inferredPeriod := period
			job.SalaryPeriod = &inferredPeriod
		} else {
			period = "yearly"
		}
	}
	if job.SalaryMin != nil && *job.SalaryMin > 0 && (job.SalaryMinUSD == nil || *job.SalaryMinUSD <= 0) {
		usd := services.NormalizeAnnualSalaryFromFloatToUSD(*job.SalaryMin, currency, period, fxRates)
		if usd > 0 {
			job.SalaryMinUSD = &usd
		}
	}
	if job.SalaryMax != nil && *job.SalaryMax > 0 && (job.SalaryMaxUSD == nil || *job.SalaryMaxUSD <= 0) {
		usd := services.NormalizeAnnualSalaryFromFloatToUSD(*job.SalaryMax, currency, period, fxRates)
		if usd > 0 {
			job.SalaryMaxUSD = &usd
		}
	}
}
