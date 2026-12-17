package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

/*
UserMatchCalibrationSummary captures behavioral matching feedback statistics derived from a user's job actions.
*/
type UserMatchCalibrationSummary struct {
	EvaluatedCount    int      `json:"evaluated_count"`
	AppliedCount      int      `json:"applied_count"`
	TailoredCount     int      `json:"tailored_count"`
	DismissedCount    int      `json:"dismissed_count"`
	AvgAppliedScore   float64  `json:"avg_applied_score"`
	AvgDismissedScore float64  `json:"avg_dismissed_score"`
	PositiveRoles     []string `json:"positive_roles"`
	PositiveSkills    []string `json:"positive_skills"`
	PreferredModels   []string `json:"preferred_models"`
	DismissedPatterns   []string `json:"dismissed_patterns"`
	DismissedSources    []string `json:"dismissed_sources"`
	GoodFeedbackCount   int      `json:"good_feedback_count"`
	BadFeedbackCount    int      `json:"bad_feedback_count"`
	GoodFeedbackRoles   []string `json:"good_feedback_roles"`
	BadFeedbackPatterns []string `json:"bad_feedback_patterns"`
}

/*
MatchCalibrationService aggregates per-user application, tailoring, and dismissal patterns to calibrate AI scoring.
*/
type MatchCalibrationService struct {
	DB *pgxpool.Pool
}

/*
NewMatchCalibrationService creates a MatchCalibrationService backed by the provided PostgreSQL pool.
*/
func NewMatchCalibrationService(databasePool *pgxpool.Pool) *MatchCalibrationService {
	return &MatchCalibrationService{DB: databasePool}
}

/*
ComputeUserCalibrationSummary builds positive affinity and negative dismissal statistics for a single candidate.
*/
func (service *MatchCalibrationService) ComputeUserCalibrationSummary(ctx context.Context, userID string) UserMatchCalibrationSummary {
	summary := UserMatchCalibrationSummary{
		PositiveRoles:     []string{},
		PositiveSkills:    []string{},
		PreferredModels:   []string{},
		DismissedPatterns:   []string{},
		DismissedSources:    []string{},
		GoodFeedbackRoles:   []string{},
		BadFeedbackPatterns: []string{},
	}
	if service.DB == nil || strings.TrimSpace(userID) == "" {
		return summary
	}

	_ = service.DB.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE app.job_id IS NOT NULL)::int,
			COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.user_id = $1 AND rv.job_id = ujm.job_id))::int,
			COUNT(*) FILTER (WHERE COALESCE(ujm.is_dismissed, false) = true)::int,
			COALESCE(ROUND(AVG(ujm.match_score) FILTER (WHERE app.job_id IS NOT NULL), 1), 0)::float8,
			COALESCE(ROUND(AVG(ujm.match_score) FILTER (WHERE COALESCE(ujm.is_dismissed, false) = true AND ujm.match_score >= 50), 1), 0)::float8,
			COUNT(*) FILTER (WHERE LOWER(COALESCE(ujm.user_feedback, '')) = 'good')::int,
			COUNT(*) FILTER (WHERE LOWER(COALESCE(ujm.user_feedback, '')) = 'bad')::int
		FROM user_job_matches ujm
		LEFT JOIN applications app ON app.user_id = ujm.user_id AND app.job_id = ujm.job_id
		WHERE ujm.user_id = $1
	`, userID).Scan(
		&summary.EvaluatedCount,
		&summary.AppliedCount,
		&summary.TailoredCount,
		&summary.DismissedCount,
		&summary.AvgAppliedScore,
		&summary.AvgDismissedScore,
		&summary.GoodFeedbackCount,
		&summary.BadFeedbackCount,
	)

	positiveRoleRows, roleErr := service.DB.Query(ctx, `
		SELECT j.title
		FROM applications a
		JOIN jobs j ON j.id = a.job_id
		WHERE a.user_id = $1
		GROUP BY j.title
		ORDER BY COUNT(*) DESC, MAX(a.created_at) DESC
		LIMIT 5
	`, userID)
	if roleErr == nil {
		defer positiveRoleRows.Close()
		for positiveRoleRows.Next() {
			var title string
			if scanErr := positiveRoleRows.Scan(&title); scanErr == nil && strings.TrimSpace(title) != "" {
				summary.PositiveRoles = append(summary.PositiveRoles, strings.TrimSpace(title))
			}
		}
	}

	skillRows, skillErr := service.DB.Query(ctx, `
		SELECT tag
		FROM (
			SELECT jsonb_array_elements_text(COALESCE(j.tags_json, '[]'::jsonb)) AS tag
			FROM user_job_matches ujm
			JOIN jobs j ON j.id = ujm.job_id
			LEFT JOIN applications a ON a.user_id = ujm.user_id AND a.job_id = ujm.job_id
			WHERE ujm.user_id = $1
			  AND (a.job_id IS NOT NULL OR EXISTS (SELECT 1 FROM resume_versions rv WHERE rv.user_id = $1 AND rv.job_id = ujm.job_id))
			  AND jsonb_typeof(j.tags_json) = 'array'
		) expanded
		GROUP BY tag
		ORDER BY COUNT(*) DESC
		LIMIT 6
	`, userID)
	if skillErr == nil {
		defer skillRows.Close()
		for skillRows.Next() {
			var skill string
			if scanErr := skillRows.Scan(&skill); scanErr == nil && strings.TrimSpace(skill) != "" {
				summary.PositiveSkills = append(summary.PositiveSkills, strings.TrimSpace(skill))
			}
		}
	}

	modelRows, modelErr := service.DB.Query(ctx, `
		SELECT COALESCE(NULLIF(j.work_model, ''), CASE WHEN j.is_remote THEN 'remote' ELSE 'onsite' END) AS wm
		FROM applications a
		JOIN jobs j ON j.id = a.job_id
		WHERE a.user_id = $1
		GROUP BY 1
		ORDER BY COUNT(*) DESC
		LIMIT 3
	`, userID)
	if modelErr == nil {
		defer modelRows.Close()
		for modelRows.Next() {
			var wm string
			if scanErr := modelRows.Scan(&wm); scanErr == nil && strings.TrimSpace(wm) != "" {
				summary.PreferredModels = append(summary.PreferredModels, strings.TrimSpace(wm))
			}
		}
	}

	dismissRows, dismissErr := service.DB.Query(ctx, `
		SELECT j.title
		FROM user_job_matches ujm
		JOIN jobs j ON j.id = ujm.job_id
		WHERE ujm.user_id = $1
		  AND COALESCE(ujm.is_dismissed, false) = true
		  AND ujm.match_score >= 60
		GROUP BY j.title
		ORDER BY MAX(ujm.evaluated_at) DESC
		LIMIT 5
	`, userID)
	if dismissErr == nil {
		defer dismissRows.Close()
		for dismissRows.Next() {
			var title string
			if scanErr := dismissRows.Scan(&title); scanErr == nil && strings.TrimSpace(title) != "" {
				summary.DismissedPatterns = append(summary.DismissedPatterns, strings.TrimSpace(title))
			}
		}
	}

	dismissSourceRows, dismissSrcErr := service.DB.Query(ctx, `
		SELECT j.source
		FROM user_job_matches ujm
		JOIN jobs j ON j.id = ujm.job_id
		WHERE ujm.user_id = $1
		GROUP BY j.source
		HAVING COUNT(*) >= 10 AND (COUNT(*) FILTER (WHERE COALESCE(ujm.is_dismissed, false) = true)::float / COUNT(*)::float) >= 0.75
		ORDER BY COUNT(*) DESC
		LIMIT 3
	`, userID)
	if dismissSrcErr == nil {
		defer dismissSourceRows.Close()
		for dismissSourceRows.Next() {
			var src string
			if scanErr := dismissSourceRows.Scan(&src); scanErr == nil && strings.TrimSpace(src) != "" {
				summary.DismissedSources = append(summary.DismissedSources, strings.TrimSpace(src))
			}
		}
	}

	goodFeedbackRows, goodErr := service.DB.Query(ctx, `
		SELECT j.title
		FROM user_job_matches ujm
		JOIN jobs j ON j.id = ujm.job_id
		WHERE ujm.user_id = $1
		  AND LOWER(COALESCE(ujm.user_feedback, '')) = 'good'
		ORDER BY COALESCE(ujm.feedback_at, ujm.evaluated_at) DESC
		LIMIT 6
	`, userID)
	if goodErr == nil {
		defer goodFeedbackRows.Close()
		for goodFeedbackRows.Next() {
			var title string
			if scanErr := goodFeedbackRows.Scan(&title); scanErr == nil && strings.TrimSpace(title) != "" {
				summary.GoodFeedbackRoles = append(summary.GoodFeedbackRoles, strings.TrimSpace(title))
			}
		}
	}

	badFeedbackRows, badErr := service.DB.Query(ctx, `
		SELECT CASE
			WHEN COALESCE(TRIM(ujm.feedback_reason), '') <> '' THEN j.title || ' (' || TRIM(ujm.feedback_reason) || ')'
			ELSE j.title
		END
		FROM user_job_matches ujm
		JOIN jobs j ON j.id = ujm.job_id
		WHERE ujm.user_id = $1
		  AND LOWER(COALESCE(ujm.user_feedback, '')) = 'bad'
		ORDER BY COALESCE(ujm.feedback_at, ujm.evaluated_at) DESC
		LIMIT 8
	`, userID)
	if badErr == nil {
		defer badFeedbackRows.Close()
		for badFeedbackRows.Next() {
			var item string
			if scanErr := badFeedbackRows.Scan(&item); scanErr == nil && strings.TrimSpace(item) != "" {
				summary.BadFeedbackPatterns = append(summary.BadFeedbackPatterns, strings.TrimSpace(item))
			}
		}
	}

	return summary
}

/*
FormatCalibrationForPrompt converts behavioral match calibration statistics into a compact prompt section for AI scoring.
*/
func FormatCalibrationForPrompt(summary UserMatchCalibrationSummary) string {
	if summary.AppliedCount == 0 && summary.TailoredCount == 0 && summary.DismissedCount == 0 && summary.GoodFeedbackCount == 0 && summary.BadFeedbackCount == 0 {
		return ""
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("Historical Actions: Applied=%d (avg score %.1f%%), Tailored=%d, Dismissed=%d (avg high-score dismissed %.1f%%), Explicit Good=%d, Explicit Bad=%d.",
		summary.AppliedCount, summary.AvgAppliedScore, summary.TailoredCount, summary.DismissedCount, summary.AvgDismissedScore, summary.GoodFeedbackCount, summary.BadFeedbackCount))

	if len(summary.PositiveRoles) > 0 {
		parts = append(parts, "Roles user acted on (boost similar roles): "+strings.Join(summary.PositiveRoles, ", ")+".")
	}
	if len(summary.GoodFeedbackRoles) > 0 {
		parts = append(parts, "Explicitly rated GOOD matches by user (prioritize similar roles): "+strings.Join(summary.GoodFeedbackRoles, ", ")+".")
	}
	if len(summary.PositiveSkills) > 0 {
		parts = append(parts, "Skills in acted-on jobs: "+strings.Join(summary.PositiveSkills, ", ")+".")
	}
	if len(summary.PreferredModels) > 0 {
		parts = append(parts, "Work arrangements preferred in applications: "+strings.Join(summary.PreferredModels, ", ")+".")
	}
	if len(summary.BadFeedbackPatterns) > 0 {
		parts = append(parts, "Explicitly rated BAD / NOT A FIT by user (strongly down-rank similar roles): "+strings.Join(summary.BadFeedbackPatterns, ", ")+".")
	}
	if len(summary.DismissedPatterns) > 0 {
		parts = append(parts, "Previously dismissed despite high score (score conservatively unless unusually strong fit): "+strings.Join(summary.DismissedPatterns, ", ")+".")
	}
	if len(summary.DismissedSources) > 0 {
		parts = append(parts, "Low-conversion sources for this user: "+strings.Join(summary.DismissedSources, ", ")+".")
	}

	return strings.Join(parts, "\n")
}
