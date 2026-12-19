/// Represents a job board or ATS source option available for feed filtering.
class JobSourceOption {
  const JobSourceOption({
    required this.key,
    required this.label,
    this.totalJobs = 0,
  });

  final String key;
  final String label;
  final int totalJobs;

  static const Map<String, String> _knownLabels = {
    'linkedin': 'LinkedIn',
    'indeed': 'Indeed',
    'oracle_cloud': 'Oracle Cloud HCM',
    'google_careers': 'Google Careers',
    'amazon': 'Amazon',
    'microsoft': 'Microsoft',
    'greenhouse': 'Greenhouse',
    'lever': 'Lever',
    'ashby': 'Ashby',
    'workable': 'Workable',
    'rippling': 'Rippling',
    'breezy': 'BreezyHR',
    'workday': 'Workday',
    'icims': 'iCIMS',
    'successfactors': 'SAP SuccessFactors',
    'smartrecruiters': 'SmartRecruiters',
    'dice': 'Dice',
    'hn_hiring': 'Hacker News',
    'remoteok': 'RemoteOK',
    'weworkremotely': 'WeWorkRemotely',
    'yc_startup': 'YC Startups',
    'themuse': 'The Muse',
    'himalayas': 'Himalayas',
    'remotive': 'Remotive',
    'arbeitnow': 'Arbeitnow',
    'jobicy': 'Jobicy',
    'working_nomads': 'Working Nomads',
    'jobspresso': 'Jobspresso',
    'direct_careers': 'Direct Careers',
    'unknown': 'Unknown',
  };

  /// Baseline fallback source options used before live sources are loaded from the backend.
  static const List<JobSourceOption> fallbackDefaults = [
    JobSourceOption(key: 'linkedin', label: 'LinkedIn'),
    JobSourceOption(key: 'indeed', label: 'Indeed'),
    JobSourceOption(key: 'oracle_cloud', label: 'Oracle Cloud HCM'),
    JobSourceOption(key: 'google_careers', label: 'Google Careers'),
    JobSourceOption(key: 'amazon', label: 'Amazon'),
    JobSourceOption(key: 'microsoft', label: 'Microsoft'),
    JobSourceOption(key: 'greenhouse', label: 'Greenhouse'),
    JobSourceOption(key: 'lever', label: 'Lever'),
    JobSourceOption(key: 'ashby', label: 'Ashby'),
    JobSourceOption(key: 'workable', label: 'Workable'),
    JobSourceOption(key: 'rippling', label: 'Rippling'),
    JobSourceOption(key: 'breezy', label: 'BreezyHR'),
    JobSourceOption(key: 'workday', label: 'Workday'),
    JobSourceOption(key: 'smartrecruiters', label: 'SmartRecruiters'),
    JobSourceOption(key: 'hn_hiring', label: 'Hacker News'),
    JobSourceOption(key: 'remoteok', label: 'RemoteOK'),
    JobSourceOption(key: 'weworkremotely', label: 'WeWorkRemotely'),
    JobSourceOption(key: 'yc_startup', label: 'YC Startups'),
    JobSourceOption(key: 'himalayas', label: 'Himalayas'),
    JobSourceOption(key: 'remotive', label: 'Remotive'),
    JobSourceOption(key: 'arbeitnow', label: 'Arbeitnow'),
    JobSourceOption(key: 'jobicy', label: 'Jobicy'),
    JobSourceOption(key: 'working_nomads', label: 'Working Nomads'),
    JobSourceOption(key: 'jobspresso', label: 'Jobspresso'),
    JobSourceOption(key: 'direct_careers', label: 'Direct Careers'),
  ];

  /// Creates a [JobSourceOption] from a backend JSON entry.
  factory JobSourceOption.fromJson(Map<String, dynamic> json) {
    final rawKey = (json['key'] ?? json['source'] ?? '').toString().trim().toLowerCase();
    final rawLabel = (json['label'] ?? '').toString().trim();
    final count = (json['total_jobs'] as num?)?.toInt() ?? 0;
    return JobSourceOption(
      key: rawKey,
      label: rawLabel.isNotEmpty ? rawLabel : formatSourceLabel(rawKey),
      totalJobs: count,
    );
  }

  /// Formats a raw source identifier into a readable display label.
  static String formatSourceLabel(String rawSource) {
    final normalized = rawSource.trim().toLowerCase();
    if (normalized.isEmpty) {
      return 'Unknown';
    }
    final known = _knownLabels[normalized];
    if (known != null) {
      return known;
    }
    final words = normalized
        .replaceAll('_', ' ')
        .replaceAll('-', ' ')
        .split(RegExp(r'\s+'))
        .where((word) => word.isNotEmpty)
        .map((word) => '${word[0].toUpperCase()}${word.substring(1)}')
        .toList();
    if (words.isEmpty) {
      return 'Unknown';
    }
    return words.join(' ');
  }

  /// Deduplicates live or fallback source options and ensures any currently selected source remains selectable.
  static List<JobSourceOption> resolveOptions({
    required List<JobSourceOption> availableSources,
    String selectedSource = 'all',
  }) {
    final baseList = availableSources.isNotEmpty ? availableSources : fallbackDefaults;
    final seen = <String>{};
    final resolved = <JobSourceOption>[];

    for (final item in baseList) {
      final key = item.key.trim().toLowerCase();
      if (key.isEmpty || key == 'all' || seen.contains(key)) {
        continue;
      }
      seen.add(key);
      resolved.add(
        JobSourceOption(
          key: key,
          label: item.label.trim().isNotEmpty ? item.label.trim() : formatSourceLabel(key),
          totalJobs: item.totalJobs,
        ),
      );
    }

    final normalizedSelected = selectedSource.trim().toLowerCase();
    if (normalizedSelected.isNotEmpty &&
        normalizedSelected != 'all' &&
        !seen.contains(normalizedSelected)) {
      resolved.add(
        JobSourceOption(
          key: normalizedSelected,
          label: formatSourceLabel(normalizedSelected),
        ),
      );
    }

    return resolved;
  }

  /// Resolves the display label for a source filter key using live options or formatting fallback.
  static String resolveLabel(String key, List<JobSourceOption> availableSources) {
    final normalized = key.trim().toLowerCase();
    if (normalized.isEmpty || normalized == 'all') {
      return 'All Sources';
    }
    for (final item in availableSources) {
      if (item.key.trim().toLowerCase() == normalized && item.label.trim().isNotEmpty) {
        return item.label.trim();
      }
    }
    return formatSourceLabel(normalized);
  }
}
