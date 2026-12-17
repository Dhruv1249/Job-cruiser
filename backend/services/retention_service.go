package services

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const DefaultJobRetentionDays = 30
const retentionBatchSize = 5000

/*
RetentionService prunes expired unreferenced job listings while preserving permanent URL deduplication hashes.
*/
type RetentionService struct {
	DB            *pgxpool.Pool
	RetentionDays int
}

/*
ResolveJobRetentionDays parses JOB_RETENTION_DAYS from the environment, falling back to DefaultJobRetentionDays.
*/
func ResolveJobRetentionDays() int {
	rawValue := strings.TrimSpace(os.Getenv("JOB_RETENTION_DAYS"))
	if rawValue == "" {
		return DefaultJobRetentionDays
	}
	parsed, err := strconv.Atoi(rawValue)
	if err != nil || parsed <= 0 {
		return DefaultJobRetentionDays
	}
	return parsed
}

/*
NewRetentionService creates a RetentionService configured with the active retention window.
*/
func NewRetentionService(db *pgxpool.Pool) *RetentionService {
	return &RetentionService{
		DB:            db,
		RetentionDays: ResolveJobRetentionDays(),
	}
}

/*
BackfillArchivedStatsFromHistory reconstructs pre-retention lifetime source, company, and daily stats from scraper_runs and seen_job_urls once.
*/
func (service *RetentionService) BackfillArchivedStatsFromHistory(ctx context.Context) error {
	if service.DB == nil {
		return nil
	}

	var existingCount int
	if err := service.DB.QueryRow(ctx, `SELECT COUNT(*) FROM scraper_archived_global_stats`).Scan(&existingCount); err != nil {
		return err
	}
	if existingCount > 0 {
		return nil
	}

	var seenTotal, activeTotal int64
	if err := service.DB.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM seen_job_urls), (SELECT COUNT(*) FROM jobs)`).Scan(&seenTotal, &activeTotal); err != nil {
		return err
	}

	historicalDeleted := seenTotal - activeTotal
	if historicalDeleted < 0 {
		historicalDeleted = 0
	}

	tx, err := service.DB.Begin(ctx)
	if err != nil {
		return err
	}

	if historicalDeleted > 0 {
		_, sourceErr := tx.Exec(ctx, `
			WITH run_sources AS (
				SELECT kv.key AS source,
				       COALESCE(SUM(CASE WHEN (kv.value->>'jobs_added') ~ '^\d+$' THEN (kv.value->>'jobs_added')::bigint ELSE 0 END), 0) AS run_total
				FROM scraper_runs r
				CROSS JOIN LATERAL jsonb_each(r.sources_hit) AS kv
				WHERE jsonb_typeof(r.sources_hit) = 'object'
				GROUP BY kv.key
			),
			active_sources AS (
				SELECT source,
				       COUNT(*)::bigint AS active_total,
				       COUNT(*) FILTER (WHERE is_remote = true)::bigint AS active_remote
				FROM jobs
				GROUP BY source
			),
			combined AS (
				SELECT rs.source,
				       GREATEST(0, rs.run_total - COALESCE(a.active_total, 0)) AS est_archived,
				       CASE WHEN COALESCE(a.active_total, 0) > 0 THEN (a.active_remote::float8 / a.active_total::float8) ELSE 0.2 END AS remote_ratio
				FROM run_sources rs
				LEFT JOIN active_sources a ON a.source = rs.source
			),
			totals AS (
				SELECT COALESCE(NULLIF(SUM(est_archived), 0), 1) AS sum_est FROM combined
			),
			scaled AS (
				SELECT c.source,
				       ROUND(c.est_archived::numeric * $1::numeric / t.sum_est::numeric)::bigint AS total_jobs,
				       c.remote_ratio
				FROM combined c
				CROSS JOIN totals t
				WHERE c.est_archived > 0
			)
			INSERT INTO scraper_archived_source_stats (source, total_jobs, remote_jobs, onsite_jobs)
			SELECT source,
			       total_jobs,
			       ROUND(total_jobs * remote_ratio)::bigint,
			       GREATEST(0, total_jobs - ROUND(total_jobs * remote_ratio)::bigint)
			FROM scaled
			WHERE total_jobs > 0
			ON CONFLICT (source) DO NOTHING;
		`, historicalDeleted)
		if sourceErr != nil {
			_ = tx.Rollback(ctx)
			return sourceErr
		}

		_, companyErr := tx.Exec(ctx, `
			WITH run_companies AS (
				SELECT TRIM(elem->>'company_name') AS company_name,
				       COALESCE(SUM(CASE WHEN (elem->>'jobs_added') ~ '^\d+$' THEN (elem->>'jobs_added')::bigint ELSE 0 END), 0) AS run_total
				FROM scraper_runs r
				CROSS JOIN LATERAL jsonb_array_elements(r.companies_hit) AS elem
				WHERE jsonb_typeof(r.companies_hit) = 'array'
				  AND COALESCE(TRIM(elem->>'company_name'), '') <> ''
				GROUP BY TRIM(elem->>'company_name')
			),
			active_companies AS (
				SELECT c.name AS company_name, COUNT(j.id)::bigint AS active_total
				FROM companies c
				JOIN jobs j ON j.company_id = c.id
				GROUP BY c.name
			)
			INSERT INTO scraper_archived_company_stats (company_name, total_jobs)
			SELECT rc.company_name,
			       GREATEST(0, rc.run_total - COALESCE(ac.active_total, 0))
			FROM run_companies rc
			LEFT JOIN active_companies ac ON ac.company_name = rc.company_name
			WHERE rc.run_total > COALESCE(ac.active_total, 0)
			ON CONFLICT (company_name) DO NOTHING;
		`)
		if companyErr != nil {
			_ = tx.Rollback(ctx)
			return companyErr
		}

		_, dailyErr := tx.Exec(ctx, `
			INSERT INTO scraper_archived_daily_stats (scrape_date, jobs_count)
			SELECT started_at::date, COALESCE(SUM(jobs_added), 0)::bigint
			FROM scraper_runs
			WHERE started_at::date < COALESCE((SELECT MIN(scraped_at)::date FROM jobs), CURRENT_DATE)
			GROUP BY started_at::date
			HAVING COALESCE(SUM(jobs_added), 0) > 0
			ON CONFLICT (scrape_date) DO NOTHING;
		`)
		if dailyErr != nil {
			_ = tx.Rollback(ctx)
			return dailyErr
		}
	}

	_, globalErr := tx.Exec(ctx, `
		INSERT INTO scraper_archived_global_stats (id, total_jobs, remote_jobs)
		VALUES (
			1,
			$1,
			COALESCE((SELECT SUM(remote_jobs) FROM scraper_archived_source_stats), 0)
		)
		ON CONFLICT (id) DO NOTHING;
	`, historicalDeleted)
	if globalErr != nil {
		_ = tx.Rollback(ctx)
		return globalErr
	}

	return tx.Commit(ctx)
}

/*
PruneExpiredJobs archives lifetime statistics and URL hashes atomically before deleting unreferenced jobs older than RetentionDays.
*/
func (service *RetentionService) PruneExpiredJobs(ctx context.Context) (int64, error) {
	if service.DB == nil {
		return 0, nil
	}

	_ = service.BackfillArchivedStatsFromHistory(ctx)

	retentionDaysText := strconv.Itoa(service.RetentionDays)
	var totalDeleted int64

	for {
		tx, err := service.DB.Begin(ctx)
		if err != nil {
			return totalDeleted, err
		}

		if _, tmpErr := tx.Exec(ctx, `
			CREATE TEMP TABLE tmp_doomed ON COMMIT DROP AS
			SELECT j.id,
			       COALESCE(NULLIF(j.source, ''), 'unknown') AS source,
			       COALESCE(j.is_remote, false) AS is_remote,
			       j.scraped_at::date AS scrape_date,
			       COALESCE(NULLIF(c.name, ''), '') AS company_name,
			       sha256(convert_to(j.url, 'UTF8')) AS url_hash
			FROM jobs j
			LEFT JOIN companies c ON c.id = j.company_id
			WHERE j.scraped_at < NOW() - ($1 || ' days')::interval
			  AND NOT EXISTS (SELECT 1 FROM applications a WHERE a.job_id = j.id)
			  AND NOT EXISTS (SELECT 1 FROM user_job_views v WHERE v.job_id = j.id)
			  AND NOT EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.job_id = j.id)
			  AND NOT EXISTS (SELECT 1 FROM cover_letter_versions clv WHERE clv.job_id = j.id)
			ORDER BY j.scraped_at ASC
			LIMIT $2;
		`, retentionDaysText, retentionBatchSize); tmpErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, tmpErr
		}

		var batchCount int64
		if countErr := tx.QueryRow(ctx, `SELECT COUNT(*) FROM tmp_doomed`).Scan(&batchCount); countErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, countErr
		}
		if batchCount == 0 {
			_ = tx.Rollback(ctx)
			break
		}

		if _, globalErr := tx.Exec(ctx, `
			WITH match_agg AS (
				SELECT COUNT(*)::bigint AS evaluated_cnt,
				       COUNT(*) FILTER (WHERE m.match_score >= 90)::bigint AS t90,
				       COUNT(*) FILTER (WHERE m.match_score >= 80 AND m.match_score < 90)::bigint AS t80,
				       COUNT(*) FILTER (WHERE m.match_score >= 60 AND m.match_score < 80)::bigint AS t60,
				       COUNT(*) FILTER (WHERE m.match_score < 60)::bigint AS tb60,
				       COALESCE(SUM(m.match_score), 0)::bigint AS score_sum
				FROM user_job_matches m
				JOIN tmp_doomed d ON d.id = m.job_id
			),
			job_agg AS (
				SELECT COUNT(*)::bigint AS total_cnt,
				       COUNT(*) FILTER (WHERE is_remote)::bigint AS remote_cnt
				FROM tmp_doomed
			)
			INSERT INTO scraper_archived_global_stats (id, total_jobs, remote_jobs, evaluated_jobs, tier_90_100, tier_80_89, tier_60_79, tier_below_60, score_sum, updated_at)
			SELECT 1, j.total_cnt, j.remote_cnt, m.evaluated_cnt, m.t90, m.t80, m.t60, m.tb60, m.score_sum, CURRENT_TIMESTAMP
			FROM job_agg j CROSS JOIN match_agg m
			ON CONFLICT (id) DO UPDATE SET
				total_jobs = scraper_archived_global_stats.total_jobs + EXCLUDED.total_jobs,
				remote_jobs = scraper_archived_global_stats.remote_jobs + EXCLUDED.remote_jobs,
				evaluated_jobs = scraper_archived_global_stats.evaluated_jobs + EXCLUDED.evaluated_jobs,
				tier_90_100 = scraper_archived_global_stats.tier_90_100 + EXCLUDED.tier_90_100,
				tier_80_89 = scraper_archived_global_stats.tier_80_89 + EXCLUDED.tier_80_89,
				tier_60_79 = scraper_archived_global_stats.tier_60_79 + EXCLUDED.tier_60_79,
				tier_below_60 = scraper_archived_global_stats.tier_below_60 + EXCLUDED.tier_below_60,
				score_sum = scraper_archived_global_stats.score_sum + EXCLUDED.score_sum,
				updated_at = CURRENT_TIMESTAMP;
		`); globalErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, globalErr
		}

		if _, srcErr := tx.Exec(ctx, `
			WITH job_src AS (
				SELECT source,
				       COUNT(*)::bigint AS total_cnt,
				       COUNT(*) FILTER (WHERE is_remote)::bigint AS remote_cnt,
				       COUNT(*) FILTER (WHERE NOT is_remote)::bigint AS onsite_cnt
				FROM tmp_doomed
				GROUP BY source
			),
			match_src AS (
				SELECT d.source,
				       COUNT(m.job_id)::bigint AS evaluated_cnt,
				       COUNT(*) FILTER (WHERE m.match_score >= 80)::bigint AS elite_cnt,
				       COUNT(*) FILTER (WHERE m.match_score >= 60 AND m.match_score < 80)::bigint AS good_cnt,
				       COUNT(*) FILTER (WHERE m.match_score < 60)::bigint AS low_cnt,
				       COALESCE(SUM(m.match_score), 0)::bigint AS score_sum
				FROM tmp_doomed d
				JOIN user_job_matches m ON m.job_id = d.id
				GROUP BY d.source
			)
			INSERT INTO scraper_archived_source_stats (source, total_jobs, remote_jobs, onsite_jobs, evaluated_jobs, elite_matches, good_matches, low_matches, score_sum, updated_at)
			SELECT js.source,
			       js.total_cnt,
			       js.remote_cnt,
			       js.onsite_cnt,
			       COALESCE(ms.evaluated_cnt, 0),
			       COALESCE(ms.elite_cnt, 0),
			       COALESCE(ms.good_cnt, 0),
			       COALESCE(ms.low_cnt, 0),
			       COALESCE(ms.score_sum, 0),
			       CURRENT_TIMESTAMP
			FROM job_src js
			LEFT JOIN match_src ms ON ms.source = js.source
			ON CONFLICT (source) DO UPDATE SET
				total_jobs = scraper_archived_source_stats.total_jobs + EXCLUDED.total_jobs,
				remote_jobs = scraper_archived_source_stats.remote_jobs + EXCLUDED.remote_jobs,
				onsite_jobs = scraper_archived_source_stats.onsite_jobs + EXCLUDED.onsite_jobs,
				evaluated_jobs = scraper_archived_source_stats.evaluated_jobs + EXCLUDED.evaluated_jobs,
				elite_matches = scraper_archived_source_stats.elite_matches + EXCLUDED.elite_matches,
				good_matches = scraper_archived_source_stats.good_matches + EXCLUDED.good_matches,
				low_matches = scraper_archived_source_stats.low_matches + EXCLUDED.low_matches,
				score_sum = scraper_archived_source_stats.score_sum + EXCLUDED.score_sum,
				updated_at = CURRENT_TIMESTAMP;
		`); srcErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, srcErr
		}

		if _, compErr := tx.Exec(ctx, `
			INSERT INTO scraper_archived_company_stats (company_name, total_jobs, updated_at)
			SELECT company_name, COUNT(*)::bigint, CURRENT_TIMESTAMP
			FROM tmp_doomed
			WHERE company_name <> ''
			GROUP BY company_name
			ON CONFLICT (company_name) DO UPDATE SET
				total_jobs = scraper_archived_company_stats.total_jobs + EXCLUDED.total_jobs,
				updated_at = CURRENT_TIMESTAMP;
		`); compErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, compErr
		}

		if _, dailyErr := tx.Exec(ctx, `
			INSERT INTO scraper_archived_daily_stats (scrape_date, jobs_count, updated_at)
			SELECT scrape_date, COUNT(*)::bigint, CURRENT_TIMESTAMP
			FROM tmp_doomed
			GROUP BY scrape_date
			ON CONFLICT (scrape_date) DO UPDATE SET
				jobs_count = scraper_archived_daily_stats.jobs_count + EXCLUDED.jobs_count,
				updated_at = CURRENT_TIMESTAMP;
		`); dailyErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, dailyErr
		}

		if _, urlErr := tx.Exec(ctx, `
			INSERT INTO seen_job_urls (url_hash)
			SELECT url_hash FROM tmp_doomed
			ON CONFLICT (url_hash) DO NOTHING;
		`); urlErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, urlErr
		}

		if _, delErr := tx.Exec(ctx, `DELETE FROM jobs WHERE id IN (SELECT id FROM tmp_doomed);`); delErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, delErr
		}

		if commitErr := tx.Commit(ctx); commitErr != nil {
			return totalDeleted, commitErr
		}

		totalDeleted += batchCount
		if batchCount < retentionBatchSize {
			break
		}
	}

	return totalDeleted, nil
}

/*
StartBackgroundRetentionScheduler runs an initial pruning pass after startup and repeats every 24 hours.
*/
func (service *RetentionService) StartBackgroundRetentionScheduler(ctx context.Context) {
	go func() {
		deletedCount, err := service.PruneExpiredJobs(ctx)
		if err != nil {
			log.Printf("[RetentionService] Initial prune error: %v", err)
		} else if deletedCount > 0 {
			log.Printf("[RetentionService] Initial prune removed %d expired jobs (keeping URL hashes in seen_job_urls).", deletedCount)
		}

		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				batchDeleted, pruneErr := service.PruneExpiredJobs(ctx)
				if pruneErr != nil {
					log.Printf("[RetentionService] Scheduled prune error: %v", pruneErr)
				} else if batchDeleted > 0 {
					log.Printf("[RetentionService] Scheduled prune removed %d expired jobs.", batchDeleted)
				}
			}
		}
	}()
}
