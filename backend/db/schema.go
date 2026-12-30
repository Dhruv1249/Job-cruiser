package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

var schemaQueries = []string{
	// 1. Core Identity & Templates
	`CREATE TABLE IF NOT EXISTS users (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		primary_email TEXT UNIQUE NOT NULL,
		password_hash TEXT,
		google_id TEXT,
		auth_provider VARCHAR(50) DEFAULT 'local',
		phone TEXT,
		location TEXT,
		timezone VARCHAR(50) DEFAULT 'Asia/Kolkata',
		links JSONB DEFAULT '{}'::jsonb,
		latex_cv TEXT,
		avatar_url TEXT,
		cv_updated_at TIMESTAMP,
		parsed_experience JSONB DEFAULT '[]'::jsonb,
		subscription_tier VARCHAR(20) DEFAULT 'free',
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`ALTER TABLE users ADD COLUMN IF NOT EXISTS is_master_admin BOOLEAN DEFAULT false;`,
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS ai_matching_enabled BOOLEAN DEFAULT false;`,

	`CREATE TABLE IF NOT EXISTS whitelisted_emails (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		email TEXT UNIQUE NOT NULL,
		notes TEXT,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS cv_templates (
		id SERIAL PRIMARY KEY,
		name VARCHAR(50) NOT NULL,
		latex_code TEXT NOT NULL,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS user_preferences (
		user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		full_name TEXT,
		target_roles JSONB DEFAULT '[]'::jsonb,
		work_models JSONB DEFAULT '[]'::jsonb,
		min_salary INTEGER DEFAULT 0,
		currency VARCHAR(10) DEFAULT 'USD',
		master_cv_text TEXT,
		bio_experience_text TEXT,
		country TEXT DEFAULT '',
		notification_prompt_criteria TEXT DEFAULT '',
		custom_form_answers JSONB DEFAULT '{}'::jsonb,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS master_keywords (
		id SERIAL PRIMARY KEY,
		keyword VARCHAR(100) UNIQUE NOT NULL,
		category VARCHAR(50) DEFAULT 'general',
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS pending_keyword_suggestions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		keyword VARCHAR(100) NOT NULL,
		discovered_from_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
		status VARCHAR(20) DEFAULT 'pending',
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS user_overleaf_config (
		user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		deployment_url TEXT NOT NULL,
		project_name TEXT DEFAULT 'job_applications',
		encrypted_access_token TEXT,
		token_encrypted BOOLEAN DEFAULT false,
		resume_template_path TEXT DEFAULT 'templates/resume.tex',
		cover_letter_template_path TEXT DEFAULT 'templates/cover_letter.tex',
		auto_sync_profile BOOLEAN DEFAULT true,
		last_synced_at TIMESTAMPTZ,
		sync_interval_hours INTEGER DEFAULT 24,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS resume_versions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		template_id INTEGER REFERENCES cv_templates(id) ON DELETE SET NULL,
		label TEXT NOT NULL,
		latex_source TEXT NOT NULL,
		page_limit INTEGER DEFAULT 1,
		is_default BOOLEAN DEFAULT false,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS ai_prompts (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		prompt_type VARCHAR(50) NOT NULL,
		label TEXT NOT NULL,
		template TEXT NOT NULL,
		is_active BOOLEAN DEFAULT true,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS job_filters (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		keyword_whitelist JSONB DEFAULT '[]'::jsonb,
		keyword_blacklist JSONB DEFAULT '[]'::jsonb,
		excluded_companies JSONB DEFAULT '[]'::jsonb,
		min_score INTEGER DEFAULT 5,
		max_experience_yrs INTEGER DEFAULT 2,
		preferred_sources JSONB DEFAULT '[]'::jsonb,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS email_accounts (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		email TEXT NOT NULL,
		provider VARCHAR(20) DEFAULT 'gmail',
		auth_type VARCHAR(20) DEFAULT 'oauth',
		credentials TEXT NOT NULL,
		is_default BOOLEAN DEFAULT false,
		daily_limit INTEGER DEFAULT 20,
		sent_today INTEGER DEFAULT 0,
		last_sent_at TIMESTAMP,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS notifications (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		title VARCHAR(100) NOT NULL,
		message TEXT NOT NULL,
		is_read BOOLEAN DEFAULT false,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,

	// 3. The Market
	`CREATE TABLE IF NOT EXISTS companies (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		name TEXT NOT NULL,
		domain TEXT UNIQUE,
		poc_name TEXT,
		poc_title TEXT,
		poc_email TEXT,
		description TEXT,
		company_size VARCHAR(20),
		industry TEXT,
		funding_stage TEXT,
		hq_location TEXT,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS jobs (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		company_id UUID REFERENCES companies(id) ON DELETE CASCADE,
		title TEXT NOT NULL,
		location TEXT,
		salary_min DOUBLE PRECISION,
		salary_max DOUBLE PRECISION,
		currency VARCHAR(10) DEFAULT 'USD',
		experience_required TEXT,
		job_type VARCHAR(20),
		is_easy_apply BOOLEAN DEFAULT false,
		is_remote BOOLEAN DEFAULT false,
		source VARCHAR(50) NOT NULL,
		url TEXT UNIQUE NOT NULL, -- Added UNIQUE
		posted_date TEXT,
		tags JSONB DEFAULT '[]'::jsonb,
		raw_desc TEXT,
		seniority VARCHAR(50),
		summary TEXT,
		scraped_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS user_job_matches (
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		job_id UUID REFERENCES jobs(id) ON DELETE CASCADE,
		match_score INTEGER DEFAULT 0,
		match_reasons JSONB DEFAULT '[]'::jsonb,
		suggested_action VARCHAR(30) DEFAULT 'review',
		is_dismissed BOOLEAN DEFAULT false,
		is_ai_matched BOOLEAN DEFAULT false,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (user_id, job_id)
	);`,

	// 4. The Pipeline
	`CREATE TABLE IF NOT EXISTS applications (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		job_id UUID REFERENCES jobs(id) ON DELETE CASCADE,
		resume_version_id UUID REFERENCES resume_versions(id) ON DELETE SET NULL,
		status VARCHAR(50) DEFAULT 'bookmarked',
		generated_answers JSONB DEFAULT '{}'::jsonb,
		cover_letter TEXT,
		notes TEXT,
		follow_up_at TIMESTAMP,
		applied_at TIMESTAMP,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS interview_rounds (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		application_id UUID REFERENCES applications(id) ON DELETE CASCADE,
		round_number INTEGER NOT NULL,
		round_type VARCHAR(50),
		scheduled_at TIMESTAMP,
		outcome VARCHAR(20),
		interviewer_name TEXT,
		notes TEXT,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS cold_emails (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		company_id UUID REFERENCES companies(id) ON DELETE CASCADE,
		job_id UUID REFERENCES jobs(id) ON DELETE SET NULL,
		target_email TEXT NOT NULL,
		subject TEXT,
		body TEXT,
		status VARCHAR(20) DEFAULT 'draft',
		opened_at TIMESTAMP,
		reply_received BOOLEAN DEFAULT false,
		thread_id TEXT,
		scheduled_for TIMESTAMP,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS follow_ups (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		cold_email_id UUID REFERENCES cold_emails(id) ON DELETE CASCADE,
		body TEXT,
		status VARCHAR(20) DEFAULT 'pending',
		scheduled_for TIMESTAMP,
		sent_at TIMESTAMP
	);`,

	// 5. Telemetry & Commands
	`CREATE TABLE IF NOT EXISTS system_commands (
		id SERIAL PRIMARY KEY,
		command VARCHAR(50) NOT NULL,
		status VARCHAR(20) DEFAULT 'pending',
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`CREATE TABLE IF NOT EXISTS scraper_runs (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		command_id INTEGER REFERENCES system_commands(id) ON DELETE SET NULL,
		started_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		finished_at TIMESTAMP,
		status VARCHAR(20) DEFAULT 'running',
		jobs_added INTEGER DEFAULT 0,
		sources_hit JSONB DEFAULT '[]'::jsonb,
		companies_hit JSONB DEFAULT '[]'::jsonb,
		error_message TEXT
	);`,

	`CREATE TABLE IF NOT EXISTS system_logs (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		source VARCHAR(50),
		level VARCHAR(10),
		message TEXT,
		metadata JSONB DEFAULT '{}'::jsonb,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	// 6. Incremental schema migrations (idempotent ALTER TABLE statements)
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS ai_evaluated BOOLEAN DEFAULT false;`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS ai_evaluated_at TIMESTAMP;`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS summary TEXT;`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS seniority VARCHAR(50);`,

	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS match_score INTEGER DEFAULT 0;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS match_reasoning TEXT;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS seniority VARCHAR(50);`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS tech_stack JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS ai_model VARCHAR(100) DEFAULT 'mistral-small-2506';`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS evaluated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP;`,

	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS target_industries JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS target_locations JSONB DEFAULT '["India (On-site & Hybrid)", "India (Remote)", "Global Remote"]'::jsonb;`,

	`CREATE TABLE IF NOT EXISTS user_job_views (
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		job_id UUID REFERENCES jobs(id) ON DELETE CASCADE,
		viewed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (user_id, job_id)
	);`,

	`CREATE INDEX IF NOT EXISTS idx_user_job_views_lookup ON user_job_views(user_id, job_id);`,

	`CREATE INDEX IF NOT EXISTS idx_jobs_ai_evaluated ON jobs(ai_evaluated) WHERE ai_evaluated = false;`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_source ON jobs(source);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_scraped_at ON jobs(scraped_at DESC);`,
	`CREATE INDEX IF NOT EXISTS idx_user_job_matches_score ON user_job_matches(user_id, match_score DESC);`,

	`ALTER TABLE resume_versions ALTER COLUMN latex_source DROP NOT NULL;`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS job_id UUID REFERENCES jobs(id) ON DELETE SET NULL;`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS overleaf_project_name TEXT;`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS overleaf_folder_path TEXT;`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS pdf_url TEXT;`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS page_count INTEGER DEFAULT 1;`,

	`CREATE TABLE IF NOT EXISTS cover_letter_versions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID REFERENCES users(id) ON DELETE CASCADE,
		job_id UUID REFERENCES jobs(id) ON DELETE SET NULL,
		application_id UUID REFERENCES applications(id) ON DELETE SET NULL,
		label TEXT NOT NULL,
		overleaf_project_name TEXT NOT NULL DEFAULT 'job_applications',
		overleaf_folder_path TEXT NOT NULL,
		pdf_url TEXT,
		page_count INTEGER DEFAULT 1,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);`,

	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS token_encrypted BOOLEAN DEFAULT false;`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS project_name TEXT DEFAULT 'job_applications';`,
	`ALTER TABLE user_overleaf_config DROP COLUMN IF EXISTS github_username;`,
	`ALTER TABLE user_overleaf_config DROP COLUMN IF EXISTS github_repo_name;`,
	`ALTER TABLE user_overleaf_config ALTER COLUMN encrypted_access_token DROP NOT NULL;`,

	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS target_resume_pages INTEGER DEFAULT 1;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS target_cover_letter_pages INTEGER DEFAULT 1;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS phone TEXT;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS location TEXT;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS linkedin_url TEXT;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS github_url TEXT;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS portfolio_url TEXT;`,
	`CREATE INDEX IF NOT EXISTS idx_notifications_user_created ON notifications(user_id, created_at DESC);`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS status VARCHAR(30) DEFAULT 'ready';`,
	`ALTER TABLE resume_versions ADD COLUMN IF NOT EXISTS error_message TEXT;`,
	`ALTER TABLE cover_letter_versions ADD COLUMN IF NOT EXISTS status VARCHAR(30) DEFAULT 'ready';`,
	`ALTER TABLE cover_letter_versions ADD COLUMN IF NOT EXISTS error_message TEXT;`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS resume_template_path TEXT DEFAULT 'templates/resume.tex';`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS cover_letter_template_path TEXT DEFAULT 'templates/cover_letter.tex';`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS email TEXT;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS custom_links JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS match_threshold_notification_enabled BOOLEAN DEFAULT false;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS match_threshold_percentage INTEGER DEFAULT 80;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS experiences JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS projects JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS education JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS skills JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS achievements JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS certifications JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS is_notified BOOLEAN DEFAULT false;`,
	`ALTER TABLE notifications ADD COLUMN IF NOT EXISTS job_id UUID REFERENCES jobs(id) ON DELETE SET NULL;`,
	`ALTER TABLE notifications ADD COLUMN IF NOT EXISTS reasoning TEXT;`,
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS country TEXT DEFAULT '';`,
	`ALTER TABLE scraper_runs ADD COLUMN IF NOT EXISTS companies_hit JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE scraper_runs ADD COLUMN IF NOT EXISTS long_run_alert_sent_at TIMESTAMP;`,
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS fcm_token TEXT;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS research_patents JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS open_source_contributions JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS notification_prompt_criteria TEXT DEFAULT '';`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS notification_evaluation_mode VARCHAR(32) DEFAULT 'both';`,
	`ALTER TABLE notifications ALTER COLUMN created_at TYPE TIMESTAMPTZ;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS professional_headline TEXT DEFAULT '';`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS auto_sync_profile BOOLEAN DEFAULT true;`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS last_synced_at TIMESTAMPTZ;`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS sync_interval_hours INTEGER DEFAULT 24;`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS last_synced_profile_hash TEXT DEFAULT '';`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS last_synced_quick_fill_hash TEXT DEFAULT '';`,
	`ALTER TABLE user_overleaf_config ADD COLUMN IF NOT EXISTS last_synced_direction VARCHAR(20) DEFAULT '';`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS salary_period VARCHAR(20);`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS employment_type VARCHAR(30);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_company_id ON jobs(company_id);`,
	`CREATE INDEX IF NOT EXISTS idx_user_job_matches_job_user ON user_job_matches(job_id, user_id);`,
	`CREATE INDEX IF NOT EXISTS idx_applications_user_job ON applications(user_id, job_id);`,
	`CREATE INDEX IF NOT EXISTS idx_resume_versions_user_job ON resume_versions(user_id, job_id);`,
	`CREATE INDEX IF NOT EXISTS idx_cover_letter_versions_user_job ON cover_letter_versions(user_id, job_id);`,

	`CREATE TABLE IF NOT EXISTS company_ats_boards (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		company_id UUID REFERENCES companies(id) ON DELETE SET NULL,
		platform VARCHAR(50) NOT NULL,
		slug TEXT NOT NULL,
		is_active BOOLEAN DEFAULT true,
		last_seen_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (platform, slug)
	);`,
	`CREATE INDEX IF NOT EXISTS idx_ats_boards_platform ON company_ats_boards(platform) WHERE is_active = true;`,
	`CREATE INDEX IF NOT EXISTS idx_ats_boards_company_id ON company_ats_boards(company_id) WHERE company_id IS NOT NULL;`,
	`CREATE EXTENSION IF NOT EXISTS pg_trgm;`,
	`CREATE TABLE IF NOT EXISTS seen_job_urls (
		url_hash BYTEA PRIMARY KEY,
		first_seen_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS search_tsv tsvector;`,
	`ALTER TABLE companies ADD COLUMN IF NOT EXISTS ats_probed_at TIMESTAMPTZ;`,
	`CREATE INDEX IF NOT EXISTS idx_companies_ats_probed_at ON companies(ats_probed_at ASC NULLS FIRST);`,
	`CREATE INDEX IF NOT EXISTS idx_companies_lower_name ON companies(LOWER(name));`,
	`CREATE INDEX IF NOT EXISTS idx_notifications_user_unread ON notifications(user_id) WHERE is_read = false;`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_lower_source_scraped ON jobs(LOWER(source), scraped_at DESC);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_is_remote_scraped ON jobs(is_remote, scraped_at DESC) WHERE is_remote = true;`,
	`CREATE INDEX IF NOT EXISTS idx_user_job_matches_user_dismissed_score ON user_job_matches(user_id, is_dismissed, match_score DESC, job_id);`,
	`CREATE INDEX IF NOT EXISTS idx_ats_boards_lower_slug ON company_ats_boards(LOWER(slug));`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_search_tsv ON jobs USING GIN(search_tsv);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_title_trgm ON jobs USING GIN(title gin_trgm_ops);`,
	`CREATE INDEX IF NOT EXISTS idx_companies_name_trgm ON companies USING GIN(name gin_trgm_ops);`,
	`DO $$
	BEGIN
		IF NOT EXISTS (SELECT 1 FROM seen_job_urls LIMIT 1) THEN
			INSERT INTO seen_job_urls (url_hash)
			SELECT sha256(convert_to(url, 'UTF8'))
			FROM jobs
			ON CONFLICT (url_hash) DO NOTHING;
		END IF;
	END $$;`,
	`CREATE TABLE IF NOT EXISTS scraper_archived_global_stats (
		id INTEGER PRIMARY KEY DEFAULT 1,
		total_jobs BIGINT NOT NULL DEFAULT 0,
		remote_jobs BIGINT NOT NULL DEFAULT 0,
		evaluated_jobs BIGINT NOT NULL DEFAULT 0,
		tier_90_100 BIGINT NOT NULL DEFAULT 0,
		tier_80_89 BIGINT NOT NULL DEFAULT 0,
		tier_60_79 BIGINT NOT NULL DEFAULT 0,
		tier_below_60 BIGINT NOT NULL DEFAULT 0,
		score_sum BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE TABLE IF NOT EXISTS scraper_archived_source_stats (
		source TEXT PRIMARY KEY,
		total_jobs BIGINT NOT NULL DEFAULT 0,
		remote_jobs BIGINT NOT NULL DEFAULT 0,
		onsite_jobs BIGINT NOT NULL DEFAULT 0,
		evaluated_jobs BIGINT NOT NULL DEFAULT 0,
		elite_matches BIGINT NOT NULL DEFAULT 0,
		good_matches BIGINT NOT NULL DEFAULT 0,
		low_matches BIGINT NOT NULL DEFAULT 0,
		score_sum BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE TABLE IF NOT EXISTS scraper_archived_company_stats (
		company_name TEXT PRIMARY KEY,
		total_jobs BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE TABLE IF NOT EXISTS scraper_archived_daily_stats (
		scrape_date DATE PRIMARY KEY,
		jobs_count BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE TABLE IF NOT EXISTS admin_stats_cache (
		cache_key TEXT PRIMARY KEY,
		payload JSONB NOT NULL,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_stats_cover ON jobs(source, is_remote, scraped_at DESC) INCLUDE (company_id);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_id_source_cover ON jobs(id) INCLUDE (source);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_company_id_cover ON jobs(company_id) WHERE company_id IS NOT NULL;`,
	`CREATE INDEX IF NOT EXISTS idx_user_job_matches_stats_cover ON user_job_matches(job_id, match_score);`,
	`CREATE INDEX IF NOT EXISTS idx_scraper_runs_started_at_desc ON scraper_runs(started_at DESC);`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS custom_matching_prompt TEXT DEFAULT '';`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS matching_strictness VARCHAR(20) DEFAULT 'balanced';`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS min_match_score_cutoff INTEGER DEFAULT 35;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS target_seniorities JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS target_employment_types JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS excluded_keywords JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS excluded_companies JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS preferred_salary_period VARCHAR(20) DEFAULT 'yearly';`,
	`ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS use_feedback_calibration BOOLEAN DEFAULT true;`,
	`ALTER TABLE user_preferences ALTER COLUMN target_locations SET DEFAULT '["Global Remote"]'::jsonb;`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS work_model VARCHAR(50);`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS inferred_required_yoe INTEGER;`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS salary_min_usd INTEGER;`,
	`ALTER TABLE jobs ADD COLUMN IF NOT EXISTS salary_max_usd INTEGER;`,
	`DO $$
	BEGIN
		IF EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_name = 'jobs' AND column_name = 'salary_min' AND data_type = 'integer'
		) THEN
			ALTER TABLE jobs
				ALTER COLUMN salary_min TYPE DOUBLE PRECISION USING salary_min::double precision,
				ALTER COLUMN salary_max TYPE DOUBLE PRECISION USING salary_max::double precision;
		END IF;
	END $$;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS notification_criteria_met BOOLEAN DEFAULT true;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS user_feedback VARCHAR(20) DEFAULT '';`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS feedback_reason TEXT DEFAULT '';`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS feedback_tags JSONB DEFAULT '[]'::jsonb;`,
	`ALTER TABLE user_job_matches ADD COLUMN IF NOT EXISTS feedback_at TIMESTAMP;`,
	`CREATE TABLE IF NOT EXISTS currency_exchange_rates (
		currency_code VARCHAR(10) PRIMARY KEY,
		rate_from_usd DOUBLE PRECISION NOT NULL,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_work_model_scraped ON jobs(work_model, scraped_at DESC) WHERE work_model IS NOT NULL;`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_employment_type_scraped ON jobs(employment_type, scraped_at DESC) WHERE employment_type IS NOT NULL;`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_salary_usd ON jobs(salary_min_usd) WHERE salary_min_usd IS NOT NULL;`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_inferred_yoe ON jobs(inferred_required_yoe) WHERE inferred_required_yoe IS NOT NULL;`,
	`CREATE TABLE IF NOT EXISTS job_sources (
		source TEXT PRIMARY KEY,
		total_jobs BIGINT NOT NULL DEFAULT 0,
		first_seen_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		last_seen_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,
	`CREATE TABLE IF NOT EXISTS ai_api_daily_metrics (
		metric_date DATE NOT NULL,
		provider VARCHAR(50) NOT NULL,
		model_name VARCHAR(150) NOT NULL,
		total_calls BIGINT NOT NULL DEFAULT 0,
		success_calls BIGINT NOT NULL DEFAULT 0,
		failed_calls BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (metric_date, provider, model_name)
	);`,
	`CREATE TABLE IF NOT EXISTS ai_api_daily_errors (
		metric_date DATE NOT NULL,
		provider VARCHAR(50) NOT NULL,
		model_name VARCHAR(150) NOT NULL,
		error_code VARCHAR(64) NOT NULL,
		error_count BIGINT NOT NULL DEFAULT 0,
		last_error_message TEXT DEFAULT '',
		last_occurred_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (metric_date, provider, model_name, error_code)
	);`,
	`CREATE INDEX IF NOT EXISTS idx_ai_api_daily_metrics_date ON ai_api_daily_metrics(metric_date DESC);`,
	`CREATE INDEX IF NOT EXISTS idx_ai_api_daily_errors_date ON ai_api_daily_errors(metric_date DESC);`,
	`DO $$
	BEGIN
		IF NOT EXISTS (SELECT 1 FROM job_sources LIMIT 1) THEN
			INSERT INTO job_sources (source, total_jobs, first_seen_at, last_seen_at)
			SELECT LOWER(TRIM(source)), COUNT(*)::bigint, COALESCE(MIN(scraped_at), CURRENT_TIMESTAMP), COALESCE(MAX(scraped_at), CURRENT_TIMESTAMP)
			FROM jobs
			WHERE COALESCE(TRIM(source), '') <> ''
			GROUP BY LOWER(TRIM(source))
			ON CONFLICT (source) DO NOTHING;
		END IF;
	END $$;`,
}

// InitSchema executes the queries in sequence.
func InitSchema(databasePool *pgxpool.Pool) error {
	ctx := context.Background()

	for i, query := range schemaQueries {
		_, err := databasePool.Exec(ctx, query)
		if err != nil {
			return fmt.Errorf("failed on query index %d: %v\nQuery: %s", i, err, query)
		}
	}

	scraperKeywords := []string{
		"backend engineer", "backend developer", "software engineer backend", "backend intern",
		"junior backend engineer", "node.js developer", "express.js developer", "api developer",
		"rest api developer", "microservices engineer", "distributed systems engineer",
		"cloud backend engineer", "server-side developer", "platform backend engineer",
		"full stack engineer", "full stack developer", "fullstack developer", "mern stack developer",
		"next.js developer", "react developer", "frontend engineer", "javascript developer",
		"typescript developer", "software developer", "web developer", "cloud engineer",
		"cloud developer", "cloud infrastructure engineer", "cloud software engineer",
		"aws engineer", "aws developer", "gcp engineer", "google cloud engineer",
		"cloud platform engineer", "devops engineer", "devops intern", "junior devops engineer",
		"platform engineer", "infrastructure engineer", "site reliability engineer", "sre intern",
		"build engineer", "release engineer", "ci/cd engineer", "kubernetes engineer",
		"docker engineer", "container platform engineer", "cloud native engineer",
		"kubernetes developer", "systems engineer", "systems programmer", "systems software engineer",
		"kernel engineer", "kernel developer", "operating systems engineer", "embedded systems engineer",
		"low level software engineer", "firmware engineer", "rust developer", "rust systems engineer",
		"rust backend engineer", "rust systems developer", "c developer", "c systems programmer",
		"systems research engineer", "ai infrastructure engineer", "ai platform engineer",
		"ml infrastructure engineer", "mlops engineer", "ml platform engineer", "ai backend engineer",
		"ai systems engineer", "genai infrastructure engineer", "python developer",
		"python backend engineer", "fastapi developer", "python software engineer",
		"observability engineer", "monitoring engineer", "reliability engineer", "automation engineer",
		"infrastructure automation engineer", "devops automation engineer", "forward deployed engineer",
		"forward deployed software engineer", "founding engineer", "founding software engineer",
		"founding backend engineer", "founding full stack engineer", "early stage engineer",
		"startup software engineer", "startup backend engineer", "software engineer i",
		"graduate software engineer", "new grad software engineer", "software engineer intern",
		"software development engineer", "sde i", "graduate backend engineer", "graduate cloud engineer",
		"graduate devops engineer", "entry level software engineer", "infrastructure software engineer",
		"platform software engineer", "cloud platform developer", "infrastructure developer",
		"reliability platform engineer", "backend engineer new grad", "cloud engineer entry level",
		"devops engineer graduate", "platform engineer new grad", "sre new grad",
		"kubernetes engineer junior", "aws backend engineer", "software engineer cloud",
		"software engineer infrastructure", "software engineer",
	}

	var existingCount int
	_ = databasePool.QueryRow(ctx, "SELECT COUNT(*) FROM master_keywords;").Scan(&existingCount)
	if existingCount == 0 {
		for _, kw := range scraperKeywords {
			_, _ = databasePool.Exec(ctx, "INSERT INTO master_keywords (keyword, category) VALUES ($1, 'scraper') ON CONFLICT (keyword) DO NOTHING;", kw)
		}
	}

	return nil
}
