import 'dart:convert';
import 'package:shared_preferences/shared_preferences.dart';
import '../utils/currency_converter.dart';
import 'job.dart';

/// Immutable model representing the active filtering and sorting configuration for job listings.
class JobFilterState {
  const JobFilterState({
    this.matchScope = 'all',
    this.minScore = 0,
    this.maxScore = 100,
    int? recencyHours,
    int? recencyDays,
    this.viewMode = 'all',
    this.workModel = 'all',
    this.applicationStatus = 'all',
    this.sortBy = 'score_desc',
    this.searchQuery = '',
    this.source = 'all',
    this.workModels = const [],
    this.employmentTypes = const [],
    this.seniorities = const [],
    this.salaryMin,
    this.salaryCurrency = 'USD',
    this.salaryPeriod = 'yearly',
    this.salaryMinUSD,
    this.salaryDisclosedOnly = false,
    this.maxRequiredYoE,
    this.easyApplyOnly = false,
    this.tailoredOnly = false,
    this.criteriaMetOnly = false,
  }) : recencyHours = recencyHours ?? (recencyDays != null ? recencyDays * 24 : null);

  static const String storageKey = 'jobcruiser_filter_state_v1';

  final String matchScope;
  final int minScore;
  final int maxScore;
  final int? recencyHours;
  final String viewMode;
  final String workModel;
  final String applicationStatus;
  final String sortBy;
  final String searchQuery;
  final String source;
  final List<String> workModels;
  final List<String> employmentTypes;
  final List<String> seniorities;
  final int? salaryMin;
  final String salaryCurrency;
  final String salaryPeriod;
  final int? salaryMinUSD;
  final bool salaryDisclosedOnly;
  final int? maxRequiredYoE;
  final bool easyApplyOnly;
  final bool tailoredOnly;
  final bool criteriaMetOnly;

  /// Effective minimum compensation converted on the fly into annualized USD using [fxRates].
  int effectiveSalaryMinUSD([Map<String, double> fxRates = const {}]) {
    if (salaryMin != null && salaryMin! > 0) {
      return CurrencyConverter.convertToAnnualUSD(
        amount: salaryMin!.toDouble(),
        currency: salaryCurrency,
        period: salaryPeriod,
        rates: fxRates,
      ).round();
    }
    return salaryMinUSD ?? 0;
  }

  /// Returns true if a compensation floor is currently configured.
  bool get hasSalaryMinimum => (salaryMin != null && salaryMin! > 0) || (salaryMinUSD != null && salaryMinUSD! > 0);

  /// Returns legacy days count calculated from hours.
  int? get recencyDays => recencyHours != null ? (recencyHours! / 24).round() : null;

  /// Returns true if all filter dimensions match their default values.
  bool get isDefault {
    return matchScope == 'all' &&
        minScore == 0 &&
        maxScore == 100 &&
        recencyHours == null &&
        viewMode == 'all' &&
        workModel == 'all' &&
        applicationStatus == 'all' &&
        sortBy == 'score_desc' &&
        searchQuery.isEmpty &&
        source == 'all' &&
        workModels.isEmpty &&
        employmentTypes.isEmpty &&
        seniorities.isEmpty &&
        !hasSalaryMinimum &&
        !salaryDisclosedOnly &&
        maxRequiredYoE == null &&
        !easyApplyOnly &&
        !tailoredOnly &&
        !criteriaMetOnly;
  }

  /// Calculates the number of non-default filter settings currently active.
  int get activeFilterCount {
    var count = 0;
    if (matchScope != 'all') count++;
    if (minScore > 0 || maxScore < 100) count++;
    if (recencyHours != null && recencyHours! > 0) count++;
    if (viewMode != 'all') count++;
    if (workModel != 'all') count++;
    if (applicationStatus != 'all') count++;
    if (sortBy != 'score_desc') count++;
    if (searchQuery.trim().isNotEmpty) count++;
    if (source != 'all') count++;
    if (workModels.isNotEmpty) count++;
    if (employmentTypes.isNotEmpty) count++;
    if (seniorities.isNotEmpty) count++;
    if (hasSalaryMinimum) count++;
    if (salaryDisclosedOnly) count++;
    if (maxRequiredYoE != null && maxRequiredYoE! > 0) count++;
    if (easyApplyOnly) count++;
    if (tailoredOnly) count++;
    if (criteriaMetOnly) count++;
    return count;
  }

  /// Returns a clean default instance of [JobFilterState].
  JobFilterState reset() {
    return const JobFilterState();
  }

  /// Creates a copy of [JobFilterState] with selectively replaced fields.
  JobFilterState copyWith({
    String? matchScope,
    int? minScore,
    int? maxScore,
    int? Function()? recencyHours,
    int? Function()? recencyDays,
    String? viewMode,
    String? workModel,
    String? applicationStatus,
    String? sortBy,
    String? searchQuery,
    String? source,
    List<String>? workModels,
    List<String>? employmentTypes,
    List<String>? seniorities,
    int? Function()? salaryMin,
    String? salaryCurrency,
    String? salaryPeriod,
    int? Function()? salaryMinUSD,
    bool? salaryDisclosedOnly,
    int? Function()? maxRequiredYoE,
    bool? easyApplyOnly,
    bool? tailoredOnly,
    bool? criteriaMetOnly,
  }) {
    int? resolvedHours;
    if (recencyHours != null) {
      resolvedHours = recencyHours();
    } else if (recencyDays != null) {
      final daysVal = recencyDays();
      resolvedHours = daysVal != null ? daysVal * 24 : null;
    } else {
      resolvedHours = this.recencyHours;
    }

    return JobFilterState(
      matchScope: matchScope ?? this.matchScope,
      minScore: minScore ?? this.minScore,
      maxScore: maxScore ?? this.maxScore,
      recencyHours: resolvedHours,
      viewMode: viewMode ?? this.viewMode,
      workModel: workModel ?? this.workModel,
      applicationStatus: applicationStatus ?? this.applicationStatus,
      sortBy: sortBy ?? this.sortBy,
      searchQuery: searchQuery ?? this.searchQuery,
      source: source ?? this.source,
      workModels: workModels ?? this.workModels,
      employmentTypes: employmentTypes ?? this.employmentTypes,
      seniorities: seniorities ?? this.seniorities,
      salaryMin: salaryMin != null ? salaryMin() : this.salaryMin,
      salaryCurrency: salaryCurrency ?? this.salaryCurrency,
      salaryPeriod: salaryPeriod ?? this.salaryPeriod,
      salaryMinUSD: salaryMinUSD != null ? salaryMinUSD() : this.salaryMinUSD,
      salaryDisclosedOnly: salaryDisclosedOnly ?? this.salaryDisclosedOnly,
      maxRequiredYoE: maxRequiredYoE != null ? maxRequiredYoE() : this.maxRequiredYoE,
      easyApplyOnly: easyApplyOnly ?? this.easyApplyOnly,
      tailoredOnly: tailoredOnly ?? this.tailoredOnly,
      criteriaMetOnly: criteriaMetOnly ?? this.criteriaMetOnly,
    );
  }

  /// Converts the current state to a JSON-encodable map.
  Map<String, dynamic> toJson() {
    return {
      'match_scope': matchScope,
      'min_score': minScore,
      'max_score': maxScore,
      'recency_hours': recencyHours,
      'recency_days': recencyDays,
      'view_mode': viewMode,
      'work_model': workModel,
      'application_status': applicationStatus,
      'sort_by': sortBy,
      'search_query': searchQuery,
      'source': source,
      'work_models': workModels,
      'employment_types': employmentTypes,
      'seniorities': seniorities,
      'salary_min': salaryMin,
      'salary_currency': salaryCurrency,
      'salary_period': salaryPeriod,
      'salary_min_usd': salaryMinUSD,
      'salary_disclosed_only': salaryDisclosedOnly,
      'max_required_yoe': maxRequiredYoE,
      'easy_apply_only': easyApplyOnly,
      'tailored_only': tailoredOnly,
      'criteria_met_only': criteriaMetOnly,
    };
  }

  /// Constructs a [JobFilterState] from a JSON map.
  factory JobFilterState.fromJson(Map<String, dynamic> json) {
    int? hours = (json['recency_hours'] as num?)?.toInt();
    if (hours == null && json['recency_days'] != null) {
      final days = (json['recency_days'] as num?)?.toInt();
      if (days != null && days > 0) {
        hours = days * 24;
      }
    }
    final legacyUSD = (json['salary_min_usd'] as num?)?.toInt();
    final parsedSalaryMin = (json['salary_min'] as num?)?.toInt() ?? legacyUSD;

    return JobFilterState(
      matchScope: json['match_scope'] as String? ?? 'all',
      minScore: (json['min_score'] as num?)?.toInt() ?? 0,
      maxScore: (json['max_score'] as num?)?.toInt() ?? 100,
      recencyHours: hours,
      viewMode: json['view_mode'] as String? ?? 'all',
      workModel: json['work_model'] as String? ?? 'all',
      applicationStatus: json['application_status'] as String? ?? 'all',
      sortBy: json['sort_by'] as String? ?? 'score_desc',
      searchQuery: json['search_query'] as String? ?? '',
      source: json['source'] as String? ?? 'all',
      workModels: List<String>.from(json['work_models'] as List? ?? const []),
      employmentTypes: List<String>.from(json['employment_types'] as List? ?? const []),
      seniorities: List<String>.from(json['seniorities'] as List? ?? const []),
      salaryMin: parsedSalaryMin,
      salaryCurrency: (json['salary_currency'] as String?)?.toUpperCase() ?? 'USD',
      salaryPeriod: (json['salary_period'] as String?)?.toLowerCase() ?? 'yearly',
      salaryMinUSD: legacyUSD,
      salaryDisclosedOnly: json['salary_disclosed_only'] as bool? ?? false,
      maxRequiredYoE: (json['max_required_yoe'] as num?)?.toInt(),
      easyApplyOnly: json['easy_apply_only'] as bool? ?? false,
      tailoredOnly: json['tailored_only'] as bool? ?? false,
      criteriaMetOnly: json['criteria_met_only'] as bool? ?? false,
    );
  }


  /// Loads saved filter preferences from persistent local storage.
  static Future<JobFilterState> loadFromStorage() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final raw = prefs.getString(storageKey);
      if (raw != null && raw.isNotEmpty) {
        final decoded = jsonDecode(raw) as Map<String, dynamic>;
        return JobFilterState.fromJson(decoded);
      }
    } catch (_) {}
    return const JobFilterState();
  }

  /// Persists current filter settings to local device storage.
  Future<void> saveToStorage() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      await prefs.setString(storageKey, jsonEncode(toJson()));
    } catch (_) {}
  }

  /// Evaluates whether a given [MatchedJob] satisfies all active filter rules.
  bool matchesJob(MatchedJob job, {Map<String, double> fxRates = const {}}) {
    if (matchScope == 'matched_only' && !job.isMatched && job.matchScore <= 0) {
      return false;
    }
    if (matchScope == 'unmatched_only' && (job.isMatched || job.matchScore > 0)) {
      return false;
    }

    if (job.matchScore < minScore || job.matchScore > maxScore) {
      return false;
    }

    if (viewMode == 'unviewed' && job.isViewed) {
      return false;
    }
    if (viewMode == 'viewed' && !job.isViewed) {
      return false;
    }

    if (workModel == 'remote_only' && !job.isRemote) {
      return false;
    }
    if (workModel == 'onsite_hybrid' && job.isRemote) {
      return false;
    }
    if (workModels.isNotEmpty) {
      final normalizedWM = job.workModel.trim().toLowerCase();
      final effectiveWM = normalizedWM.isNotEmpty ? normalizedWM : (job.isRemote ? 'remote' : 'onsite');
      final matchedWM = workModels.any((wm) => effectiveWM.contains(wm.toLowerCase()));
      if (!matchedWM) return false;
    }
    if (employmentTypes.isNotEmpty) {
      final emp = (job.employmentType ?? '').trim().toLowerCase();
      if (!employmentTypes.map((e) => e.toLowerCase()).contains(emp)) return false;
    }
    if (seniorities.isNotEmpty) {
      final hay = '${job.seniority} ${job.title}'.toLowerCase();
      if (!seniorities.any((s) => hay.contains(s.toLowerCase()))) return false;
    }
    final effectiveUSDMin = effectiveSalaryMinUSD(fxRates);
    if (salaryDisclosedOnly && (job.salaryMinUSD ?? job.salaryMin ?? job.salaryMax ?? 0) <= 0) {
      return false;
    }
    if (effectiveUSDMin > 0) {
      final comp = CurrencyConverter.effectiveAnnualUSDFromJob(job, fxRates);
      if (comp < effectiveUSDMin) return false;
    }
    if (maxRequiredYoE != null && maxRequiredYoE! > 0 && job.inferredRequiredYoE != null && job.inferredRequiredYoE! > maxRequiredYoE!) {
      return false;
    }
    if (easyApplyOnly && !job.isEasyApply) return false;
    if (tailoredOnly && !job.hasTailoredDocs) return false;
    if (criteriaMetOnly && !job.notificationCriteriaMet) return false;

    if (applicationStatus != 'all') {
      if (applicationStatus == 'unapplied' && job.applicationStatus != 'unapplied') {
        return false;
      } else if (applicationStatus != 'unapplied' &&
          job.applicationStatus.toLowerCase() != applicationStatus.toLowerCase()) {
        return false;
      }
    }

    if (recencyHours != null && recencyHours! > 0) {
      final targetDate = _extractJobDate(job);
      if (targetDate != null) {
        final cutoff = DateTime.now().subtract(Duration(hours: recencyHours!));
        if (targetDate.isBefore(cutoff)) {
          return false;
        }
      }
    }

    if (source != 'all' && source.trim().isNotEmpty) {
      final allowedSources = source
          .split(',')
          .map((s) => s.trim().toLowerCase())
          .where((s) => s.isNotEmpty)
          .toList();
      if (!allowedSources.contains(job.source.toLowerCase())) {
        return false;
      }
    }

    if (searchQuery.trim().isNotEmpty) {
      final query = searchQuery.trim().toLowerCase();
      final titleMatch = job.title.toLowerCase().contains(query);
      final companyMatch = job.company.toLowerCase().contains(query);
      final locationMatch = job.location.toLowerCase().contains(query);
      final summaryMatch = job.summary.toLowerCase().contains(query);
      final reasoningMatch = job.matchReasoning.toLowerCase().contains(query);
      final jdMatch = job.rawDescription.toLowerCase().contains(query);
      final techMatch = job.techStack.any(
        (tech) => tech.toLowerCase().contains(query),
      );
      if (!titleMatch &&
          !companyMatch &&
          !locationMatch &&
          !summaryMatch &&
          !reasoningMatch &&
          !techMatch &&
          !jdMatch) {
        return false;
      }
    }


    return true;
  }

  /// Sorts a list of [MatchedJob] items according to the active sorting strategy.
  List<MatchedJob> applySort(List<MatchedJob> jobs, {Map<String, double> fxRates = const {}}) {
    final list = List<MatchedJob>.from(jobs);
    switch (sortBy) {
      case 'date_desc':
        list.sort((first, second) {
          final firstDate = _extractJobDate(first) ?? DateTime.fromMillisecondsSinceEpoch(0);
          final secondDate = _extractJobDate(second) ?? DateTime.fromMillisecondsSinceEpoch(0);
          return secondDate.compareTo(firstDate);
        });
        break;
      case 'date_asc':
        list.sort((first, second) {
          final firstDate = _extractJobDate(first) ?? DateTime.fromMillisecondsSinceEpoch(0);
          final secondDate = _extractJobDate(second) ?? DateTime.fromMillisecondsSinceEpoch(0);
          return firstDate.compareTo(secondDate);
        });
        break;
      case 'salary_desc':
        list.sort((first, second) {
          final firstSalary = CurrencyConverter.effectiveAnnualUSDFromJob(first, fxRates);
          final secondSalary = CurrencyConverter.effectiveAnnualUSDFromJob(second, fxRates);
          if (secondSalary != firstSalary) {
            return secondSalary.compareTo(firstSalary);
          }
          return second.matchScore.compareTo(first.matchScore);
        });
        break;
      case 'yoe_asc':
        list.sort((first, second) {
          final firstYoe = first.inferredRequiredYoE ?? 99;
          final secondYoe = second.inferredRequiredYoE ?? 99;
          if (firstYoe != secondYoe) {
            return firstYoe.compareTo(secondYoe);
          }
          return second.matchScore.compareTo(first.matchScore);
        });
        break;
      case 'score_desc':
      default:
        list.sort((first, second) {
          if (second.matchScore != first.matchScore) {
            return second.matchScore.compareTo(first.matchScore);
          }
          if (first.isViewed != second.isViewed) {
            return first.isViewed ? 1 : -1;
          }
          final firstDate = _extractJobDate(first) ?? DateTime.fromMillisecondsSinceEpoch(0);
          final secondDate = _extractJobDate(second) ?? DateTime.fromMillisecondsSinceEpoch(0);
          return secondDate.compareTo(firstDate);
        });
        break;
    }
    return list;
  }

  DateTime? _extractJobDate(MatchedJob job) {
    if (job.scrapedAt.isNotEmpty) {
      final parsed = DateTime.tryParse(job.scrapedAt.replaceAll(' ', 'T'));
      if (parsed != null) return parsed;
    }
    if (job.postedDate.isNotEmpty) {
      final parsed = DateTime.tryParse(job.postedDate.replaceAll(' ', 'T'));
      if (parsed != null) return parsed;
    }
    return null;
  }
}
