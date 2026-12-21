import 'package:flutter/material.dart';
import 'package:flutter_dotenv/flutter_dotenv.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/services/fcm_service.dart';
import 'package:flutter_app/widgets/notifications_sheet.dart';

void main() {
  setUpAll(() {
    dotenv.loadFromString(envString: 'API_BASE_URL=http://localhost:8080');
  });

  group('FCMService unit tests', () {
    test('singleton instance exists and tap callback can be assigned', () async {
      final service = FCMService.instance;
      expect(service, isNotNull);

      String? tappedPayload;
      service.onNotificationTap = (payload) => tappedPayload = payload;

      expect(tappedPayload, isNull);
      service.onNotificationTap = null;
    });

    test('queues cold-start notification payload before listener attaches and replays once registered', () async {
      final service = FCMService.instance;
      service.onNotificationTap = null;

      service.handleNotificationData({'job_id': 'job-cold-123'});

      final received = <String>[];
      service.onNotificationTap = received.add;
      expect(received, equals(['job-cold-123']));

      service.handleNotificationData({'job_id': 'job-cold-123'});
      expect(received, equals(['job-cold-123']));

      service.handleNotificationData({'job_id': 'job-tailor-456', 'type': 'tailor_complete'});
      expect(received, equals(['job-cold-123', 'tailor:job-tailor-456']));

      service.onNotificationTap = null;
    });

    test('resolveNotificationPayload handles job_id, jobId, tailor types, and missing IDs', () {
      final service = FCMService.instance;
      expect(service.resolveNotificationPayload({'job_id': 'abc-1', 'type': 'high_match'}), equals('abc-1'));
      expect(service.resolveNotificationPayload({'jobId': 'abc-2'}), equals('abc-2'));
      expect(service.resolveNotificationPayload({'job_id': 'abc-3', 'type': 'application_ready'}), equals('tailor:abc-3'));
      expect(service.resolveNotificationPayload({'job_id': 'abc-4', 'type': 'tailor_completed'}), equals('tailor:abc-4'));
      expect(service.resolveNotificationPayload({'type': 'admin_alert'}), isNull);
      expect(service.resolveNotificationPayload({'job_id': '   '}), isNull);
    });

    test('triggers onMarkNotificationRead on cold start replay and mark_as_read action without opening job', () async {
      final service = FCMService.instance;
      service.onNotificationTap = null;
      service.onMarkNotificationRead = null;

      service.handleNotificationData({
        'notification_id': 'notif-cold-1',
        'job_id': 'job-cold-mark-1',
        'type': 'high_match',
      });

      final markedTargets = <String>[];
      final tappedTargets = <String>[];

      service.onMarkNotificationRead = (notificationId, jobId) async {
        markedTargets.add('${notificationId ?? ''}|${jobId ?? ''}');
      };
      service.onNotificationTap = tappedTargets.add;

      expect(markedTargets, equals(['notif-cold-1|job-cold-mark-1']));
      expect(tappedTargets, equals(['job-cold-mark-1']));

      service.handleNotificationData(
        {
          'notification_id': 'notif-action-2',
          'job_id': 'job-action-2',
        },
        markReadOnly: true,
      );

      expect(markedTargets, equals(['notif-cold-1|job-cold-mark-1', 'notif-action-2|job-action-2']));
      expect(tappedTargets, equals(['job-cold-mark-1']));

      service.onNotificationTap = null;
      service.onMarkNotificationRead = null;
    });
  });

  group('NotificationsSheet widget tests', () {
    testWidgets('renders empty placeholder when no notifications exist', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: NotificationsSheet(
              initialNotifications: [],
            ),
          ),
        ),
      );

      await tester.pump();
      expect(find.text('Notifications'), findsOneWidget);
      expect(find.text('No notifications yet'), findsOneWidget);
    });

    testWidgets('renders full AI reasoning and view job details button', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      final mockNotification = {
        'id': 'notif-123',
        'job_id': 'job-456',
        'title': 'High Match Found (92%): Principal Engineer',
        'message': 'New high match (92%) for Principal Engineer at Google.',
        'reasoning': 'Exceptional fit with deep Go concurrency and distributed consensus expertise.',
        'is_read': false,
        'created_at': DateTime.now().toIso8601String(),
      };

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: NotificationsSheet(
              initialNotifications: [mockNotification],
            ),
          ),
        ),
      );

      await tester.pump();
      expect(find.text('High Match Found (92%): Principal Engineer'), findsOneWidget);
      expect(find.text('AI Match Reasoning'), findsOneWidget);
      expect(
        find.text('Exceptional fit with deep Go concurrency and distributed consensus expertise.'),
        findsOneWidget,
      );
      expect(find.text('View Job Details'), findsOneWidget);
    });

    testWidgets('renders tailoring notification with View Documents and relative timestamp', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      final twoHoursAgo = DateTime.now().subtract(const Duration(hours: 2)).toUtc().toIso8601String();
      final mockTailorNotification = {
        'id': 'notif-tailor-1',
        'job_id': 'job-789',
        'title': 'Application Ready: Stripe',
        'message': 'Your tailored resume (1 p) and cover letter (1 p) for Staff Backend Engineer at Stripe are ready in Open-Overleaf.',
        'reasoning': '',
        'is_read': false,
        'created_at': twoHoursAgo,
      };

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: NotificationsSheet(
              initialNotifications: [mockTailorNotification],
            ),
          ),
        ),
      );

      await tester.pump();
      expect(find.text('Application Ready: Stripe'), findsOneWidget);
      expect(find.text('View Documents'), findsOneWidget);
      expect(find.text('2h ago'), findsOneWidget);
      expect(find.byIcon(Icons.description), findsOneWidget);
      expect(find.text('Mark read'), findsOneWidget);
    });

    testWidgets('hides per-item Mark read button on already read notifications', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      final readNotification = {
        'id': 'notif-read-1',
        'job_id': 'job-111',
        'title': 'High Match Found (85%): Staff Engineer',
        'message': 'Matched Staff Engineer role.',
        'reasoning': '',
        'is_read': true,
        'created_at': DateTime.now().toIso8601String(),
      };

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: NotificationsSheet(
              initialNotifications: [readNotification],
            ),
          ),
        ),
      );

      await tester.pump();
      expect(find.text('High Match Found (85%): Staff Engineer'), findsOneWidget);
      expect(find.text('Mark read'), findsNothing);
    });
  });
}
