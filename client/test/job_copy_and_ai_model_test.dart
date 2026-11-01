import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_dotenv/flutter_dotenv.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/models/job.dart';
import 'package:flutter_app/widgets/job_detail_panel.dart';

void main() {
  setUp(() {
    dotenv.loadFromString(envString: 'API_BASE_URL=http://localhost:8080');
  });

  group('MatchedJob Copyable Text and AI Model Tests', () {
    test('formats copyable text with company name and raw description', () {
      const job = MatchedJob(
        jobId: 'copy-job-1',
        title: 'Backend Engineer',
        company: 'Stripe',
        location: 'Remote',
        isRemote: true,
        source: 'greenhouse',
        url: 'https://example.com/job/stripe-1',
        postedDate: '2026-10-23',
        seniority: 'Senior',
        summary: 'Payments infrastructure role.',
        rawDescription: 'Join our team to build high-scale payment processing systems using Go and Postgres.',
        matchScore: 95,
        matchReasoning: 'Excellent Go experience.',
        techStack: ['Go', 'PostgreSQL'],
        isMatched: true,
        aiModel: 'gemini-2.5-flash',
      );

      expect(
        job.copyableText,
        equals('Company: Stripe\n\nJoin our team to build high-scale payment processing systems using Go and Postgres.'),
      );
    });

    test('falls back to summary in copyable text when raw description is empty', () {
      const job = MatchedJob(
        jobId: 'copy-job-2',
        title: 'Site Reliability Engineer',
        company: 'Datadog',
        location: 'New York, NY',
        isRemote: false,
        source: 'lever',
        url: 'https://example.com/job/datadog-1',
        postedDate: '2026-10-23',
        seniority: 'Mid-Level',
        summary: 'Observability platform engineering position.',
        rawDescription: '',
        matchScore: 88,
        matchReasoning: 'Strong Kubernetes background.',
        techStack: ['Kubernetes', 'Go'],
        isMatched: true,
      );

      expect(
        job.copyableText,
        equals('Company: Datadog\n\nObservability platform engineering position.'),
      );
    });

    test('parses ai_model correctly from json map response', () {
      final jsonPayload = {
        'job_id': 'job-model-3',
        'title': 'Machine Learning Engineer',
        'company': 'OpenAI',
        'location': 'San Francisco, CA',
        'is_remote': false,
        'source': 'ashby',
        'url': 'https://example.com/job/openai-1',
        'posted_date': '2026-10-23',
        'seniority': 'Senior',
        'summary': 'LLM post-training role.',
        'raw_description': 'RLHF and evaluation infrastructure.',
        'match_score': 98,
        'match_reasoning': 'Deep PyTorch and GPU cluster knowledge.',
        'tech_stack': ['Python', 'PyTorch'],
        'is_matched': true,
        'ai_model': 'mistral-small-2506',
      };

      final job = MatchedJob.fromJson(jsonPayload);
      expect(job.aiModel, equals('mistral-small-2506'));
    });

    test('preserves and updates aiModel in copyWith', () {
      const job = MatchedJob(
        jobId: 'job-copywith-4',
        title: 'Platform Engineer',
        company: 'Vercel',
        location: 'Remote',
        isRemote: true,
        source: 'greenhouse',
        url: 'https://example.com/job/vercel-1',
        postedDate: '2026-10-23',
        seniority: 'Senior',
        summary: 'Edge computing systems.',
        matchScore: 89,
        matchReasoning: 'Rust and edge network skills.',
        techStack: ['Rust'],
        isMatched: true,
        aiModel: 'gemini-2.5-flash',
      );

      final updatedJob = job.copyWith(aiModel: 'deepseek-v3');
      expect(updatedJob.aiModel, equals('deepseek-v3'));

      final unchangedJob = job.copyWith(isViewed: true);
      expect(unchangedJob.aiModel, equals('gemini-2.5-flash'));
    });
  });

  group('JobDetailPanel Admin AI Model Display and Copy Button Widget Tests', () {
    const adminJob = MatchedJob(
      jobId: 'panel-job-admin-1',
      title: 'Infrastructure Architect',
      company: 'HashiCorp',
      location: 'Remote',
      isRemote: true,
      source: 'greenhouse',
      url: 'https://example.com/job/hashi-1',
      postedDate: '2026-10-23',
      seniority: 'Staff',
      summary: 'Terraform cloud engineering.',
      rawDescription: 'Designing global multi-cloud infrastructure and Terraform modules.',
      matchScore: 94,
      matchReasoning: 'Deep IaC and cloud infrastructure expertise.',
      techStack: ['Terraform', 'Go'],
      isMatched: true,
      aiModel: 'gemini-2.5-flash',
    );

    testWidgets('renders AI model chip in match analysis and hero card when isAdmin is true', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: adminJob,
              isAdmin: true,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('gemini-2.5-flash'), findsOneWidget);
      expect(find.text('AI: gemini-2.5-flash'), findsOneWidget);
      expect(find.text('Copy JD'), findsWidgets);
    });

    testWidgets('hides AI model chip when isAdmin is false', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: adminJob,
              isAdmin: false,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('gemini-2.5-flash'), findsNothing);
      expect(find.text('AI: gemini-2.5-flash'), findsNothing);
      expect(find.text('Copy JD'), findsWidgets);
    });

    testWidgets('copies job description and company to clipboard on copy button tap', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      String? clipboardText;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        (MethodCall methodCall) async {
          if (methodCall.method == 'Clipboard.setData') {
            clipboardText = (methodCall.arguments as Map<dynamic, dynamic>)['text'] as String?;
            return null;
          }
          return null;
        },
      );

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: adminJob,
              isAdmin: true,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final copyButtonFinder = find.widgetWithText(OutlinedButton, 'Copy JD');
      expect(copyButtonFinder, findsOneWidget);

      await tester.ensureVisible(copyButtonFinder);
      await tester.pumpAndSettle();
      await tester.tap(copyButtonFinder);
      await tester.pumpAndSettle();

      expect(clipboardText, equals('Company: HashiCorp\n\nDesigning global multi-cloud infrastructure and Terraform modules.'));
      expect(find.text('Copied "HashiCorp" JD to clipboard'), findsOneWidget);
    });

    testWidgets('copies job url to clipboard on copy link button tap', (tester) async {
      await tester.binding.setSurfaceSize(const Size(1024, 768));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      String? clipboardText;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        (MethodCall methodCall) async {
          if (methodCall.method == 'Clipboard.setData') {
            clipboardText = (methodCall.arguments as Map<dynamic, dynamic>)['text'] as String?;
            return null;
          }
          return null;
        },
      );

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: JobDetailPanel(
              job: adminJob,
              isAdmin: true,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final copyLinkFinder = find.widgetWithText(OutlinedButton, 'Copy Link');
      expect(copyLinkFinder, findsOneWidget);

      await tester.tap(copyLinkFinder);
      await tester.pumpAndSettle();

      expect(clipboardText, equals('https://example.com/job/hashi-1'));
      expect(find.text('Job link copied to clipboard'), findsOneWidget);
    });
  });
}
