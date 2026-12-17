package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

/*
NegativeFeedbackCandidate describes a dismissed or downvoted job alongside candidate constraints for dimension attribution.
*/
type NegativeFeedbackCandidate struct {
	Title              string
	Location           string
	IsRemote           bool
	EmploymentType     string
	RequiredYoE        *int
	SalaryMaxUSD       *int
	CandidateCountry   string
	PreferredLocations []string
	CandidateYoE       int
	MinSalaryUSD       int
	TargetEmpTypes     []string
	ExplicitTags       []string
	ExplicitReason     string
	JobSummarySnippet  string
}

/*
NegativeFeedbackBuckets separates rejected listings into constraint-only rejections vs role/domain mismatches and custom reasons.
*/
type NegativeFeedbackBuckets struct {
	Location       []string
	YoE            []string
	Salary         []string
	EmploymentType []string
	RoleDomain     []string
	Other          []string
}

/*
UserMatchCalibrationSummary captures behavioral matching feedback statistics derived from a user's job actions.
*/
type UserMatchCalibrationSummary struct {
	EvaluatedCount           int      `json:"evaluated_count"`
	AppliedCount             int      `json:"applied_count"`
	TailoredCount            int      `json:"tailored_count"`
	DismissedCount           int      `json:"dismissed_count"`
	AvgAppliedScore          float64  `json:"avg_applied_score"`
	AvgDismissedScore        float64  `json:"avg_dismissed_score"`
	PositiveRoles            []string `json:"positive_roles"`
	PositiveSkills           []string `json:"positive_skills"`
	PreferredModels          []string `json:"preferred_models"`
	DismissedPatterns        []string `json:"dismissed_patterns"`
	DismissedSources         []string `json:"dismissed_sources"`
	GoodFeedbackCount        int      `json:"good_feedback_count"`
	BadFeedbackCount         int      `json:"bad_feedback_count"`
	GoodFeedbackRoles        []string `json:"good_feedback_roles"`
	BadFeedbackPatterns      []string `json:"bad_feedback_patterns"`
	LocationRejections       []string `json:"location_rejections"`
	YoERejections            []string `json:"yoe_rejections"`
	SalaryRejections         []string `json:"salary_rejections"`
	EmploymentTypeRejections []string `json:"employment_type_rejections"`
	RoleDomainRejections     []string `json:"role_domain_rejections"`
	OtherRejections          []string `json:"other_rejections"`
}

func buildCompactJDSnippet(summaryText, rawDesc string) string {
	candidate := strings.TrimSpace(summaryText)
	if candidate == "" {
		candidate = strings.TrimSpace(rawDesc)
	}
	if candidate == "" {
		return ""
	}
	collapsed := strings.Join(strings.Fields(candidate), " ")
	if len(collapsed) > 140 {
		return strings.TrimSpace(collapsed[:137]) + "..."
	}
	return collapsed
}

/*
ClassifyNegativeJobFeedback attributes a dismissed or downvoted listing to specific constraint dimensions or role/domain mismatch.
*/
func ClassifyNegativeJobFeedback(item NegativeFeedbackCandidate) NegativeFeedbackBuckets {
	buckets := NegativeFeedbackBuckets{}
	cleanTitle := strings.TrimSpace(item.Title)
	if cleanTitle == "" {
		return buckets
	}

	reasonSuffix := ""
	if strings.TrimSpace(item.ExplicitReason) != "" {
		reasonSuffix = " — " + strings.TrimSpace(item.ExplicitReason)
	}
	jdSuffix := ""
	if cleanSnippet := buildCompactJDSnippet(item.JobSummarySnippet, ""); cleanSnippet != "" {
		jdSuffix = " [JD: " + cleanSnippet + "]"
	}

	if len(item.ExplicitTags) > 0 {
		for _, rawTag := range item.ExplicitTags {
			switch strings.ToLower(strings.TrimSpace(rawTag)) {
			case "location":
				loc := strings.TrimSpace(item.Location)
				if loc == "" {
					loc = "Location mismatch"
				}
				buckets.Location = append(buckets.Location, fmt.Sprintf("%s [%s%s]", cleanTitle, loc, reasonSuffix))
			case "yoe":
				if item.RequiredYoE != nil && *item.RequiredYoE > 0 {
					buckets.YoE = append(buckets.YoE, fmt.Sprintf("%s [Requires %d YoE%s]", cleanTitle, *item.RequiredYoE, reasonSuffix))
				} else {
					buckets.YoE = append(buckets.YoE, fmt.Sprintf("%s [Experience requirement%s]", cleanTitle, reasonSuffix))
				}
			case "salary":
				if item.SalaryMaxUSD != nil && *item.SalaryMaxUSD > 0 {
					buckets.Salary = append(buckets.Salary, fmt.Sprintf("%s [$%dk USD/yr%s]", cleanTitle, *item.SalaryMaxUSD/1000, reasonSuffix))
				} else {
					buckets.Salary = append(buckets.Salary, fmt.Sprintf("%s [Compensation below target%s]", cleanTitle, reasonSuffix))
				}
			case "employment_type":
				emp := strings.TrimSpace(item.EmploymentType)
				if emp == "" {
					emp = "employment type mismatch"
				}
				buckets.EmploymentType = append(buckets.EmploymentType, fmt.Sprintf("%s [%s%s]", cleanTitle, emp, reasonSuffix))
			case "role_domain", "stack":
				buckets.RoleDomain = append(buckets.RoleDomain, cleanTitle+reasonSuffix+jdSuffix)
			case "other":
				buckets.Other = append(buckets.Other, cleanTitle+reasonSuffix+jdSuffix)
			}
		}
		return buckets
	}

	cleanEmp := strings.ToLower(strings.TrimSpace(item.EmploymentType))
	if cleanEmp != "" && len(item.TargetEmpTypes) > 0 {
		matchedEmp := false
		for _, target := range item.TargetEmpTypes {
			t := strings.ToLower(strings.TrimSpace(target))
			if t == cleanEmp || t == "all" || t == "any" {
				matchedEmp = true
				break
			}
		}
		if !matchedEmp {
			buckets.EmploymentType = append(buckets.EmploymentType, fmt.Sprintf("%s [%s%s]", cleanTitle, cleanEmp, reasonSuffix))
			return buckets
		}
	}

	if item.RequiredYoE != nil && *item.RequiredYoE > item.CandidateYoE+2 {
		buckets.YoE = append(buckets.YoE, fmt.Sprintf("%s [Requires %d YoE%s]", cleanTitle, *item.RequiredYoE, reasonSuffix))
		return buckets
	}

	if item.MinSalaryUSD > 0 && item.SalaryMaxUSD != nil && *item.SalaryMaxUSD > 0 && *item.SalaryMaxUSD < item.MinSalaryUSD {
		buckets.Salary = append(buckets.Salary, fmt.Sprintf("%s [$%dk USD/yr%s]", cleanTitle, *item.SalaryMaxUSD/1000, reasonSuffix))
		return buckets
	}

	if !item.IsRemote && strings.TrimSpace(item.CandidateCountry) != "" && strings.TrimSpace(item.Location) != "" {
		lowerLoc := strings.ToLower(item.Location)
		lowerCountry := strings.ToLower(strings.TrimSpace(item.CandidateCountry))
		locationAllowed := strings.Contains(lowerLoc, lowerCountry) || strings.Contains(lowerLoc, "remote")
		if !locationAllowed {
			for _, prefLoc := range item.PreferredLocations {
				cleanPref := strings.ToLower(strings.TrimSpace(prefLoc))
				if cleanPref != "" && cleanPref != "any location" && cleanPref != "global remote" && strings.Contains(lowerLoc, cleanPref) {
					locationAllowed = true
					break
				}
			}
		}
		if !locationAllowed {
			buckets.Location = append(buckets.Location, fmt.Sprintf("%s [%s%s]", cleanTitle, strings.TrimSpace(item.Location), reasonSuffix))
			return buckets
		}
	}

	if reasonSuffix != "" {
		buckets.Other = append(buckets.Other, cleanTitle+reasonSuffix+jdSuffix)
		return buckets
	}

	buckets.RoleDomain = append(buckets.RoleDomain, cleanTitle+jdSuffix)
	return buckets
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
		PositiveRoles:            []string{},
		PositiveSkills:           []string{},
		PreferredModels:          []string{},
		DismissedPatterns:        []string{},
		DismissedSources:         []string{},
		GoodFeedbackRoles:        []string{},
		BadFeedbackPatterns:      []string{},
		LocationRejections:       []string{},
		YoERejections:            []string{},
		SalaryRejections:         []string{},
		EmploymentTypeRejections: []string{},
		RoleDomainRejections:     []string{},
		OtherRejections:          []string{},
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
		SELECT j.title,
		       COALESCE(NULLIF(TRIM(j.summary), ''), LEFT(REGEXP_REPLACE(COALESCE(j.raw_desc, ''), '\s+', ' ', 'g'), 220))
		FROM user_job_matches ujm
		JOIN jobs j ON j.id = ujm.job_id
		WHERE ujm.user_id = $1
		  AND LOWER(COALESCE(ujm.user_feedback, '')) = 'good'
		ORDER BY COALESCE(ujm.feedback_at, ujm.evaluated_at) DESC
		LIMIT 5
	`, userID)
	if goodErr == nil {
		defer goodFeedbackRows.Close()
		for goodFeedbackRows.Next() {
			var title, jdContext string
			if scanErr := goodFeedbackRows.Scan(&title, &jdContext); scanErr == nil && strings.TrimSpace(title) != "" {
				entry := strings.TrimSpace(title)
				if snippet := buildCompactJDSnippet(jdContext, ""); snippet != "" {
					entry = fmt.Sprintf("%s [JD: %s]", entry, snippet)
				}
				summary.GoodFeedbackRoles = append(summary.GoodFeedbackRoles, entry)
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

	var candCountry, candCur, candPeriod string
	var candYoE, candMinSalary int
	var prefLocsJSON, targetEmpJSON []byte
	_ = service.DB.QueryRow(ctx, `
		SELECT COALESCE(up.country, ''),
		       COALESCE(up.target_locations, '[]'::jsonb),
		       COALESCE(up.years_of_experience, 0),
		       COALESCE(up.min_salary, 0),
		       COALESCE(NULLIF(up.currency, ''), 'USD'),
		       COALESCE(NULLIF(up.preferred_salary_period, ''), 'yearly'),
		       COALESCE(up.target_employment_types, '[]'::jsonb)
		FROM user_preferences up
		WHERE up.user_id = $1
	`, userID).Scan(&candCountry, &prefLocsJSON, &candYoE, &candMinSalary, &candCur, &candPeriod, &targetEmpJSON)

	var prefLocs, targetEmpTypes []string
	_ = json.Unmarshal(prefLocsJSON, &prefLocs)
	_ = json.Unmarshal(targetEmpJSON, &targetEmpTypes)

	candMinSalaryUSD := 0
	if candMinSalary > 0 {
		fxRates := NewCurrencyService(service.DB, "").GetRates(ctx)
		candMinSalaryUSD = NormalizeAnnualSalaryToUSD(candMinSalary, candCur, candPeriod, fxRates)
	}

	rejectedRows, rejectedErr := service.DB.Query(ctx, `
		SELECT j.title,
		       COALESCE(j.location, ''),
		       COALESCE(j.is_remote, false),
		       COALESCE(j.employment_type, j.job_type, ''),
		       j.inferred_required_yoe,
		       COALESCE(NULLIF(j.salary_max_usd, 0), j.salary_min_usd),
		       COALESCE(ujm.feedback_tags, '[]'::jsonb),
		       COALESCE(ujm.feedback_reason, ''),
		       COALESCE(NULLIF(TRIM(j.summary), ''), LEFT(REGEXP_REPLACE(COALESCE(j.raw_desc, ''), '\s+', ' ', 'g'), 220))
		FROM user_job_matches ujm
		JOIN jobs j ON j.id = ujm.job_id
		WHERE ujm.user_id = $1
		  AND (LOWER(COALESCE(ujm.user_feedback, '')) = 'bad' OR (COALESCE(ujm.is_dismissed, false) = true AND ujm.match_score >= 50))
		ORDER BY COALESCE(ujm.feedback_at, ujm.evaluated_at) DESC
		LIMIT 20
	`, userID)
	if rejectedErr == nil {
		defer rejectedRows.Close()
		appendUniqueCap := func(dst []string, items []string) []string {
			seen := make(map[string]struct{}, len(dst))
			for _, v := range dst {
				seen[v] = struct{}{}
			}
			for _, item := range items {
				if len(dst) >= 5 {
					break
				}
				if _, exists := seen[item]; !exists {
					seen[item] = struct{}{}
					dst = append(dst, item)
				}
			}
			return dst
		}
		for rejectedRows.Next() {
			var title, loc, empType, reason, jdSnippet string
			var isRem bool
			var reqYoE, salMaxUSD *int
			var tagsJSON []byte
			if scanErr := rejectedRows.Scan(&title, &loc, &isRem, &empType, &reqYoE, &salMaxUSD, &tagsJSON, &reason, &jdSnippet); scanErr != nil {
				continue
			}
			var tags []string
			_ = json.Unmarshal(tagsJSON, &tags)
			buckets := ClassifyNegativeJobFeedback(NegativeFeedbackCandidate{
				Title:              title,
				Location:           loc,
				IsRemote:           isRem,
				EmploymentType:     empType,
				RequiredYoE:        reqYoE,
				SalaryMaxUSD:       salMaxUSD,
				CandidateCountry:   candCountry,
				PreferredLocations: prefLocs,
				CandidateYoE:       candYoE,
				MinSalaryUSD:       candMinSalaryUSD,
				TargetEmpTypes:     targetEmpTypes,
				ExplicitTags:       tags,
				ExplicitReason:     reason,
				JobSummarySnippet:  jdSnippet,
			})
			summary.LocationRejections = appendUniqueCap(summary.LocationRejections, buckets.Location)
			summary.YoERejections = appendUniqueCap(summary.YoERejections, buckets.YoE)
			summary.SalaryRejections = appendUniqueCap(summary.SalaryRejections, buckets.Salary)
			summary.EmploymentTypeRejections = appendUniqueCap(summary.EmploymentTypeRejections, buckets.EmploymentType)
			summary.RoleDomainRejections = appendUniqueCap(summary.RoleDomainRejections, buckets.RoleDomain)
			summary.OtherRejections = appendUniqueCap(summary.OtherRejections, buckets.Other)
		}
	}

	return summary
}

/*
FormatCalibrationForPrompt converts behavioral match calibration statistics into a compact prompt section for AI scoring.
*/
func FormatCalibrationForPrompt(summary UserMatchCalibrationSummary) string {
	hasConstraints := len(summary.LocationRejections) > 0 ||
		len(summary.YoERejections) > 0 ||
		len(summary.SalaryRejections) > 0 ||
		len(summary.EmploymentTypeRejections) > 0

	if summary.AppliedCount == 0 &&
		summary.TailoredCount == 0 &&
		summary.DismissedCount == 0 &&
		summary.GoodFeedbackCount == 0 &&
		summary.BadFeedbackCount == 0 &&
		!hasConstraints &&
		len(summary.RoleDomainRejections) == 0 &&
		len(summary.OtherRejections) == 0 {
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
	if hasConstraints {
		parts = append(parts, "Constraint-Only Rejections (DO NOT penalize the role title or tech stack of these jobs — ONLY enforce the rejected constraint when evaluating future jobs):")
		if len(summary.LocationRejections) > 0 {
			parts = append(parts, "  - Location/Visa mismatches rejected: "+strings.Join(summary.LocationRejections, "; ")+".")
		}
		if len(summary.YoERejections) > 0 {
			parts = append(parts, "  - YoE too high rejected: "+strings.Join(summary.YoERejections, "; ")+".")
		}
		if len(summary.SalaryRejections) > 0 {
			parts = append(parts, "  - Low compensation rejected: "+strings.Join(summary.SalaryRejections, "; ")+".")
		}
		if len(summary.EmploymentTypeRejections) > 0 {
			parts = append(parts, "  - Unwanted employment type rejected: "+strings.Join(summary.EmploymentTypeRejections, "; ")+".")
		}
	}
	if len(summary.RoleDomainRejections) > 0 {
		parts = append(parts, "Wrong Role / Domain / Stack mismatches (strongly down-rank similar titles and domains): "+strings.Join(summary.RoleDomainRejections, ", ")+".")
	} else {
		if len(summary.BadFeedbackPatterns) > 0 && len(summary.OtherRejections) == 0 {
			parts = append(parts, "Explicitly rated BAD / NOT A FIT by user (strongly down-rank similar roles): "+strings.Join(summary.BadFeedbackPatterns, ", ")+".")
		}
		if len(summary.DismissedPatterns) > 0 {
			parts = append(parts, "Previously dismissed despite high score (score conservatively unless unusually strong fit): "+strings.Join(summary.DismissedPatterns, ", ")+".")
		}
	}
	if len(summary.OtherRejections) > 0 {
		parts = append(parts, "Custom Bad-Match Reasons (apply user's written explanation and JD context; do not penalize unrelated skills): "+strings.Join(summary.OtherRejections, "; ")+".")
	}
	if len(summary.DismissedSources) > 0 {
		parts = append(parts, "Low-conversion sources for this user: "+strings.Join(summary.DismissedSources, ", ")+".")
	}

	return strings.Join(parts, "\n")
}
