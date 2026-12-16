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
PruneExpiredJobs safely backs up URL hashes to seen_job_urls and deletes unreferenced jobs older than RetentionDays in small batches.
*/
func (service *RetentionService) PruneExpiredJobs(ctx context.Context) (int64, error) {
	if service.DB == nil {
		return 0, nil
	}

	retentionDaysText := strconv.Itoa(service.RetentionDays)
	var totalDeleted int64

	for {
		tx, err := service.DB.Begin(ctx)
		if err != nil {
			return totalDeleted, err
		}

		deleteAndArchiveQuery := `
			WITH doomed AS (
				SELECT j.id
				FROM jobs j
				WHERE j.scraped_at < NOW() - ($1 || ' days')::interval
				  AND NOT EXISTS (SELECT 1 FROM applications a WHERE a.job_id = j.id)
				  AND NOT EXISTS (SELECT 1 FROM user_job_views v WHERE v.job_id = j.id)
				  AND NOT EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.job_id = j.id)
				  AND NOT EXISTS (SELECT 1 FROM cover_letter_versions clv WHERE clv.job_id = j.id)
				ORDER BY j.scraped_at ASC
				LIMIT $2
			),
			deleted AS (
				DELETE FROM jobs
				WHERE id IN (SELECT id FROM doomed)
				RETURNING sha256(convert_to(url, 'UTF8')) AS url_hash
			),
			archived AS (
				INSERT INTO seen_job_urls (url_hash)
				SELECT url_hash FROM deleted
				ON CONFLICT (url_hash) DO NOTHING
			)
			SELECT COUNT(*) FROM deleted;
		`
		var deletedBatch int64
		deleteErr := tx.QueryRow(ctx, deleteAndArchiveQuery, retentionDaysText, retentionBatchSize).Scan(&deletedBatch)
		if deleteErr != nil {
			_ = tx.Rollback(ctx)
			return totalDeleted, deleteErr
		}

		if commitErr := tx.Commit(ctx); commitErr != nil {
			return totalDeleted, commitErr
		}

		totalDeleted += deletedBatch
		if deletedBatch < retentionBatchSize {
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
