import 'dart:async';
import 'dart:convert';

import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';

import 'api_service.dart';

const String _notificationChannelId = 'job_cruiser_high_match';
const String _notificationChannelName = 'High Match Alerts';
const String _notificationChannelDescription =
    'Push alerts when a job matches above your threshold score.';
const String _markAsReadActionId = 'mark_as_read';

/// Handles FCM token registration, notification permission, and routing of
/// incoming messages to the correct destination in the app.
///
/// Call [initialize] once from main() after Firebase.initializeApp().
/// Call [registerTokenWithBackend] after every successful login so the
/// backend always has the current token for this device.
class FCMService {
  FCMService._();

  static final FCMService instance = FCMService._();

  FirebaseMessaging get _messaging => FirebaseMessaging.instance;

  static const AndroidNotificationChannel _highImportanceChannel =
      AndroidNotificationChannel(
    _notificationChannelId,
    _notificationChannelName,
    description: _notificationChannelDescription,
    importance: Importance.max,
  );

  final FlutterLocalNotificationsPlugin _localNotifications =
      FlutterLocalNotificationsPlugin();

  void Function(String jobId)? _onNotificationTap;
  Future<void> Function(String? notificationId, String? jobId)? _onMarkNotificationRead;
  String? _pendingTapPayload;
  ({String? notificationId, String? jobId})? _pendingMarkReadTarget;
  String? _lastDispatchedPayload;
  DateTime? _lastDispatchedAt;

  /// Callback invoked when the user taps a notification while the app is
  /// running or replays any cold-start notification payload once attached.
  void Function(String jobId)? get onNotificationTap => _onNotificationTap;

  set onNotificationTap(void Function(String jobId)? handler) {
    _onNotificationTap = handler;
    if (handler != null && _pendingTapPayload != null) {
      final pending = _pendingTapPayload!;
      _pendingTapPayload = null;
      _invokeTapHandler(handler, pending);
    }
  }

  /// Callback invoked when a push notification should be marked read in the backend.
  Future<void> Function(String? notificationId, String? jobId)? get onMarkNotificationRead =>
      _onMarkNotificationRead;

  set onMarkNotificationRead(
      Future<void> Function(String? notificationId, String? jobId)? handler) {
    _onMarkNotificationRead = handler;
    if (handler != null && _pendingMarkReadTarget != null) {
      final pending = _pendingMarkReadTarget!;
      _pendingMarkReadTarget = null;
      unawaited(handler(pending.notificationId, pending.jobId));
    }
  }

  /// Resolves the navigation payload string from raw FCM or local notification data maps.
  @visibleForTesting
  String? resolveNotificationPayload(Map<String, dynamic> data) {
    final String? rawJobId = (data['job_id'] ?? data['jobId'])?.toString().trim();
    if (rawJobId == null || rawJobId.isEmpty) {
      return null;
    }
    final String? type = data['type']?.toString().trim();
    if (type == 'tailor_complete' ||
        type == 'tailor_completed' ||
        type == 'application_ready') {
      return 'tailor:$rawJobId';
    }
    return rawJobId;
  }

  /// Extracts backend mark-as-read identifiers from raw FCM or local notification data.
  @visibleForTesting
  ({String? notificationId, String? jobId}) extractMarkReadTarget(Map<String, dynamic> data) {
    final rawNotificationId =
        (data['notification_id'] ?? data['notificationId'])?.toString().trim();
    final rawJobId = (data['job_id'] ?? data['jobId'])?.toString().trim();
    return (
      notificationId:
          rawNotificationId != null && rawNotificationId.isNotEmpty ? rawNotificationId : null,
      jobId: rawJobId != null && rawJobId.isNotEmpty ? rawJobId : null,
    );
  }

  /// Marks the notification read and optionally navigates to its target screen.
  @visibleForTesting
  void handleNotificationData(Map<String, dynamic> data, {bool markReadOnly = false}) {
    final markTarget = extractMarkReadTarget(data);
    if (markTarget.notificationId != null || markTarget.jobId != null) {
      final markHandler = _onMarkNotificationRead;
      if (markHandler == null) {
        _pendingMarkReadTarget = markTarget;
      } else {
        unawaited(markHandler(markTarget.notificationId, markTarget.jobId));
      }
    }

    if (markReadOnly) return;

    final payload = resolveNotificationPayload(data);
    if (payload == null) return;
    final handler = _onNotificationTap;
    if (handler == null) {
      _pendingTapPayload = payload;
      return;
    }
    _invokeTapHandler(handler, payload);
  }

  void _invokeTapHandler(void Function(String jobId) handler, String payload) {
    final now = DateTime.now();
    if (_lastDispatchedPayload == payload &&
        _lastDispatchedAt != null &&
        now.difference(_lastDispatchedAt!).inMilliseconds < 2000) {
      return;
    }
    _lastDispatchedPayload = payload;
    _lastDispatchedAt = now;
    handler(payload);
  }

  /// Requests notification permission from the OS, initialises the local
  /// notification channel, subscribes to foreground and tap events, and
  /// attempts to fetch the current FCM registration token.
  Future<void> initialize() async {
    if (kIsWeb) return;

    try {
      await _messaging.requestPermission(alert: true, badge: true, sound: true);
    } catch (_) {}

    try {
      await _localNotifications
          .resolvePlatformSpecificImplementation<
              AndroidFlutterLocalNotificationsPlugin>()
          ?.createNotificationChannel(_highImportanceChannel);

      const AndroidInitializationSettings androidSettings =
          AndroidInitializationSettings('@mipmap/ic_launcher');
      await _localNotifications.initialize(
        settings: const InitializationSettings(android: androidSettings),
        onDidReceiveNotificationResponse: _onLocalNotificationTap,
      );
    } catch (_) {}

    FirebaseMessaging.onMessage.listen(_handleForegroundMessage);
    FirebaseMessaging.onMessageOpenedApp.listen(_handleMessageTap);
    _messaging.onTokenRefresh.listen(_onTokenRefresh);

    await checkPendingLaunchNotification();
  }

  /// Re-checks cold-start launch notification sources once the Flutter UI and Android Activity are mounted.
  Future<void> checkPendingLaunchNotification() async {
    if (kIsWeb) return;

    try {
      final NotificationAppLaunchDetails? launchDetails =
          await _localNotifications.getNotificationAppLaunchDetails();
      if (launchDetails != null &&
          launchDetails.didNotificationLaunchApp &&
          launchDetails.notificationResponse != null) {
        _onLocalNotificationTap(launchDetails.notificationResponse!);
      }
    } catch (_) {}

    try {
      final RemoteMessage? initialMessage =
          await _messaging.getInitialMessage();
      if (initialMessage != null) {
        _handleMessageTap(initialMessage);
      }
    } catch (_) {}
  }

  /// Retrieves the current FCM device token and POSTs it to the backend.
  /// Safe to call every login — the backend upserts on the user record.
  Future<void> registerTokenWithBackend(ApiService apiService) async {
    if (kIsWeb) return;

    try {
      final String? token = await _messaging.getToken();
      if (token == null || token.isEmpty) return;
      await apiService.putFCMToken(token);
    } catch (_) {}
  }

  void _handleForegroundMessage(RemoteMessage message) {
    final String? title = message.notification?.title ?? message.data['title'] as String?;
    final String? body = message.notification?.body ?? message.data['body'] as String?;
    if (title == null && body == null) return;

    unawaited(_localNotifications.show(
      id: message.hashCode,
      title: title,
      body: body,
      notificationDetails: NotificationDetails(
        android: AndroidNotificationDetails(
          _notificationChannelId,
          _notificationChannelName,
          channelDescription: _notificationChannelDescription,
          importance: Importance.max,
          priority: Priority.max,
          playSound: true,
          enableVibration: true,
          visibility: NotificationVisibility.public,
          actions: const <AndroidNotificationAction>[
            AndroidNotificationAction(
              _markAsReadActionId,
              'Mark as read',
              showsUserInterface: false,
              cancelNotification: true,
            ),
          ],
        ),
      ),
      payload: jsonEncode(message.data),
    ));
  }

  void _handleMessageTap(RemoteMessage message) {
    handleNotificationData(message.data);
  }

  void _onLocalNotificationTap(NotificationResponse response) {
    if (response.payload == null || response.payload!.trim().isEmpty) return;
    final bool markReadOnly = response.actionId == _markAsReadActionId;
    try {
      final decoded = jsonDecode(response.payload!);
      if (decoded is Map<String, dynamic>) {
        handleNotificationData(decoded, markReadOnly: markReadOnly);
      } else if (decoded is Map) {
        handleNotificationData(Map<String, dynamic>.from(decoded), markReadOnly: markReadOnly);
      }
    } catch (_) {}
  }

  Future<void> _onTokenRefresh(String newToken) async {
    try {
      await ApiService().putFCMToken(newToken);
    } catch (_) {}
  }
}

/// Background message handler — must be a top-level function, not a method.
/// Flutter executes this in a separate isolate when the app is terminated or
/// in the background. It must initialize its own FlutterLocalNotificationsPlugin
/// instance since it cannot access the FCMService singleton from the main isolate.
@pragma('vm:entry-point')
Future<void> firebaseMessagingBackgroundHandler(RemoteMessage message) async {
  await Firebase.initializeApp();

  final String? title = message.notification?.title ?? message.data['title'] as String?;
  final String? body = message.notification?.body ?? message.data['body'] as String?;
  if (title == null && body == null) return;

  final FlutterLocalNotificationsPlugin localNotifications =
      FlutterLocalNotificationsPlugin();

  const AndroidInitializationSettings androidSettings =
      AndroidInitializationSettings('@mipmap/ic_launcher');
  await localNotifications.initialize(
    settings: const InitializationSettings(android: androidSettings),
  );

  await localNotifications
      .resolvePlatformSpecificImplementation<
          AndroidFlutterLocalNotificationsPlugin>()
      ?.createNotificationChannel(
        const AndroidNotificationChannel(
          _notificationChannelId,
          _notificationChannelName,
          description: _notificationChannelDescription,
          importance: Importance.max,
        ),
      );

  await localNotifications.show(
    id: message.hashCode,
    title: title,
    body: body,
    notificationDetails: NotificationDetails(
      android: AndroidNotificationDetails(
        _notificationChannelId,
        _notificationChannelName,
        channelDescription: _notificationChannelDescription,
        importance: Importance.max,
        priority: Priority.max,
        playSound: true,
        enableVibration: true,
        visibility: NotificationVisibility.public,
      ),
    ),
    payload: jsonEncode(message.data),
  );
}
