import 'dart:async';
import 'package:flutter/foundation.dart';
import 'package:dio/dio.dart';
import 'package:flutter_dotenv/flutter_dotenv.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:logger/logger.dart';
import '../models/job.dart';
import '../models/job_source_option.dart';
import '../models/application.dart';
import '../models/scraper_telemetry_models.dart';
import 'fcm_service.dart';

/// Central API Service handling network interactions with the Go Backend.
class ApiService {
  final Dio _dio = Dio();
  final FlutterSecureStorage _storage = const FlutterSecureStorage();
  final Logger _logger = Logger();

  static const String _tokenKey = 'jwt_token';
  static bool _cachedIsMasterAdmin = false;
  static Future<Map<String, dynamic>?>? _inFlightPreferencesFuture;
  static Map<String, dynamic>? _cachedPreferences;
  static DateTime? _cachedPreferencesAt;
  static const Duration _preferencesCacheTtl = Duration(seconds: 30);
  static Future<void>? _inFlightFcmRegistration;
  static String? _lastRegisteredFcmToken;
  static DateTime? _lastFcmRegisteredAt;
  static const Duration _fcmRegistrationCooldown = Duration(seconds: 60);
  static Future<List<JobSourceOption>>? _inFlightJobSourcesFuture;
  static List<JobSourceOption>? _cachedJobSources;
  static DateTime? _cachedJobSourcesAt;
  static const Duration _jobSourcesCacheTtl = Duration(minutes: 5);

  /// Returns whether the current authenticated user has master admin privileges.
  static bool get isMasterAdmin => _cachedIsMasterAdmin;

  /// Manually overrides or updates the cached master admin status.
  static void setCachedMasterAdmin(bool isAdmin) {
    _cachedIsMasterAdmin = isAdmin;
  }

  final String _baseUrl = _resolveBaseUrl();

  static String _resolveBaseUrl() {
    const compileTimeUrl = String.fromEnvironment('API_BASE_URL');
    if (compileTimeUrl.isNotEmpty) {
      return compileTimeUrl;
    }
    final envUrl = dotenv.isInitialized ? dotenv.env['API_BASE_URL'] : null;
    if (envUrl != null && envUrl.isNotEmpty) {
      return envUrl;
    }
    if (kIsWeb) {
      final origin = Uri.base.origin;
      if (origin.isNotEmpty && !origin.startsWith('file://')) {
        return '$origin/api';
      }
    }
    return 'http://localhost:8080/api';
  }

  ApiService() {
    _dio.options.baseUrl = _baseUrl;
    _dio.interceptors.add(
      InterceptorsWrapper(
        onRequest: (options, handler) async {
          final token = await getToken();
          if (token != null) {
            options.headers['Authorization'] = 'Bearer $token';
          }
          return handler.next(options);
        },
        onError: (error, handler) async {
          return handler.next(error);
        },
      ),
    );

    _dio.interceptors.add(
      LogInterceptor(
        requestBody: true,
        responseBody: true,
        requestHeader: true,
        responseHeader: true,
        request: true,
        error: true,
      ),
    );
  }

  /// Clears stored JWT token upon user logout.
  Future<void> clearToken() async {
    await _storage.delete(key: _tokenKey);
    _cachedIsMasterAdmin = false;
    _invalidatePreferencesCache();
    _lastRegisteredFcmToken = null;
    _lastFcmRegisteredAt = null;
  }

  static void _invalidatePreferencesCache() {
    _cachedPreferences = null;
    _cachedPreferencesAt = null;
    _inFlightPreferencesFuture = null;
  }

  /// Persists authentication token and triggers FCM device token registration.
  Future<void> saveToken(String token) async {
    await _storage.write(key: _tokenKey, value: token);
    unawaited(registerFCMToken());
  }

  /// Fetches the current FCM device token and registers it with the backend
  /// so push notifications can reach this device.
  Future<void> registerFCMToken() async {
    if (kIsWeb) return;
    if (_inFlightFcmRegistration != null) {
      await _inFlightFcmRegistration;
      return;
    }
    final pending = FCMService.instance.registerTokenWithBackend(this);
    _inFlightFcmRegistration = pending;
    try {
      await pending;
    } finally {
      if (identical(_inFlightFcmRegistration, pending)) {
        _inFlightFcmRegistration = null;
      }
    }
  }

  /// Sends the FCM device token to the backend for the authenticated user.
  Future<void> putFCMToken(String fcmToken) async {
    final now = DateTime.now();
    if (_lastRegisteredFcmToken == fcmToken &&
        _lastFcmRegisteredAt != null &&
        now.difference(_lastFcmRegisteredAt!) < _fcmRegistrationCooldown) {
      return;
    }
    try {
      await _dio.put('/notifications/fcm-token', data: {'fcm_token': fcmToken});
      _lastRegisteredFcmToken = fcmToken;
      _lastFcmRegisteredAt = DateTime.now();
    } catch (_) {}
  }

  /// Retrieves saved authentication token.
  Future<String?> getToken() async {
    return await _storage.read(key: _tokenKey);
  }

  /// Fetches authenticated user profile and persists refreshed session token when available.
  Future<Map<String, dynamic>?> fetchProfile() async {
    try {
      final response = await _dio.get('/user/me');
      final profileData = response.data as Map<String, dynamic>?;
      if (profileData != null) {
        if (profileData['token'] != null) {
          await saveToken(profileData['token'] as String);
        }
        if (profileData['is_master_admin'] is bool) {
          _cachedIsMasterAdmin = profileData['is_master_admin'] as bool;
        }
      }
      return profileData;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Checks whether the authenticated user is a master admin, querying the profile endpoint if not cached.
  Future<bool> checkIsMasterAdmin() async {
    if (_cachedIsMasterAdmin) return true;
    final profile = await fetchProfile();
    return (profile?['is_master_admin'] as bool?) ?? false;
  }

  /// Renews current session token with the backend and updates local storage.
  Future<String?> refreshToken() async {
    try {
      final response = await _dio.post('/auth/refresh');
      final responseData = response.data as Map<String, dynamic>?;
      if (responseData != null && responseData['token'] != null) {
        final renewedToken = responseData['token'] as String;
        await saveToken(renewedToken);
        return renewedToken;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Authenticates user with email and password.
  Future<Map<String, dynamic>?> login(String email, String password) async {
    try {
      final response = await _dio.post('/login', data: {
        'primary_email': email,
        'password': password,
      });
      final data = response.data;
      if (data != null && data['token'] != null) {
        await saveToken(data['token'] as String);
        if (data['is_master_admin'] is bool) {
          _cachedIsMasterAdmin = data['is_master_admin'] as bool;
        }
        return data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Registers a new user account.
  Future<bool> signup(String name, String email, String password) async {
    try {
      final response = await _dio.post('/signup', data: {
        'full_name': name,
        'primary_email': email,
        'password': password,
      });
      final data = response.data;
      if (data['token'] != null) {
        await saveToken(data['token'] as String);
        return true;
      }
      return false;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Authenticates user via Google SSO.
  Future<Map<String, dynamic>?> googleLogin(String idToken) async {
    try {
      final response = await _dio.post('/auth/google', data: {
        'id_token': idToken,
      });
      final data = response.data;
      if (data != null && data['token'] != null) {
        await saveToken(data['token'] as String);
        if (data['is_master_admin'] is bool) {
          _cachedIsMasterAdmin = data['is_master_admin'] as bool;
        }
        return data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Fetches raw scraped jobs from the backend.
  Future<List<MatchedJob>> fetchRawJobs({
    int limit = 50,
    int page = 1,
    String searchQuery = '',
    String source = 'all',
  }) async {
    try {
      final queryParams = <String, dynamic>{'limit': limit, 'page': page};
      if (searchQuery.trim().isNotEmpty) {
        queryParams['search'] = searchQuery.trim();
      }
      if (source != 'all' && source.trim().isNotEmpty) {
        queryParams['source'] = source.trim();
      }
      final response = await _dio.get(
        '/jobs',
        queryParameters: queryParams,
      );
      final data = response.data;
      if (data != null && data['data'] is List) {
        final List jobsList = data['data'] as List;
        return jobsList
            .map((item) => MatchedJob.fromJson(item as Map<String, dynamic>))
            .toList();
      }
      return [];
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Fetches AI matched and raw jobs for the current user matching specified filter parameters.
  Future<List<MatchedJob>> fetchMatchedJobs({
    int minScore = 0,
    int maxScore = 100,
    int? hours,
    int? days,
    String matchScope = 'all',
    bool remoteOnly = false,
    bool viewedOnly = false,
    bool unviewedOnly = false,
    String sortBy = 'score_desc',
    String applicationStatus = 'all',
    String searchQuery = '',
    String source = 'all',
    List<String> workModels = const [],
    List<String> employmentTypes = const [],
    List<String> seniorities = const [],
    int? salaryMin,
    String salaryCurrency = 'USD',
    String salaryPeriod = 'yearly',
    int? salaryMinUSD,
    bool salaryDisclosedOnly = false,
    int? maxRequiredYoE,
    bool easyApplyOnly = false,
    bool tailoredOnly = false,
    bool criteriaMetOnly = false,
    bool includeDescription = false,
    int limit = 50,
    int offset = 0,
  }) async {
    try {
      final queryParams = <String, dynamic>{
        'min_score': minScore,
        'max_score': maxScore,
        'match_scope': matchScope,
        'viewed_only': viewedOnly,
        'unviewed_only': unviewedOnly,
        'remote_only': remoteOnly,
        'sort_by': sortBy,
        'include_description': includeDescription,
        'limit': limit,
        'offset': offset,
      };

      if (hours != null && hours > 0) {
        queryParams['hours'] = hours;
      } else if (days != null && days > 0) {
        queryParams['days'] = days;
      }
      if (applicationStatus != 'all') {
        queryParams['application_status'] = applicationStatus;
      }
      if (searchQuery.trim().isNotEmpty) {
        queryParams['search'] = searchQuery.trim();
      }
      if (source != 'all' && source.trim().isNotEmpty) {
        queryParams['source'] = source.trim();
      }
      if (workModels.isNotEmpty) {
        queryParams['work_models'] = workModels.join(',');
      }
      if (employmentTypes.isNotEmpty) {
        queryParams['employment_types'] = employmentTypes.join(',');
      }
      if (seniorities.isNotEmpty) {
        queryParams['seniorities'] = seniorities.join(',');
      }
      if (salaryMin != null && salaryMin > 0) {
        queryParams['salary_min'] = salaryMin;
        queryParams['salary_currency'] = salaryCurrency.toUpperCase();
        queryParams['salary_period'] = salaryPeriod.toLowerCase();
      } else if (salaryMinUSD != null && salaryMinUSD > 0) {
        queryParams['salary_min_usd'] = salaryMinUSD;
      }
      if (salaryDisclosedOnly) {
        queryParams['salary_disclosed_only'] = true;
      }
      if (maxRequiredYoE != null && maxRequiredYoE > 0) {
        queryParams['max_yoe'] = maxRequiredYoE;
      }
      if (easyApplyOnly) {
        queryParams['easy_apply_only'] = true;
      }
      if (tailoredOnly) {
        queryParams['tailored_only'] = true;
      }
      if (criteriaMetOnly) {
        queryParams['criteria_met_only'] = true;
      }

      final response = await _dio.get(
        '/jobs/matched',
        queryParameters: queryParams,
      );


      final data = response.data;
      if (data != null && data['jobs'] is List) {
        final List jobsList = data['jobs'] as List;
        return jobsList
            .map((item) => MatchedJob.fromJson(item as Map<String, dynamic>))
            .toList();
      }
      return [];
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Marks a specific job as viewed by the authenticated user.
  Future<bool> markJobAsViewed(String jobId) async {
    if (jobId.isEmpty) return false;
    try {
      final response = await _dio.post('/jobs/$jobId/view');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches user applications tracked in the CRM.
  Future<List<JobApplication>> fetchApplications() async {
    try {
      final response = await _dio.get('/applications');
      final data = response.data;
      if (data != null && data['data'] is List) {
        final List appsList = data['data'] as List;
        return appsList
            .map((item) => JobApplication.fromJson(item as Map<String, dynamic>))
            .toList();
      }
      return [];
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Creates a new job application entry in the pipeline.
  Future<bool> createApplication(String jobId, String status) async {
    try {
      final response = await _dio.post('/applications', data: {
        'job_id': jobId,
        'status': status,
      });
      return response.statusCode == 201 || response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Updates the status of an existing application.
  Future<bool> updateApplicationStatus(String applicationId, String status) async {
    try {
      final response = await _dio.put(
        '/applications/$applicationId/status',
        data: {'status': status},
      );
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Removes an application from the tracking pipeline.
  Future<bool> deleteApplication(String applicationId) async {
    try {
      final response = await _dio.delete('/applications/$applicationId');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches a single job by its ID with full details and match metadata.
  Future<MatchedJob?> fetchJobById(String jobId) async {
    try {
      final response = await _dio.get('/jobs/$jobId');
      final data = response.data;
      if (data != null && data['data'] != null) {
        return MatchedJob.fromJson(data['data'] as Map<String, dynamic>);
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Dismisses / hides a job from the user's feed while keeping it in the database.
  Future<bool> dismissJob(String jobId) async {
    try {
      final response = await _dio.post('/jobs/$jobId/dismiss');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Restores a previously dismissed job back to the user's feed.
  Future<bool> undismissJob(String jobId) async {
    try {
      final response = await _dio.post('/jobs/$jobId/undismiss');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches saved user preferences, deduplicating concurrent requests and short-term caching reads.
  Future<Map<String, dynamic>?> fetchPreferences({bool forceRefresh = false}) async {
    final now = DateTime.now();
    if (!forceRefresh &&
        _cachedPreferences != null &&
        _cachedPreferencesAt != null &&
        now.difference(_cachedPreferencesAt!) < _preferencesCacheTtl) {
      return Map<String, dynamic>.from(_cachedPreferences!);
    }
    if (!forceRefresh && _inFlightPreferencesFuture != null) {
      final sharedResult = await _inFlightPreferencesFuture;
      return sharedResult != null ? Map<String, dynamic>.from(sharedResult) : null;
    }

    Future<Map<String, dynamic>?> load() async {
      try {
        final response = await _dio.get('/preferences');
        final data = response.data;
        if (data != null && data['data'] != null) {
          final Map<String, dynamic> res = Map<String, dynamic>.from(data['data'] as Map);
          res['has_preferences'] = data['has_preferences'] ?? false;
          _cachedPreferences = Map<String, dynamic>.from(res);
          _cachedPreferencesAt = DateTime.now();
          return res;
        }
        return null;
      } on DioException catch (e) {
        _logger.e(e.response?.data);
        return null;
      } catch (e) {
        _logger.e(e);
        return null;
      }
    }

    final future = load();
    _inFlightPreferencesFuture = future;
    try {
      final result = await future;
      return result != null ? Map<String, dynamic>.from(result) : null;
    } finally {
      if (identical(_inFlightPreferencesFuture, future)) {
        _inFlightPreferencesFuture = null;
      }
    }
  }

  /// Saves user preferences to the backend.
  Future<bool> savePreferences(Map<String, dynamic> preferenceData) async {
    try {
      final response = await _dio.post('/preferences', data: preferenceData);
      if (response.statusCode == 200) {
        _invalidatePreferencesCache();
      }
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Saves user personal profile and structured resume details to the backend.
  Future<bool> saveProfile(Map<String, dynamic> profileData) async {
    try {
      final response = await _dio.post('/user/profile', data: profileData);
      if (response.statusCode == 200) {
        _invalidatePreferencesCache();
      }
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Parses raw CV text using Gemini AI via backend endpoint.
  Future<Map<String, dynamic>?> parseCVWithGemini(String rawCVText) async {
    try {
      final response = await _dio.post('/user/parse-cv', data: {
        'raw_cv_text': rawCVText,
      });
      final data = response.data;
      if (data != null && data['data'] != null) {
        return Map<String, dynamic>.from(data['data'] as Map);
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Fetches whitelisted email addresses for Master Admin.
  Future<List<Map<String, dynamic>>> fetchWhitelistedEmails() async {
    try {
      final response = await _dio.get('/admin/whitelisted-emails');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Adds a new email to the access whitelist.
  Future<bool> addWhitelistedEmail(String email, String notes) async {
    try {
      final response = await _dio.post('/admin/whitelisted-emails', data: {
        'email': email,
        'notes': notes,
      });
      return response.statusCode == 201 || response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Removes an email from the whitelist.
  Future<bool> deleteWhitelistedEmail(String id) async {
    try {
      final response = await _dio.delete('/admin/whitelisted-emails/$id');
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches pending keyword recommendations.
  Future<List<Map<String, dynamic>>> fetchPendingKeywords() async {
    try {
      final response = await _dio.get('/admin/keywords/pending');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Approves or rejects a pending keyword suggestion.
  Future<bool> approveKeyword(String suggestionId, bool approve) async {
    try {
      final response = await _dio.post('/admin/keywords/approve', data: {
        'suggestion_id': suggestionId,
        'approve': approve,
      });
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Records explicit positive ('good'), negative ('bad'), or cleared ('clear') match feedback with optional constraint tags for AI calibration.
  Future<bool> submitMatchFeedback(
    String jobId,
    String feedback, {
    String reason = '',
    List<String> tags = const [],
  }) async {
    try {
      final response = await _dio.post(
        '/jobs/$jobId/feedback',
        data: {
          'feedback': feedback,
          'reason': reason,
          'tags': tags,
        },
      );
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches current AI match engine status (whether background processing is active).
  Future<Map<String, dynamic>> fetchMatchStatus() async {
    try {
      final response = await _dio.get('/jobs/match-status');
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return {'is_evaluating': false, 'pending_count': 0};
    } catch (e) {
      _logger.e(e);
      return {'is_evaluating': false, 'pending_count': 0};
    }
  }

  /// Fetches ATS-grade per-user matched jobs analytics and AI calibration metrics.
  Future<Map<String, dynamic>?> fetchMatchedJobsStats({int days = 30}) async {
    try {
      final response = await _dio.get('/jobs/matched/stats', queryParameters: {'days': days});
      if (response.statusCode == 200 && response.data is Map<String, dynamic>) {
        return Map<String, dynamic>.from(response.data as Map);
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Fetches all known job sources from the backend summary table for filter menus.
  Future<List<JobSourceOption>> fetchJobSources({bool forceRefresh = false}) async {
    if (!forceRefresh &&
        _cachedJobSources != null &&
        _cachedJobSourcesAt != null &&
        DateTime.now().difference(_cachedJobSourcesAt!) < _jobSourcesCacheTtl) {
      return _cachedJobSources!;
    }
    if (!forceRefresh && _inFlightJobSourcesFuture != null) {
      return _inFlightJobSourcesFuture!;
    }

    final future = () async {
      try {
        final response = await _dio.get('/jobs/sources');
        final data = response.data;
        if (response.statusCode == 200 && data is Map && data['sources'] is List) {
          final parsed = (data['sources'] as List)
              .whereType<Map>()
              .map((entry) => JobSourceOption.fromJson(Map<String, dynamic>.from(entry)))
              .where((item) => item.key.isNotEmpty)
              .toList();
          _cachedJobSources = parsed;
          _cachedJobSourcesAt = DateTime.now();
          return parsed;
        }
        return _cachedJobSources ?? const <JobSourceOption>[];
      } catch (e) {
        _logger.e(e);
        return _cachedJobSources ?? const <JobSourceOption>[];
      } finally {
        _inFlightJobSourcesFuture = null;
      }
    }();

    _inFlightJobSourcesFuture = future;
    return future;
  }

  /// Fetches active USD-based FX conversion rates for salary comparison UI.
  Future<Map<String, double>> fetchCurrencyRates() async {
    try {
      final response = await _dio.get('/currencies/rates');
      if (response.statusCode == 200 && response.data is Map && response.data['rates'] is Map) {
        final rawRates = response.data['rates'] as Map;
        final Map<String, double> parsed = {};
        rawRates.forEach((key, value) {
          if (value is num) {
            parsed[key.toString().toUpperCase()] = value.toDouble();
          }
        });
        return parsed;
      }
      return {'USD': 1.0, 'INR': 85.0, 'EUR': 0.92, 'GBP': 0.79};
    } catch (e) {
      _logger.e(e);
      return {'USD': 1.0, 'INR': 85.0, 'EUR': 0.92, 'GBP': 0.79};
    }
  }

  /// Fetches active master keywords dictionary for Master Admin.
  Future<List<Map<String, dynamic>>> fetchMasterKeywordsForAdmin() async {
    try {
      final response = await _dio.get('/admin/keywords/master');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Manually adds a new keyword to the master dictionary.
  Future<bool> addMasterKeyword(String keyword, String category) async {
    try {
      final response = await _dio.post('/admin/keywords/manual', data: {
        'keyword': keyword,
        'category': category,
      });
      return response.statusCode == 201 || response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Manually adds multiple keywords to the master dictionary.
  Future<({int addedCount, List<String> added, List<String> skipped})> addMasterKeywords(
    List<String> keywords, {
    String category = 'scraper',
  }) async {
    final cleanKeywords = keywords
        .map((k) => k.trim())
        .where((k) => k.isNotEmpty)
        .toList();

    if (cleanKeywords.isEmpty) {
      return (addedCount: 0, added: <String>[], skipped: <String>[]);
    }

    // Try batch request first by sending comma-separated keywords to backend
    try {
      final response = await _dio.post('/admin/keywords/manual', data: {
        'keyword': cleanKeywords.join(', '),
        'category': category,
      });

      if (response.statusCode == 201 || response.statusCode == 200) {
        final data = response.data;
        if (data is Map) {
          final added = data['added'] is List
              ? List<String>.from(data['added'] as List)
              : cleanKeywords;
          final duplicates = data['duplicates'] is List
              ? List<String>.from(data['duplicates'] as List)
              : <String>[];
          final count = (data['added_count'] as num?)?.toInt() ?? added.length;
          return (
            addedCount: count,
            added: added,
            skipped: duplicates,
          );
        }
        return (
          addedCount: cleanKeywords.length,
          added: cleanKeywords,
          skipped: <String>[],
        );
      }
    } catch (e) {
      _logger.w('Batch keyword addition failed or unhandled, trying individually: $e');
    }

    // Fallback: Add individually to accurately track successes and existing items
    final added = <String>[];
    final skipped = <String>[];

    for (final kw in cleanKeywords) {
      final success = await addMasterKeyword(kw, category);
      if (success) {
        added.add(kw);
      } else {
        skipped.add(kw);
      }
    }

    return (
      addedCount: added.length,
      added: added,
      skipped: skipped,
    );
  }

  /// Deletes a master keyword by ID.
  Future<bool> deleteMasterKeyword(int id) async {
    try {
      final response = await _dio.delete('/admin/keywords/master/$id');
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Saves self-hosted open-overleaf configuration.
  Future<bool> saveOverleafConfig({
    required String deploymentUrl,
    String? mcpSecret,
    String? projectName,
    String? resumeTemplatePath,
    String? coverLetterTemplatePath,
    bool? autoSyncProfile,
    int? syncIntervalHours,
  }) async {
    try {
      final payload = <String, dynamic>{
        'deployment_url': deploymentUrl,
      };
      if (mcpSecret != null && mcpSecret.isNotEmpty) {
        payload['mcp_secret'] = mcpSecret;
      }
      if (projectName != null && projectName.isNotEmpty) {
        payload['project_name'] = projectName;
      }
      if (resumeTemplatePath != null && resumeTemplatePath.isNotEmpty) {
        payload['resume_template_path'] = resumeTemplatePath;
      }
      if (coverLetterTemplatePath != null && coverLetterTemplatePath.isNotEmpty) {
        payload['cover_letter_template_path'] = coverLetterTemplatePath;
      }
      if (autoSyncProfile != null) {
        payload['auto_sync_profile'] = autoSyncProfile;
      }
      if (syncIntervalHours != null) {
        payload['sync_interval_hours'] = syncIntervalHours;
      }
      final response = await _dio.post('/overleaf/config', data: payload);
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches available baseline LaTeX templates from Open-Overleaf.
  Future<Map<String, dynamic>?> fetchTemplates() async {
    try {
      final response = await _dio.get('/tailor/templates');
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Re-seeds default baseline resume and cover letter templates in Open-Overleaf.
  Future<bool> seedDefaultTemplates() async {
    try {
      final response = await _dio.post('/tailor/templates/seed');
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches self-hosted open-overleaf configuration.
  Future<Map<String, dynamic>?> fetchOverleafConfig() async {
    try {
      final response = await _dio.get('/overleaf/config');
      if (response.data is Map<String, dynamic>) {
        final Map<String, dynamic> rawMap = response.data as Map<String, dynamic>;
        if (rawMap['data'] is Map<String, dynamic>) {
          return Map<String, dynamic>.from(rawMap['data'] as Map);
        }
        return rawMap;
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Synchronizes candidate profile and Quick Fill files bidirectionally with Open-Overleaf.
  Future<Map<String, dynamic>?> syncProfileToOverleaf({String direction = 'auto'}) async {
    try {
      final response = await _dio.post(
        '/overleaf/sync-profile',
        data: {'direction': direction},
      );
      if (response.statusCode == 200 && response.data is Map<String, dynamic>) {
        return Map<String, dynamic>.from(response.data as Map);
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Fetches registered users for Master Admin management.
  Future<List<Map<String, dynamic>>> fetchUsersForAdmin() async {
    try {
      final response = await _dio.get('/admin/users');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Toggles AI matching enabled setting for a specific user (Master Admin only).
  Future<bool> toggleUserAIMatching(String userId, bool enabled) async {
    try {
      final response = await _dio.put('/admin/users/$userId/ai-matching', data: {
        'enabled': enabled,
      });
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches scraper telemetry stats (Master Admin only).
  Future<Map<String, dynamic>?> fetchScraperStats() async {
    try {
      final response = await _dio.get('/admin/scraper-stats');
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Fetches strongly-typed scraper telemetry dataset for dashboard analytics.
  Future<ScraperTelemetryData?> fetchScraperTelemetryData({bool forceRefresh = false}) async {
    try {
      final response = await _dio.get(
        '/admin/scraper-stats',
        queryParameters: forceRefresh ? {'force': 'true'} : null,
      );
      if (response.data is Map<String, dynamic>) {
        return ScraperTelemetryData.fromJson(response.data as Map<String, dynamic>);
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Fetches operational status of the AI matching pipeline (Master Admin only).
  Future<Map<String, dynamic>?> fetchAIPipelineStatus() async {
    try {
      final response = await _dio.get('/admin/pipeline/status');
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Restarts and resets circuit breaker counters on the AI matching pipeline (Master Admin only).
  Future<bool> restartAIPipeline() async {
    try {
      final response = await _dio.post('/admin/pipeline/restart');
      return response.statusCode == 200;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Triggers AI resume tailoring for the given job and compiles via the user's open-overleaf instance.
  /// Returns the response map containing pdf_base64, version_id, pdf_web_url, and compile_result.
  Future<Map<String, dynamic>?> tailorResume({
    required String jobId,
    int targetPages = 1,
  }) async {
    try {
      final response = await _dio.post(
        '/tailor/resume',
        data: {
          'job_id': jobId,
          'target_pages': targetPages,
        },
        options: Options(receiveTimeout: const Duration(seconds: 120)),
      );
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      if (e.response?.data is Map<String, dynamic>) {
        final data = Map<String, dynamic>.from(e.response!.data as Map);
        data['status_code'] = e.response?.statusCode;
        return data;
      }
      return {'error': e.message ?? 'Network error', 'status_code': e.response?.statusCode};
    } catch (e) {
      _logger.e(e);
      return {'error': e.toString()};
    }
  }

  /// Triggers AI cover letter generation for the given job and compiles via the user's open-overleaf instance.
  /// Returns the response map containing pdf_base64, cover_letter_id, pdf_web_url, and compile_result.
  Future<Map<String, dynamic>?> generateCoverLetter({required String jobId}) async {
    try {
      final response = await _dio.post(
        '/tailor/cover-letter',
        data: {'job_id': jobId},
        options: Options(receiveTimeout: const Duration(seconds: 120)),
      );
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      if (e.response?.data is Map<String, dynamic>) {
        final data = Map<String, dynamic>.from(e.response!.data as Map);
        data['status_code'] = e.response?.statusCode;
        return data;
      }
      return {'error': e.message ?? 'Network error', 'status_code': e.response?.statusCode};
    } catch (e) {
      _logger.e(e);
      return {'error': e.toString()};
    }
  }

  /// Fetches the list of saved resume versions for the current user, ordered newest first.
  Future<List<Map<String, dynamic>>> fetchResumeVersions() async {
    try {
      final response = await _dio.get('/resume-versions');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Re-fetches the PDF base64 for a saved resume version by re-reading it from open-overleaf via MCP.
  Future<Map<String, dynamic>?> fetchResumeVersionPDF(String versionId) async {
    try {
      final response = await _dio.get(
        '/resume-versions/$versionId/pdf',
        options: Options(receiveTimeout: const Duration(seconds: 60)),
      );
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Deletes a resume version reference from Postgres. The LaTeX in open-overleaf is retained.
  Future<bool> deleteResumeVersion(String versionId) async {
    try {
      final response = await _dio.delete('/resume-versions/$versionId');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Marks a resume version as the user's default, clearing the flag on all other versions.
  Future<bool> setDefaultResumeVersion(String versionId) async {
    try {
      final response = await _dio.put('/resume-versions/$versionId/default');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches the list of saved cover letter versions for the current user, ordered newest first.
  Future<List<Map<String, dynamic>>> fetchCoverLetterVersions() async {
    try {
      final response = await _dio.get('/cover-letters');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Re-fetches the PDF base64 for a saved cover letter version from open-overleaf.
  Future<Map<String, dynamic>?> fetchCoverLetterPDF(String coverLetterId) async {
    try {
      final response = await _dio.get(
        '/cover-letters/$coverLetterId/pdf',
        options: Options(receiveTimeout: const Duration(seconds: 60)),
      );
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return null;
    } catch (e) {
      _logger.e(e);
      return null;
    }
  }

  /// Deletes a cover letter version reference from Postgres.
  Future<bool> deleteCoverLetterVersion(String coverLetterId) async {
    try {
      final response = await _dio.delete('/cover-letters/$coverLetterId');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Deletes both resume and cover letter versions for a job application from Postgres.
  Future<bool> deleteJobDocuments(String jobId) async {
    try {
      final response = await _dio.delete('/tailor/jobs/$jobId/documents');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Triggers background asynchronous tailoring for both Resume and Cover Letter.
  /// Returns immediately with 202 Accepted acknowledgement.
  Future<Map<String, dynamic>?> tailorApplicationAsync({
    required String jobId,
    int? targetResumePages,
    int? targetCoverLetterPages,
  }) async {
    try {
      final payload = <String, dynamic>{'job_id': jobId};
      if (targetResumePages != null && targetResumePages > 0) {
        payload['target_resume_pages'] = targetResumePages;
      }
      if (targetCoverLetterPages != null && targetCoverLetterPages > 0) {
        payload['target_cover_letter_pages'] = targetCoverLetterPages;
      }
      final response = await _dio.post(
        '/tailor/application-async',
        data: payload,
      );
      if (response.data is Map<String, dynamic>) {
        return response.data as Map<String, dynamic>;
      }
      return null;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      if (e.response?.data is Map<String, dynamic>) {
        final data = Map<String, dynamic>.from(e.response!.data as Map);
        data['status_code'] = e.response?.statusCode;
        return data;
      }
      return {'error': e.message ?? 'Network error', 'status_code': e.response?.statusCode};
    } catch (e) {
      _logger.e(e);
      return {'error': e.toString()};
    }
  }

  /// Fetches user notifications.
  Future<List<Map<String, dynamic>>> fetchNotifications() async {
    try {
      final response = await _dio.get('/notifications');
      final data = response.data;
      if (data != null && data['data'] is List) {
        return List<Map<String, dynamic>>.from(data['data'] as List);
      }
      return [];
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return [];
    } catch (e) {
      _logger.e(e);
      return [];
    }
  }

  /// Marks a specific notification as read.
  Future<bool> markNotificationRead(String id) async {
    try {
      final response = await _dio.post('/notifications/$id/read');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Marks all notifications linked to the given job ID as read.
  Future<bool> markNotificationsReadByJob(String jobId) async {
    try {
      final response = await _dio.post('/notifications/by-job/$jobId/read');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Marks all user notifications as read.
  Future<bool> markAllNotificationsRead() async {
    try {
      final response = await _dio.post('/notifications/read-all');
      return response.statusCode == 200;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return false;
    } catch (e) {
      _logger.e(e);
      return false;
    }
  }

  /// Fetches count of unread notifications.
  Future<int> fetchUnreadNotificationsCount() async {
    try {
      final response = await _dio.get('/notifications/unread-count');
      final data = response.data;
      if (data != null && data['unread_count'] is int) {
        return data['unread_count'] as int;
      }
      return 0;
    } on DioException catch (e) {
      _logger.e(e.response?.data);
      return 0;
    } catch (e) {
      _logger.e(e);
      return 0;
    }
  }
}

