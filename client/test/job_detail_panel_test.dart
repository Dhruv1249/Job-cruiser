import 'package:flutter/material.dart';
import 'package:flutter_dotenv/flutter_dotenv.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/models/job.dart';
import 'package:flutter_app/services/api_service.dart';
import 'package:flutter_app/widgets/job_detail_panel.dart';

class _FakeFeedbackApiService extends ApiService {
  String lastFeedback = '';
  String lastReason = '';
  List<String> lastTags = const [];
  int submitCallCount = 0;
  int fetchJobByIdCount = 0;
  MatchedJob? hydratedJobResult;

  @override
  Future<Map<String, double>> fetchCurrencyRates() async => const {};

  @override
  Future<bool> checkIsMasterAdmin() async => false;

  @override
  Future<bool> markJobAsViewed(String jobId) async => true;

  @override
  Future<MatchedJob?> fetchJobById(String jobId) async {
    fetchJobByIdCount++;
    return hydratedJobResult;
  }

  @override
  Future<bool> submitMatchFeedback(
    String jobId,
    String feedback, {
    String reason = '',
    List<String> tags = const [],
  }) async {
    submitCallCount++;
    lastFeedback = feedback;
    lastReason = reason;
    lastTags = List<String>.from(tags);
    return true;
  }
}

void main() {
  setUp(() {
    dotenv.loadFromString(envString: 'API_BASE_URL=http://localhost:8080');
  });

  group('JobDetailPanel Responsive Action Bar Tests', () {
    const sampleJob = MatchedJob(
      jobId: 'job-test-1',
      title: 'Senior Flutter Developer',
      company: 'Antigravity Systems',
      location: 'Remote (India)',
      isRemote: true,
      url: 'https://example.com/jobs/flutter-1',
      postedDate: '2026-09-08',
      source: 'indeed',
      matchScore: 92,
      matchReasoning: 'Matches candidate profile with deep Dart and Flutter knowledge.',
      summary: 'Matches candidate profile perfectly with mobile development experience.',
      seniority: 'Senior',
      techStack: ['Flutter', 'Dart', 'Go'],
      rawDescription: 'Looking for a senior Flutter developer to build desktop and mobile apps.',
      isMatched: true,
      applicationStatus: 'unapplied',
      isViewed: false,
    );

    testWidgets('renders descriptive labeled buttons and tailoring info on wide screens', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: sampleJob,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Save'), findsOneWidget);
      expect(find.text('Mark Applied'), findsOneWidget);
      expect(find.text('Apply on ATS'), findsOneWidget);
      expect(find.text('Hide'), findsOneWidget);
      expect(find.text('Tailor Application'), findsOneWidget);
      expect(find.text('ATS CV & Cover Letter in Overleaf'), findsOneWidget);
    });

    testWidgets('renders compact icon buttons on narrow mobile screens', (tester) async {
      await tester.binding.setSurfaceSize(const Size(380, 700));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: sampleJob,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Save'), findsNothing);
      expect(find.text('Mark Applied'), findsNothing);
      expect(find.text('Apply on ATS'), findsNothing);
      expect(find.text('Tailor Application'), findsOneWidget);
      expect(find.byType(IconButton), findsWidgets);
    });

    testWidgets('renders Open Tailored Documents and banner when job has tailored docs on wide screens', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      final tailoredJob = sampleJob.copyWith(hasTailoredDocs: true);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: tailoredJob,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Tailored Documents Generated'), findsOneWidget);
      expect(find.text('CV & Cover Letter Ready'), findsOneWidget);
      expect(find.text('Open Tailored Documents'), findsOneWidget);
      expect(find.text('Tailor Application'), findsNothing);
    });

    testWidgets('renders Open Tailored Documents button on narrow mobile screens when tailored', (tester) async {
      await tester.binding.setSurfaceSize(const Size(380, 700));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      final tailoredJob = sampleJob.copyWith(hasTailoredDocs: true);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: tailoredJob,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Open Tailored Documents'), findsOneWidget);
      expect(find.text('Tailor Application'), findsNothing);
    });

    testWidgets('renders Good Match and Bad Match fine-tuning feedback buttons, toggles state, and edits constraint tags', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1100, 900));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      final fakeApiService = _FakeFeedbackApiService();
      String? capturedFeedback;
      List<String> capturedTags = const [];
      String capturedReason = '';
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: sampleJob,
              apiService: fakeApiService,
              onFeedbackChanged: (val) => capturedFeedback = val,
              onFeedbackUpdated: (val, tags, reason) {
                capturedFeedback = val;
                capturedTags = tags;
                capturedReason = reason;
              },
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Fine-tune AI matching:'), findsOneWidget);
      expect(find.text('Good Match'), findsOneWidget);
      expect(find.text('Bad Match'), findsOneWidget);
      expect(find.text('Location / Visa'), findsNothing);
      expect(find.text('Other'), findsNothing);

      await tester.tap(find.text('Good Match'));
      await tester.pumpAndSettle();
      expect(capturedFeedback, equals('good'));
      expect(fakeApiService.lastFeedback, equals('good'));
      expect(fakeApiService.lastTags, isEmpty);
      expect(find.text('Location / Visa'), findsNothing);

      await tester.tap(find.text('Bad Match'));
      await tester.pumpAndSettle();
      expect(capturedFeedback, equals('bad'));
      expect(fakeApiService.lastFeedback, equals('bad'));
      expect(find.text('Location / Visa'), findsOneWidget);
      expect(find.text('Too Senior / YoE'), findsOneWidget);
      expect(find.text('Low Pay'), findsOneWidget);
      expect(find.text('Intern / Freelance / Type'), findsOneWidget);
      expect(find.text('Wrong Role / Domain'), findsOneWidget);
      expect(find.text('Stack Mismatch'), findsOneWidget);
      expect(find.text('Other'), findsOneWidget);

      await tester.tap(find.text('Location / Visa'));
      await tester.pumpAndSettle();
      expect(capturedTags, equals(['location']));
      expect(fakeApiService.lastTags, equals(['location']));

      await tester.tap(find.text('Too Senior / YoE'));
      await tester.pumpAndSettle();
      expect(capturedTags, equals(['location', 'yoe']));
      expect(fakeApiService.lastTags, equals(['location', 'yoe']));

      await tester.tap(find.text('Other'));
      await tester.pumpAndSettle();
      expect(capturedTags, equals(['location', 'yoe', 'other']));

      final reasonField = find.byType(TextField);
      expect(reasonField, findsOneWidget);
      await tester.enterText(reasonField, 'Consulting agency contract');
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(FilledButton, 'Save'));
      await tester.pumpAndSettle();
      expect(capturedReason, equals('Consulting agency contract'));
      expect(fakeApiService.lastReason, equals('Consulting agency contract'));
      expect(fakeApiService.lastTags, equals(['location', 'yoe', 'other']));

      await tester.tap(find.text('Good Match'));
      await tester.pumpAndSettle();
      expect(capturedFeedback, equals('good'));
      expect(capturedTags, isEmpty);
      expect(capturedReason, isEmpty);
      expect(fakeApiService.lastFeedback, equals('good'));
      expect(fakeApiService.lastTags, isEmpty);
      expect(fakeApiService.lastReason, isEmpty);
      expect(find.text('Location / Visa'), findsNothing);
      expect(find.text('Other'), findsNothing);
    });

    testWidgets('hydrates full job description lazily when list item omits rawDescription', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      final fakeApiService = _FakeFeedbackApiService();
      const lightJob = MatchedJob(
        jobId: 'job-lazy-1',
        title: 'Systems Engineer',
        company: 'CloudCore',
        location: 'Remote',
        isRemote: true,
        source: 'lever',
        url: 'https://example.com/jobs/lazy-1',
        postedDate: '2026-12-18',
        seniority: 'Mid-Level',
        summary: 'Short feed summary.',
        rawDescription: '',
        matchScore: 88,
        matchReasoning: 'Strong Go match.',
        techStack: ['Go'],
        isMatched: true,
      );
      fakeApiService.hydratedJobResult = lightJob.copyWith(
        rawDescription: 'Detailed full description loaded on demand from /api/jobs/id.',
      );

      MatchedJob? hydratedCallbackJob;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: lightJob,
              apiService: fakeApiService,
              onJobHydrated: (job) => hydratedCallbackJob = job,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(fakeApiService.fetchJobByIdCount, equals(1));
      expect(hydratedCallbackJob?.rawDescription, contains('Detailed full description loaded on demand'));
      expect(find.textContaining('Detailed full description loaded on demand'), findsOneWidget);
    });
  });
}
