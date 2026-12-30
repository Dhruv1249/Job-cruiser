import 'package:fl_chart/fl_chart.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/models/scraper_telemetry_models.dart';
import 'package:flutter_app/widgets/telemetry/telemetry_kpi_grid.dart';
import 'package:flutter_app/widgets/telemetry/ingestion_timeline_chart.dart';
import 'package:flutter_app/widgets/telemetry/source_quality_leaderboard.dart';
import 'package:flutter_app/widgets/telemetry/source_volume_chart.dart';
import 'package:flutter_app/widgets/telemetry/score_distribution_chart.dart';
import 'package:flutter_app/widgets/telemetry/scraper_run_history_card.dart';
import 'package:flutter_app/widgets/telemetry/ai_api_telemetry_card.dart';
import 'package:flutter_app/widgets/telemetry/linkedin_jd_health_card.dart';

void main() {
  group('Scraper Telemetry Widgets Tests', () {
    const mockKpis = TelemetryKpis(
      totalJobs: 10600,
      jobsLast24h: 350,
      jobsLast7d: 2100,
      uniqueCompanies: 1200,
      evaluatedJobsCount: 8500,
      evaluationCoveragePct: 80.2,
      overallAvgMatchScore: 78.4,
      remoteJobsCount: 4200,
      remoteJobsPct: 39.6,
      topVolumeSource: 'greenhouse',
      topQualitySource: 'lever',
    );

    const mockSourcesVolume = [
      SourceVolumeMetric(
        source: 'greenhouse',
        totalJobs: 5000,
        jobsLast24h: 150,
        jobsLast7d: 900,
        remoteJobs: 2000,
        onsiteJobs: 3000,
        sharePct: 47.2,
      ),
      SourceVolumeMetric(
        source: 'lever',
        totalJobs: 3000,
        jobsLast24h: 100,
        jobsLast7d: 600,
        remoteJobs: 1500,
        onsiteJobs: 1500,
        sharePct: 28.3,
      ),
    ];

    const mockSourcesQuality = [
      SourceQualityMetric(
        source: 'lever',
        evaluatedCount: 2500,
        avgScore: 84.5,
        eliteMatches: 600,
        goodMatches: 1400,
        lowMatches: 500,
        highMatchYieldPct: 24.0,
      ),
      SourceQualityMetric(
        source: 'greenhouse',
        evaluatedCount: 4000,
        avgScore: 79.2,
        eliteMatches: 700,
        goodMatches: 2100,
        lowMatches: 1200,
        highMatchYieldPct: 17.5,
      ),
    ];

    const mockTimeline = [
      DailyIngestionMetric(date: '2026-09-01', jobsCount: 320),
      DailyIngestionMetric(date: '2026-09-02', jobsCount: 450),
      DailyIngestionMetric(date: '2026-09-03', jobsCount: 380),
    ];

    const mockScoreDistribution = ScoreDistributionMetric(
      tier90To100: 1500,
      tier80To89: 3000,
      tier60To79: 3500,
      tierBelow60: 500,
      unevaluatedCount: 2100,
      avgScore: 78.4,
    );

    const mockRunHealth = ScraperRunHealthMetric(
      totalRunsRecorded: 42,
      successfulRuns: 40,
      failedRuns: 2,
      successRatePct: 95.2,
      avgDurationSeconds: 125,
    );

    const mockTopCompanies = [
      TopCompanyMetric(companyName: 'Acme Corp', jobCount: 45),
      TopCompanyMetric(companyName: 'Globex Ltd', jobCount: 32),
    ];

    const mockRuns = [
      ScraperRunLog(
        runId: 'run-001',
        startedAt: '2026-09-04T12:00:00Z',
        finishedAt: '2026-09-04T12:02:15Z',
        status: 'completed',
        jobsAdded: 240,
        sourcesRaw: '["greenhouse", "lever"]',
        errorMessage: '',
        durationSeconds: 135,
      ),
      ScraperRunLog(
        runId: 'run-002',
        startedAt: '2026-09-04T06:00:00Z',
        finishedAt: '2026-09-04T06:01:00Z',
        status: 'failed',
        jobsAdded: 0,
        sourcesRaw: '["ashby"]',
        errorMessage: 'Network connection timeout during handshake',
        durationSeconds: 60,
      ),
    ];

    testWidgets('TelemetryKpiGrid renders all 6 KPI cards accurately', (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: TelemetryKpiGrid(kpis: mockKpis),
            ),
          ),
        ),
      );

      expect(find.text('Total Ingested'), findsOneWidget);
      expect(find.text('10600'), findsOneWidget);
      expect(find.text('+350 24h'), findsOneWidget);

      expect(find.text('Unique Companies'), findsOneWidget);
      expect(find.text('1200'), findsOneWidget);

      expect(find.text('AI Evaluated'), findsOneWidget);
      expect(find.text('80.2%'), findsOneWidget);

      expect(find.text('Avg Match Score'), findsOneWidget);
      expect(find.text('78.4%'), findsOneWidget);

      expect(find.text('Top Volume Source'), findsOneWidget);
      expect(find.text('GREENHOUSE'), findsOneWidget);

      expect(find.text('Best Quality Source'), findsOneWidget);
      expect(find.text('LEVER'), findsOneWidget);
    });

    testWidgets('IngestionTimelineChart renders title and handles empty/populated states', (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: IngestionTimelineChart(timeline: []),
          ),
        ),
      );

      expect(find.text('No ingestion timeline data recorded yet.'), findsOneWidget);

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: IngestionTimelineChart(timeline: mockTimeline),
          ),
        ),
      );

      expect(find.text('14-Day Ingestion Velocity'), findsOneWidget);
      expect(find.text('1150 jobs total'), findsOneWidget);
    });

    testWidgets('SourceQualityLeaderboard renders rankings and handles sort selection', (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: SourceQualityLeaderboard(sourcesQuality: mockSourcesQuality),
            ),
          ),
        ),
      );

      expect(find.text('AI Match Quality Rankings'), findsOneWidget);
      expect(find.text('LEVER'), findsOneWidget);
      expect(find.text('GREENHOUSE'), findsOneWidget);
      expect(find.text('84.5% Avg'), findsOneWidget);
      expect(find.text('79.2% Avg'), findsOneWidget);
      expect(find.text('1'), findsOneWidget);
      expect(find.text('2'), findsOneWidget);
    });

    testWidgets('SourceVolumeChart renders volume bars and sorting modes', (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: SourceVolumeChart(sourcesVolume: mockSourcesVolume),
            ),
          ),
        ),
      );

      expect(find.text('Source Volume & Intake Velocity'), findsOneWidget);
      expect(find.text('5000 jobs'), findsOneWidget);
      expect(find.text('3000 jobs'), findsOneWidget);
      expect(find.text('+150 24h'), findsOneWidget);
      expect(find.text('+100 24h'), findsOneWidget);
    });

    testWidgets('ScoreDistributionChart renders pie chart legend and top companies', (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: ScoreDistributionChart(
                scoreDistribution: mockScoreDistribution,
                topCompanies: mockTopCompanies,
              ),
            ),
          ),
        ),
      );

      expect(find.text('AI Match Score Distribution & Top Companies'), findsOneWidget);
      expect(find.text('90–100% Elite'), findsOneWidget);
      expect(find.text('80–89% Top Match'), findsOneWidget);
      expect(find.text('60–79% Good Match'), findsOneWidget);
      expect(find.text('<60% Low Match'), findsOneWidget);
      expect(find.text('Unevaluated'), findsOneWidget);
      expect(find.text('Acme Corp'), findsOneWidget);
      expect(find.text('45 roles'), findsOneWidget);
      expect(find.text('Globex Ltd'), findsOneWidget);
      expect(find.text('32 roles'), findsOneWidget);
    });

    testWidgets('ScraperRunHistoryCard renders run health stats and error banners', (tester) async {
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: ScraperRunHistoryCard(
                runHealth: mockRunHealth,
                runs: mockRuns,
              ),
            ),
          ),
        ),
      );

      expect(find.text('Scraper Execution Health & Run History'), findsOneWidget);
      expect(find.text('95% Success Rate'), findsOneWidget);
      expect(find.text('42'), findsOneWidget);
      expect(find.text('40'), findsOneWidget);
      expect(find.text('2'), findsOneWidget);
      expect(find.text('+240 jobs'), findsOneWidget);
      expect(find.text('+0 jobs'), findsOneWidget);

      await tester.tap(find.text('+0 jobs'));
      await tester.pumpAndSettle();

      expect(find.text('Network connection timeout during handshake'), findsOneWidget);
    });

    testWidgets('ScraperRunHistoryCard displays source distribution on run expansion', (tester) async {
      const runsWithDistribution = [
        ScraperRunLog(
          runId: 'run-dist-1',
          startedAt: '2026-09-08T12:00:00Z',
          finishedAt: '2026-09-08T12:05:00Z',
          status: 'completed',
          jobsAdded: 150,
          sourcesRaw: '{"greenhouse": 150, "lever": 100}',
          errorMessage: '',
          durationSeconds: 300,
        ),
      ];

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: ScraperRunHistoryCard(
                runHealth: mockRunHealth,
                runs: runsWithDistribution,
              ),
            ),
          ),
        ),
      );

      await tester.tap(find.text('+150 jobs'));
      await tester.pumpAndSettle();

      expect(find.text('Distribution of Sources (2 sources)'), findsOneWidget);
      expect(find.text('250 discovered • 150 left after deduplication (100 duplicates filtered)'), findsOneWidget);
      expect(find.text('GREENHOUSE'), findsOneWidget);
      expect(find.text('150 jobs'), findsOneWidget);
      expect(find.text('(60.0%)'), findsOneWidget);
      expect(find.text('LEVER'), findsOneWidget);
      expect(find.text('100 jobs'), findsOneWidget);
      expect(find.text('(40.0%)'), findsOneWidget);
    });

    testWidgets('ScraperRunHistoryCard displays source deduplication details and company breakdown', (tester) async {
      final runsWithDedup = [
        const ScraperRunLog(
          runId: 'test-run-dedup',
          startedAt: '2026-09-08T12:00:00Z',
          finishedAt: '2026-09-08T12:05:00Z',
          status: 'success',
          jobsAdded: 25,
          sourcesRaw: '{"linkedin": {"jobs_found": 100, "jobs_added": 20}, "himalayas": {"jobs_found": 5, "jobs_added": 5}}',
          companiesRaw: '[{"company_name": "Acme Corp", "jobs_added": 15}, {"company_name": "Globex", "jobs_added": 10}]',
          errorMessage: '',
          durationSeconds: 300,
        ),
      ];

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: ScraperRunHistoryCard(
                runHealth: mockRunHealth,
                runs: runsWithDedup,
              ),
            ),
          ),
        ),
      );

      await tester.tap(find.text('+25 jobs'));
      await tester.pumpAndSettle();

      expect(find.text('100 discovered → 20 kept (80 deduped)'), findsOneWidget);
      expect(find.text('5 jobs (100% new)'), findsOneWidget);
      expect(find.text('Company Deduplication Breakdown (2 companies added in this run)'), findsOneWidget);
      expect(find.text('Acme Corp'), findsOneWidget);
      expect(find.text('15 jobs'), findsOneWidget);
      expect(find.text('Globex'), findsOneWidget);
      expect(find.text('10 jobs'), findsOneWidget);
    });

    testWidgets('AiApiTelemetryCard renders daily per-model calls, error codes, and 30d totals toggle', (tester) async {
      const mockAiTelemetry = AiApiTelemetrySummary(
        totalCallsToday: 44,
        totalErrorsToday: 5,
        totalCalls7d: 210,
        totalCalls30d: 890,
        dailySummary: [
          AiDailyApiUsage(
            date: '2026-12-20',
            totalCalls: 44,
            successCalls: 39,
            failedCalls: 5,
            models: [
              AiModelDailyUsage(
                provider: 'gemini',
                modelName: 'gemini-3.5-flash-lite',
                totalCalls: 40,
                successCalls: 38,
                failedCalls: 2,
                errorCodes: [
                  AiApiErrorCodeStat(errorCode: '429', count: 2, lastErrorMessage: 'quota exceeded'),
                ],
              ),
              AiModelDailyUsage(
                provider: 'nvidia_nim',
                modelName: 'minimaxai/minimax-m3.1-flash',
                totalCalls: 4,
                successCalls: 1,
                failedCalls: 3,
                errorCodes: [
                  AiApiErrorCodeStat(errorCode: 'TIMEOUT', count: 3, lastErrorMessage: 'read timed out'),
                ],
              ),
            ],
          ),
        ],
        modelTotals: [
          AiModelDailyUsage(
            provider: 'gemini',
            modelName: 'gemini-3.5-flash-lite',
            totalCalls: 890,
            successCalls: 870,
            failedCalls: 20,
            errorCodes: [
              AiApiErrorCodeStat(errorCode: '503', count: 20, lastErrorMessage: 'unavailable'),
            ],
          ),
        ],
      );

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: AiApiTelemetryCard(telemetry: mockAiTelemetry),
            ),
          ),
        ),
      );

      expect(find.text('AI Model API Calls & Error Codes'), findsOneWidget);
      expect(find.byType(LineChart), findsOneWidget);
      expect(find.text('44'), findsOneWidget);
      expect(find.text('5'), findsOneWidget);
      expect(find.text('2026-12-20'), findsWidgets);
      expect(find.text('gemini-3.5-flash-lite'), findsWidgets);
      expect(find.text('429 ×2'), findsOneWidget);
      expect(find.text('TIMEOUT ×3'), findsOneWidget);

      await tester.tap(find.text('30d Totals'));
      await tester.pumpAndSettle();

      expect(find.text('890 calls'), findsOneWidget);
      expect(find.text('503 ×20'), findsOneWidget);
    });

    testWidgets('AiApiTelemetryCard plots arbitrary future models dynamically without stacking all days', (tester) async {
      const dynamicTelemetry = AiApiTelemetrySummary(
        totalCallsToday: 120,
        totalErrorsToday: 3,
        totalCalls7d: 480,
        totalCalls30d: 480,
        dailySummary: [
          AiDailyApiUsage(
            date: '2026-12-30',
            totalCalls: 120,
            successCalls: 117,
            failedCalls: 3,
            models: [
              AiModelDailyUsage(
                provider: 'anthropic',
                modelName: 'claude-sonnet-4',
                totalCalls: 70,
                successCalls: 68,
                failedCalls: 2,
                errorCodes: [
                  AiApiErrorCodeStat(errorCode: '529', count: 2, lastErrorMessage: 'overloaded'),
                ],
              ),
              AiModelDailyUsage(
                provider: 'openai',
                modelName: 'gpt-5-mini',
                totalCalls: 50,
                successCalls: 49,
                failedCalls: 1,
                errorCodes: [
                  AiApiErrorCodeStat(errorCode: '429', count: 1, lastErrorMessage: 'rate limit'),
                ],
              ),
            ],
          ),
          AiDailyApiUsage(
            date: '2026-12-29',
            totalCalls: 95,
            successCalls: 90,
            failedCalls: 5,
            models: [
              AiModelDailyUsage(
                provider: 'groq',
                modelName: 'llama-4-scout',
                totalCalls: 95,
                successCalls: 90,
                failedCalls: 5,
                errorCodes: [
                  AiApiErrorCodeStat(errorCode: '502', count: 5, lastErrorMessage: 'bad gateway'),
                ],
              ),
            ],
          ),
        ],
        modelTotals: [
          AiModelDailyUsage(
            provider: 'groq',
            modelName: 'llama-4-scout',
            totalCalls: 95,
            successCalls: 90,
            failedCalls: 5,
          ),
          AiModelDailyUsage(
            provider: 'anthropic',
            modelName: 'claude-sonnet-4',
            totalCalls: 70,
            successCalls: 68,
            failedCalls: 2,
          ),
          AiModelDailyUsage(
            provider: 'openai',
            modelName: 'gpt-5-mini',
            totalCalls: 50,
            successCalls: 49,
            failedCalls: 1,
          ),
        ],
      );

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: AiApiTelemetryCard(telemetry: dynamicTelemetry),
            ),
          ),
        ),
      );

      expect(find.byType(LineChart), findsOneWidget);
      expect(find.text('529 ×2'), findsOneWidget);
      expect(find.text('502 ×5'), findsNothing);
      expect(find.text('claude-sonnet-4'), findsWidgets);
      expect(find.text('gpt-5-mini'), findsWidgets);
      expect(find.text('llama-4-scout'), findsOneWidget);

      await tester.tap(find.byTooltip('Previous day'));
      await tester.pumpAndSettle();

      expect(find.text('502 ×5'), findsOneWidget);
      expect(find.text('529 ×2'), findsNothing);

      await tester.tap(find.text('Errors'));
      await tester.pumpAndSettle();

      expect(find.byType(LineChart), findsOneWidget);
    });

    testWidgets('LinkedInJdHealthCard highlights failing JD extraction state', (WidgetTester tester) async {
      const failingHealth = LinkedInEnrichmentHealth(
        status: 'failing',
        total24h: 30,
        enriched24h: 3,
        missingDesc24h: 27,
        coveragePct24h: 10.0,
        total7d: 180,
        missingDesc7d: 35,
      );

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: LinkedInJdHealthCard(health: failingHealth),
            ),
          ),
        ),
      );

      expect(find.text('LinkedIn JD Extraction Health'), findsOneWidget);
      expect(find.text('FAILING'), findsOneWidget);
      expect(find.text('10.0%'), findsOneWidget);
      expect(find.text('27'), findsOneWidget);
      expect(find.textContaining('missing descriptions (<80 chars)'), findsOneWidget);
    });
  });
}
