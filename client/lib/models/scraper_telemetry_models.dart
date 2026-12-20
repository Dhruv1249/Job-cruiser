import 'dart:convert';

/// Key summary metrics across the scraping and AI evaluation lifecycle.
class TelemetryKpis {
  const TelemetryKpis({
    required this.totalJobs,
    required this.jobsLast24h,
    required this.jobsLast7d,
    required this.uniqueCompanies,
    required this.evaluatedJobsCount,
    required this.evaluationCoveragePct,
    required this.overallAvgMatchScore,
    required this.remoteJobsCount,
    required this.remoteJobsPct,
    required this.topVolumeSource,
    required this.topQualitySource,
  });

  final int totalJobs;
  final int jobsLast24h;
  final int jobsLast7d;
  final int uniqueCompanies;
  final int evaluatedJobsCount;
  final double evaluationCoveragePct;
  final double overallAvgMatchScore;
  final int remoteJobsCount;
  final double remoteJobsPct;
  final String topVolumeSource;
  final String topQualitySource;

  factory TelemetryKpis.fromJson(Map<String, dynamic> json) {
    return TelemetryKpis(
      totalJobs: (json['total_jobs'] as num?)?.toInt() ?? 0,
      jobsLast24h: (json['jobs_last_24h'] as num?)?.toInt() ?? 0,
      jobsLast7d: (json['jobs_last_7d'] as num?)?.toInt() ?? 0,
      uniqueCompanies: (json['unique_companies'] as num?)?.toInt() ?? 0,
      evaluatedJobsCount: (json['evaluated_jobs_count'] as num?)?.toInt() ?? 0,
      evaluationCoveragePct: (json['evaluation_coverage_pct'] as num?)?.toDouble() ?? 0.0,
      overallAvgMatchScore: (json['overall_avg_match_score'] as num?)?.toDouble() ?? 0.0,
      remoteJobsCount: (json['remote_jobs_count'] as num?)?.toInt() ?? 0,
      remoteJobsPct: (json['remote_jobs_pct'] as num?)?.toDouble() ?? 0.0,
      topVolumeSource: json['top_volume_source'] as String? ?? 'N/A',
      topQualitySource: json['top_quality_source'] as String? ?? 'N/A',
    );
  }
}

/// Volume metrics for a single scraper source platform.
class SourceVolumeMetric {
  const SourceVolumeMetric({
    required this.source,
    required this.totalJobs,
    required this.jobsLast24h,
    required this.jobsLast7d,
    required this.remoteJobs,
    required this.onsiteJobs,
    required this.sharePct,
  });

  final String source;
  final int totalJobs;
  final int jobsLast24h;
  final int jobsLast7d;
  final int remoteJobs;
  final int onsiteJobs;
  final double sharePct;

  factory SourceVolumeMetric.fromJson(Map<String, dynamic> json) {
    return SourceVolumeMetric(
      source: json['source'] as String? ?? 'unknown',
      totalJobs: (json['total_jobs'] as num?)?.toInt() ?? 0,
      jobsLast24h: (json['jobs_last_24h'] as num?)?.toInt() ?? 0,
      jobsLast7d: (json['jobs_last_7d'] as num?)?.toInt() ?? 0,
      remoteJobs: (json['remote_jobs'] as num?)?.toInt() ?? 0,
      onsiteJobs: (json['onsite_jobs'] as num?)?.toInt() ?? 0,
      sharePct: (json['share_pct'] as num?)?.toDouble() ?? 0.0,
    );
  }
}

/// Quality and AI match yield metrics for a specific source platform.
class SourceQualityMetric {
  const SourceQualityMetric({
    required this.source,
    required this.evaluatedCount,
    required this.avgScore,
    required this.eliteMatches,
    required this.goodMatches,
    required this.lowMatches,
    required this.highMatchYieldPct,
  });

  final String source;
  final int evaluatedCount;
  final double avgScore;
  final int eliteMatches;
  final int goodMatches;
  final int lowMatches;
  final double highMatchYieldPct;

  factory SourceQualityMetric.fromJson(Map<String, dynamic> json) {
    return SourceQualityMetric(
      source: json['source'] as String? ?? 'unknown',
      evaluatedCount: (json['evaluated_count'] as num?)?.toInt() ?? 0,
      avgScore: (json['avg_score'] as num?)?.toDouble() ?? 0.0,
      eliteMatches: (json['elite_matches'] as num?)?.toInt() ?? 0,
      goodMatches: (json['good_matches'] as num?)?.toInt() ?? 0,
      lowMatches: (json['low_matches'] as num?)?.toInt() ?? 0,
      highMatchYieldPct: (json['high_match_yield_pct'] as num?)?.toDouble() ?? 0.0,
    );
  }
}

/// Day-level volume metric for the ingestion trend timeline.
class DailyIngestionMetric {
  const DailyIngestionMetric({
    required this.date,
    required this.jobsCount,
  });

  final String date;
  final int jobsCount;

  factory DailyIngestionMetric.fromJson(Map<String, dynamic> json) {
    return DailyIngestionMetric(
      date: json['date'] as String? ?? '',
      jobsCount: (json['jobs_count'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Database-wide AI match score tier distribution.
class ScoreDistributionMetric {
  const ScoreDistributionMetric({
    required this.tier90To100,
    required this.tier80To89,
    required this.tier60To79,
    required this.tierBelow60,
    required this.unevaluatedCount,
    required this.avgScore,
  });

  final int tier90To100;
  final int tier80To89;
  final int tier60To79;
  final int tierBelow60;
  final int unevaluatedCount;
  final double avgScore;

  int get totalEvaluated => tier90To100 + tier80To89 + tier60To79 + tierBelow60;

  factory ScoreDistributionMetric.fromJson(Map<String, dynamic> json) {
    return ScoreDistributionMetric(
      tier90To100: (json['tier_90_100'] as num?)?.toInt() ?? 0,
      tier80To89: (json['tier_80_89'] as num?)?.toInt() ?? 0,
      tier60To79: (json['tier_60_79'] as num?)?.toInt() ?? 0,
      tierBelow60: (json['tier_below_60'] as num?)?.toInt() ?? 0,
      unevaluatedCount: (json['unevaluated_count'] as num?)?.toInt() ?? 0,
      avgScore: (json['avg_score'] as num?)?.toDouble() ?? 0.0,
    );
  }
}

/// Execution reliability and duration statistics for scraper runs.
class ScraperRunHealthMetric {
  const ScraperRunHealthMetric({
    required this.totalRunsRecorded,
    required this.successfulRuns,
    required this.failedRuns,
    required this.successRatePct,
    required this.avgDurationSeconds,
  });

  final int totalRunsRecorded;
  final int successfulRuns;
  final int failedRuns;
  final double successRatePct;
  final int avgDurationSeconds;

  factory ScraperRunHealthMetric.fromJson(Map<String, dynamic> json) {
    return ScraperRunHealthMetric(
      totalRunsRecorded: (json['total_runs_recorded'] as num?)?.toInt() ?? 0,
      successfulRuns: (json['successful_runs'] as num?)?.toInt() ?? 0,
      failedRuns: (json['failed_runs'] as num?)?.toInt() ?? 0,
      successRatePct: (json['success_rate_pct'] as num?)?.toDouble() ?? 0.0,
      avgDurationSeconds: (json['avg_duration_seconds'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Representation of a top discovered hiring company.
class TopCompanyMetric {
  const TopCompanyMetric({
    required this.companyName,
    required this.jobCount,
  });

  final String companyName;
  final int jobCount;

  factory TopCompanyMetric.fromJson(Map<String, dynamic> json) {
    return TopCompanyMetric(
      companyName: json['company_name'] as String? ?? '',
      jobCount: (json['job_count'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Represents statistics and yield metrics for an individual source in a specific scraper run.
class ScraperSourceStat {
  const ScraperSourceStat({
    required this.source,
    required this.jobsFound,
    this.jobsAdded = 0,
    this.queryCount = 1,
    this.durationSeconds = 0.0,
    this.errorMessage,
  });

  final String source;
  final int jobsFound;
  final int jobsAdded;
  final int queryCount;
  final double durationSeconds;
  final String? errorMessage;

  int get duplicatesFiltered => jobsFound > jobsAdded ? jobsFound - jobsAdded : 0;
  double get dedupPercentage => jobsFound > 0 ? (duplicatesFiltered / jobsFound) * 100 : 0.0;
}

/// Represents volume and deduplication yield for a company in a scraper run.
class ScraperCompanyStat {
  const ScraperCompanyStat({
    required this.companyName,
    required this.jobsAdded,
    this.jobsFound = 0,
  });

  final String companyName;
  final int jobsAdded;
  final int jobsFound;

  int get duplicatesFiltered => jobsFound > jobsAdded ? jobsFound - jobsAdded : 0;

  factory ScraperCompanyStat.fromJson(Map<String, dynamic> json) {
    return ScraperCompanyStat(
      companyName: json['company_name'] as String? ?? json['name'] as String? ?? '',
      jobsAdded: (json['jobs_added'] as num?)?.toInt() ?? (json['count'] as num?)?.toInt() ?? 0,
      jobsFound: (json['jobs_found'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Representation of an individual scraper execution run.
class ScraperRunLog {
  const ScraperRunLog({
    required this.runId,
    required this.startedAt,
    required this.finishedAt,
    required this.status,
    required this.jobsAdded,
    required this.sourcesRaw,
    this.companiesRaw = '[]',
    required this.errorMessage,
    required this.durationSeconds,
  });

  final String runId;
  final String startedAt;
  final String finishedAt;
  final String status;
  final int jobsAdded;
  final String sourcesRaw;
  final String companiesRaw;
  final String errorMessage;
  final int durationSeconds;

  List<ScraperCompanyStat> get topCompanies {
    if (companiesRaw.isEmpty) return const [];
    try {
      final decoded = jsonDecode(companiesRaw);
      if (decoded is List) {
        return decoded
            .whereType<Map>()
            .map((item) => ScraperCompanyStat.fromJson(Map<String, dynamic>.from(item)))
            .where((stat) => stat.companyName.isNotEmpty)
            .toList();
      }
    } catch (_) {}
    return const [];
  }

  List<ScraperSourceStat> get sourceDistribution {
    if (sourcesRaw.isEmpty) return const [];
    try {
      final decoded = jsonDecode(sourcesRaw);
      if (decoded is Map) {
        final aggregatedMap = <String, _ScraperSourceAccumulator>{};
        decoded.forEach((key, value) {
          final rawKey = key.toString().trim();
          if (rawKey.isEmpty) return;

          final platformIdentifier = rawKey.contains(':')
              ? rawKey.split(':').first.trim().toLowerCase()
              : rawKey.toLowerCase();
          if (platformIdentifier.isEmpty) return;

          final accumulator = aggregatedMap.putIfAbsent(
            platformIdentifier,
            () => _ScraperSourceAccumulator(source: platformIdentifier),
          );

          if (value is num) {
            accumulator.jobsFound += value.toInt();
            accumulator.queryCount++;
          } else if (value is Map) {
            final jobsCount = (value['jobs_found'] as num?)?.toInt() ??
                (value['count'] as num?)?.toInt() ??
                0;
            final addedCount = (value['jobs_added'] as num?)?.toInt() ?? 0;
            final duration = (value['duration_seconds'] as num?)?.toDouble() ?? 0.0;
            final queries = (value['query_count'] as num?)?.toInt() ?? 1;
            final errorText = value['error'] as String?;

            accumulator.jobsFound += jobsCount;
            accumulator.jobsAdded += addedCount;
            accumulator.durationSeconds += duration;
            accumulator.queryCount += queries;
            if (errorText != null && errorText.isNotEmpty) {
              accumulator.errorMessage = errorText;
            }
          }
        });

        final statList = aggregatedMap.values
            .map((item) => ScraperSourceStat(
                  source: item.source,
                  jobsFound: item.jobsFound,
                  jobsAdded: item.jobsAdded,
                  queryCount: item.queryCount > 0 ? item.queryCount : 1,
                  durationSeconds: double.parse(item.durationSeconds.toStringAsFixed(2)),
                  errorMessage: item.errorMessage,
                ))
            .toList();
        statList.sort((first, second) => second.jobsFound.compareTo(first.jobsFound));
        return statList;
      } else if (decoded is List) {
        final aggregatedMap = <String, int>{};
        for (final item in decoded) {
          final rawKey = item.toString().trim();
          if (rawKey.isEmpty) continue;
          final platform = rawKey.contains(':') ? rawKey.split(':').first.trim().toLowerCase() : rawKey.toLowerCase();
          if (platform.isNotEmpty) {
            aggregatedMap[platform] = (aggregatedMap[platform] ?? 0) + 1;
          }
        }
        return aggregatedMap.entries
            .map((entry) => ScraperSourceStat(
                  source: entry.key,
                  jobsFound: 0,
                  queryCount: entry.value,
                ))
            .toList();
      }
    } catch (_) {}
    return const [];
  }

  List<String> get sourcesList {
    final distribution = sourceDistribution;
    if (distribution.isNotEmpty) {
      return distribution.map((item) => item.source).toList();
    }
    return const [];
  }

  factory ScraperRunLog.fromJson(Map<String, dynamic> json) {
    return ScraperRunLog(
      runId: json['run_id'] as String? ?? '',
      startedAt: json['started_at'] as String? ?? '',
      finishedAt: json['finished_at'] as String? ?? '',
      status: json['status'] as String? ?? 'completed',
      jobsAdded: (json['jobs_added'] as num?)?.toInt() ?? 0,
      sourcesRaw: json['sources_hit'] as String? ?? '[]',
      companiesRaw: json['companies_hit'] as String? ?? '[]',
      errorMessage: json['error_message'] as String? ?? '',
      durationSeconds: (json['duration_seconds'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Error code breakdown count for a single AI model.
class AiApiErrorCodeStat {
  const AiApiErrorCodeStat({
    required this.errorCode,
    required this.count,
    this.lastErrorMessage = '',
  });

  final String errorCode;
  final int count;
  final String lastErrorMessage;

  factory AiApiErrorCodeStat.fromJson(Map<String, dynamic> json) {
    return AiApiErrorCodeStat(
      errorCode: json['error_code'] as String? ?? 'UNKNOWN',
      count: (json['count'] as num?)?.toInt() ?? 0,
      lastErrorMessage: json['last_error_message'] as String? ?? '',
    );
  }
}

/// Daily or 30-day aggregated AI call statistics for a single model.
class AiModelDailyUsage {
  const AiModelDailyUsage({
    required this.provider,
    required this.modelName,
    required this.totalCalls,
    required this.successCalls,
    required this.failedCalls,
    this.errorCodes = const [],
  });

  final String provider;
  final String modelName;
  final int totalCalls;
  final int successCalls;
  final int failedCalls;
  final List<AiApiErrorCodeStat> errorCodes;

  factory AiModelDailyUsage.fromJson(Map<String, dynamic> json) {
    final rawErrors = (json['error_codes'] as List?) ?? [];
    return AiModelDailyUsage(
      provider: json['provider'] as String? ?? 'unknown',
      modelName: json['model_name'] as String? ?? 'unknown',
      totalCalls: (json['total_calls'] as num?)?.toInt() ?? 0,
      successCalls: (json['success_calls'] as num?)?.toInt() ?? 0,
      failedCalls: (json['failed_calls'] as num?)?.toInt() ?? 0,
      errorCodes: rawErrors
          .whereType<Map>()
          .map((item) => AiApiErrorCodeStat.fromJson(Map<String, dynamic>.from(item)))
          .toList(),
    );
  }
}

/// Aggregated AI API usage across all models for a single calendar date.
class AiDailyApiUsage {
  const AiDailyApiUsage({
    required this.date,
    required this.totalCalls,
    required this.successCalls,
    required this.failedCalls,
    this.models = const [],
  });

  final String date;
  final int totalCalls;
  final int successCalls;
  final int failedCalls;
  final List<AiModelDailyUsage> models;

  factory AiDailyApiUsage.fromJson(Map<String, dynamic> json) {
    final rawModels = (json['models'] as List?) ?? [];
    return AiDailyApiUsage(
      date: json['date'] as String? ?? '',
      totalCalls: (json['total_calls'] as num?)?.toInt() ?? 0,
      successCalls: (json['success_calls'] as num?)?.toInt() ?? 0,
      failedCalls: (json['failed_calls'] as num?)?.toInt() ?? 0,
      models: rawModels
          .whereType<Map>()
          .map((item) => AiModelDailyUsage.fromJson(Map<String, dynamic>.from(item)))
          .toList(),
    );
  }
}

/// Summary of daily and 30-day AI API call counts and error codes across models.
class AiApiTelemetrySummary {
  const AiApiTelemetrySummary({
    this.totalCallsToday = 0,
    this.totalErrorsToday = 0,
    this.totalCalls7d = 0,
    this.totalCalls30d = 0,
    this.dailySummary = const [],
    this.modelTotals = const [],
  });

  final int totalCallsToday;
  final int totalErrorsToday;
  final int totalCalls7d;
  final int totalCalls30d;
  final List<AiDailyApiUsage> dailySummary;
  final List<AiModelDailyUsage> modelTotals;

  factory AiApiTelemetrySummary.fromJson(Map<String, dynamic> json) {
    final rawDaily = (json['daily_summary'] as List?) ?? [];
    final rawModelTotals = (json['model_totals'] as List?) ?? [];
    return AiApiTelemetrySummary(
      totalCallsToday: (json['total_calls_today'] as num?)?.toInt() ?? 0,
      totalErrorsToday: (json['total_errors_today'] as num?)?.toInt() ?? 0,
      totalCalls7d: (json['total_calls_7d'] as num?)?.toInt() ?? 0,
      totalCalls30d: (json['total_calls_30d'] as num?)?.toInt() ?? 0,
      dailySummary: rawDaily
          .whereType<Map>()
          .map((item) => AiDailyApiUsage.fromJson(Map<String, dynamic>.from(item)))
          .toList(),
      modelTotals: rawModelTotals
          .whereType<Map>()
          .map((item) => AiModelDailyUsage.fromJson(Map<String, dynamic>.from(item)))
          .toList(),
    );
  }
}

/// Summarizes recent LinkedIn job description extraction coverage.
class LinkedInEnrichmentHealth {
  const LinkedInEnrichmentHealth({
    this.status = 'idle',
    this.total24h = 0,
    this.enriched24h = 0,
    this.missingDesc24h = 0,
    this.coveragePct24h = 100.0,
    this.total7d = 0,
    this.missingDesc7d = 0,
  });

  final String status;
  final int total24h;
  final int enriched24h;
  final int missingDesc24h;
  final double coveragePct24h;
  final int total7d;
  final int missingDesc7d;

  factory LinkedInEnrichmentHealth.fromJson(Map<String, dynamic> json) {
    return LinkedInEnrichmentHealth(
      status: (json['status'] as String?) ?? 'idle',
      total24h: (json['total_24h'] as num?)?.toInt() ?? 0,
      enriched24h: (json['enriched_24h'] as num?)?.toInt() ?? 0,
      missingDesc24h: (json['missing_desc_24h'] as num?)?.toInt() ?? 0,
      coveragePct24h: (json['coverage_pct_24h'] as num?)?.toDouble() ?? 100.0,
      total7d: (json['total_7d'] as num?)?.toInt() ?? 0,
      missingDesc7d: (json['missing_desc_7d'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Complete telemetry dataset returned by the master admin stats endpoint.
class ScraperTelemetryData {
  const ScraperTelemetryData({
    required this.kpis,
    required this.sourcesVolume,
    required this.sourcesQuality,
    required this.ingestionTimeline,
    required this.scoreDistribution,
    required this.runHealth,
    required this.topCompanies,
    required this.runs,
    this.aiApiTelemetry = const AiApiTelemetrySummary(),
    this.linkedinEnrichmentHealth = const LinkedInEnrichmentHealth(),
  });

  final TelemetryKpis kpis;
  final List<SourceVolumeMetric> sourcesVolume;
  final List<SourceQualityMetric> sourcesQuality;
  final List<DailyIngestionMetric> ingestionTimeline;
  final ScoreDistributionMetric scoreDistribution;
  final ScraperRunHealthMetric runHealth;
  final List<TopCompanyMetric> topCompanies;
  final List<ScraperRunLog> runs;
  final AiApiTelemetrySummary aiApiTelemetry;
  final LinkedInEnrichmentHealth linkedinEnrichmentHealth;

  static Map<String, dynamic> _asStringMap(dynamic value) {
    if (value is Map<String, dynamic>) {
      return value;
    }
    if (value is Map) {
      return Map<String, dynamic>.from(value);
    }
    return <String, dynamic>{};
  }

  factory ScraperTelemetryData.fromJson(Map<String, dynamic> json) {
    final kpisMap = _asStringMap(json['kpis']);
    final sourcesVolumeList = (json['sources_volume'] as List?) ?? [];
    final sourcesQualityList = (json['sources_quality'] as List?) ?? [];
    final timelineList = (json['ingestion_timeline'] as List?) ?? [];
    final scoreDistMap = _asStringMap(json['score_distribution']);
    final runHealthMap = _asStringMap(json['run_health']);
    final topCompaniesList = (json['top_companies'] as List?) ?? [];
    final runsList = (json['runs'] as List?) ?? [];
    final aiTelemetryMap = _asStringMap(json['ai_api_telemetry']);
    final linkedinHealthMap = _asStringMap(json['linkedin_enrichment_health']);

    return ScraperTelemetryData(
      kpis: TelemetryKpis.fromJson(kpisMap.isNotEmpty ? kpisMap : json),
      sourcesVolume: sourcesVolumeList
          .map((item) => SourceVolumeMetric.fromJson(Map<String, dynamic>.from(item as Map)))
          .toList(),
      sourcesQuality: sourcesQualityList
          .map((item) => SourceQualityMetric.fromJson(Map<String, dynamic>.from(item as Map)))
          .toList(),
      ingestionTimeline: timelineList
          .map((item) => DailyIngestionMetric.fromJson(Map<String, dynamic>.from(item as Map)))
          .toList(),
      scoreDistribution: ScoreDistributionMetric.fromJson(scoreDistMap),
      runHealth: ScraperRunHealthMetric.fromJson(runHealthMap),
      topCompanies: topCompaniesList
          .map((item) => TopCompanyMetric.fromJson(Map<String, dynamic>.from(item as Map)))
          .toList(),
      runs: runsList
          .map((item) => ScraperRunLog.fromJson(Map<String, dynamic>.from(item as Map)))
          .toList(),
      aiApiTelemetry: AiApiTelemetrySummary.fromJson(aiTelemetryMap),
      linkedinEnrichmentHealth: LinkedInEnrichmentHealth.fromJson(linkedinHealthMap),
    );
  }
}

class _ScraperSourceAccumulator {
  _ScraperSourceAccumulator({
    required this.source,
  });

  final String source;
  int jobsFound = 0;
  int jobsAdded = 0;
  int queryCount = 0;
  double durationSeconds = 0.0;
  String? errorMessage;
}
