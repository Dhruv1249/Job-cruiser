import 'package:flutter/material.dart';
import '../main.dart' show AppColors;
import '../models/job_filter_state.dart';
import '../models/job_source_option.dart';

/// Compact interactive analytics strip displayed above matched jobs feed.
class MatchedJobsStatsStrip extends StatelessWidget {
  const MatchedJobsStatsStrip({
    super.key,
    required this.stats,
    required this.onApplyQuickFilter,
    required this.onOpenInsights,
  });

  final Map<String, dynamic>? stats;
  final ValueChanged<JobFilterState> onApplyQuickFilter;
  final VoidCallback onOpenInsights;

  @override
  Widget build(BuildContext context) {
    if (stats == null) {
      return const SizedBox.shrink();
    }
    final totalMatched = (stats!['total_matched'] as num?)?.toInt() ?? 0;
    final new24h = (stats!['new_last_24h'] as num?)?.toInt() ?? 0;
    final avgScore = (stats!['avg_score'] as num?)?.toDouble() ?? 0.0;
    final tiers = stats!['score_tiers'] is Map
        ? Map<String, dynamic>.from(stats!['score_tiers'] as Map)
        : const <String, dynamic>{};
    final eliteCount = ((tiers['tier_90_100'] as num?)?.toInt() ?? 0) +
        ((tiers['tier_80_89'] as num?)?.toInt() ?? 0);
    final appliedCount = (stats!['applied_count'] as num?)?.toInt() ?? 0;
    final salarySummary = stats!['salary_summary'] is Map
        ? Map<String, dynamic>.from(stats!['salary_summary'] as Map)
        : const <String, dynamic>{};
    final medianUSD = (salarySummary['median_usd'] as num?)?.toInt() ?? 0;

    return Container(
      padding: const EdgeInsets.fromLTRB(12, 8, 12, 6),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLow,
        border: Border(
          bottom: BorderSide(
            color: AppColors.outlineVariant.withValues(alpha: 0.35),
          ),
        ),
      ),
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Row(
          children: [
            _buildStatChip(
              icon: Icons.auto_graph,
              label: 'Insights',
              value: '$totalMatched matched',
              accent: AppColors.primary,
              onTap: onOpenInsights,
            ),
            const SizedBox(width: 6),
            _buildStatChip(
              icon: Icons.star_outline,
              label: '80%+',
              value: '$eliteCount',
              accent: AppColors.successGreen,
              onTap: () => onApplyQuickFilter(
                const JobFilterState(matchScope: 'matched_only', minScore: 80),
              ),
            ),
            const SizedBox(width: 6),
            _buildStatChip(
              icon: Icons.bolt,
              label: '24h',
              value: '$new24h',
              accent: AppColors.primary,
              onTap: () => onApplyQuickFilter(
                const JobFilterState(recencyHours: 24),
              ),
            ),
            const SizedBox(width: 6),
            _buildStatChip(
              icon: Icons.send_outlined,
              label: 'Applied',
              value: '$appliedCount',
              accent: AppColors.slate900,
              onTap: () => onApplyQuickFilter(
                const JobFilterState(applicationStatus: 'applied'),
              ),
            ),
            if (medianUSD > 0) ...[
              const SizedBox(width: 6),
              _buildStatChip(
                icon: Icons.attach_money,
                label: 'Median',
                value: '\$${(medianUSD / 1000).round()}k/yr',
                accent: AppColors.successGreen,
                onTap: () => onApplyQuickFilter(
                  const JobFilterState(salaryDisclosedOnly: true, sortBy: 'salary_desc'),
                ),
              ),
            ],
            const SizedBox(width: 6),
            _buildStatChip(
              icon: Icons.analytics_outlined,
              label: 'Avg',
              value: '${avgScore.toStringAsFixed(0)}%',
              accent: AppColors.onSurfaceVariant,
              onTap: onOpenInsights,
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildStatChip({
    required IconData icon,
    required String label,
    required String value,
    required Color accent,
    required VoidCallback onTap,
  }) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: accent.withValues(alpha: 0.25)),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 13, color: accent),
            const SizedBox(width: 4),
            Text(
              '$label: ',
              style: const TextStyle(
                fontSize: 11,
                color: AppColors.onSurfaceVariant,
                fontWeight: FontWeight.w500,
              ),
            ),
            Text(
              value,
              style: TextStyle(
                fontSize: 11,
                color: accent,
                fontWeight: FontWeight.w700,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Rich modal drawer/dialog displaying Matched Jobs analytics and AI calibration summary.
class MatchedJobsInsightsSheet extends StatelessWidget {
  const MatchedJobsInsightsSheet({
    super.key,
    required this.stats,
    required this.onApplyFilter,
  });

  final Map<String, dynamic> stats;
  final ValueChanged<JobFilterState> onApplyFilter;

  static Future<void> show(
    BuildContext context, {
    required Map<String, dynamic> stats,
    required ValueChanged<JobFilterState> onApplyFilter,
  }) async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (ctx) => Container(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.of(ctx).size.height * 0.88,
        ),
        decoration: const BoxDecoration(
          color: AppColors.surface,
          borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
        ),
        child: MatchedJobsInsightsSheet(
          stats: stats,
          onApplyFilter: (filter) {
            Navigator.of(ctx).pop();
            onApplyFilter(filter);
          },
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final employmentList = (stats['employment_breakdown'] as List? ?? [])
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList();
    final workModelList = (stats['work_model_breakdown'] as List? ?? [])
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList();
    final expList = (stats['experience_breakdown'] as List? ?? [])
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList();
    final sourcesList = (stats['source_breakdown'] as List? ?? [])
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList();
    final salarySummary = stats['salary_summary'] is Map
        ? Map<String, dynamic>.from(stats['salary_summary'] as Map)
        : const <String, dynamic>{};
    final calibration = stats['ai_calibration_summary'] is Map
        ? Map<String, dynamic>.from(stats['ai_calibration_summary'] as Map)
        : const <String, dynamic>{};

    final totalEval = (stats['total_evaluated'] as num?)?.toInt() ?? 0;
    final viewedCount = (stats['viewed_count'] as num?)?.toInt() ?? 0;
    final tailoredCount = (stats['tailored_count'] as num?)?.toInt() ?? 0;
    final appliedCount = (stats['applied_count'] as num?)?.toInt() ?? 0;
    final dismissedCount = (stats['dismissed_count'] as num?)?.toInt() ?? 0;

    return SafeArea(
      child: Column(
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 14),
            child: Row(
              children: [
                const Icon(Icons.insights, color: AppColors.primary),
                const SizedBox(width: 8),
                const Expanded(
                  child: Text(
                    'Matched Jobs Insights & AI Calibration',
                    style: TextStyle(
                      fontSize: 17,
                      fontWeight: FontWeight.w800,
                      color: AppColors.primary,
                    ),
                  ),
                ),
                IconButton(
                  icon: const Icon(Icons.close),
                  onPressed: () => Navigator.of(context).pop(),
                ),
              ],
            ),
          ),
          const Divider(height: 1),
          Expanded(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(20),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  _sectionHeader('CONVERSION FUNNEL (LAST 30 DAYS)'),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 10,
                    runSpacing: 10,
                    children: [
                      _metricCard('Evaluated', '$totalEval'),
                      _metricCard('Viewed', '$viewedCount'),
                      _metricCard('Tailored', '$tailoredCount'),
                      _metricCard('Applied', '$appliedCount'),
                      _metricCard('Dismissed', '$dismissedCount'),
                    ],
                  ),
                  const SizedBox(height: 20),
                  _sectionHeader('SALARY ANALYTICS (FX NORMALIZED)'),
                  const SizedBox(height: 8),
                  _buildSalaryPanel(salarySummary),
                  const SizedBox(height: 20),
                  _sectionHeader('EMPLOYMENT TYPES (TAP TO FILTER)'),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: employmentList.map((item) {
                      final key = item['employment_type']?.toString() ?? 'unspecified';
                      final count = (item['count'] as num?)?.toInt() ?? 0;
                      final avg = (item['avg_score'] as num?)?.toDouble() ?? 0.0;
                      return ActionChip(
                        label: Text('$key: $count (${avg.toStringAsFixed(0)}%)'),
                        onPressed: key == 'unspecified'
                            ? null
                            : () => onApplyFilter(JobFilterState(employmentTypes: [key])),
                      );
                    }).toList(),
                  ),
                  const SizedBox(height: 20),
                  _sectionHeader('WORK ARRANGEMENTS (TAP TO FILTER)'),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: workModelList.map((item) {
                      final wm = item['work_model']?.toString() ?? 'onsite';
                      final count = (item['count'] as num?)?.toInt() ?? 0;
                      final avg = (item['avg_score'] as num?)?.toDouble() ?? 0.0;
                      return ActionChip(
                        label: Text('$wm: $count (${avg.toStringAsFixed(0)}%)'),
                        onPressed: () => onApplyFilter(JobFilterState(workModels: [wm])),
                      );
                    }).toList(),
                  ),
                  const SizedBox(height: 20),
                  _sectionHeader('EXPERIENCE LEVEL DISTRIBUTION'),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: expList.map((item) {
                      final band = item['band']?.toString() ?? '';
                      final count = (item['count'] as num?)?.toInt() ?? 0;
                      return Chip(
                        label: Text('$band: $count', style: const TextStyle(fontSize: 12)),
                      );
                    }).toList(),
                  ),
                  if (sourcesList.isNotEmpty) ...[
                    const SizedBox(height: 20),
                    _sectionHeader('TOP MATCH SOURCES (TAP TO FILTER)'),
                    const SizedBox(height: 8),
                    Wrap(
                      spacing: 8,
                      runSpacing: 8,
                      children: sourcesList.map((item) {
                        final src = item['source']?.toString() ?? '';
                        final count = (item['count'] as num?)?.toInt() ?? 0;
                        final elite = (item['elite_count'] as num?)?.toInt() ?? 0;
                        return ActionChip(
                          label: Text('${JobSourceOption.formatSourceLabel(src)}: $count ($elite 80%+)'),
                          onPressed: () => onApplyFilter(JobFilterState(source: src)),
                        );
                      }).toList(),
                    ),
                  ],
                  const SizedBox(height: 20),
                  _sectionHeader('WHAT THE AI LEARNED FROM YOUR ACTIONS'),
                  const SizedBox(height: 8),
                  _buildCalibrationBox(calibration),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _sectionHeader(String title) {
    return Text(
      title,
      style: const TextStyle(
        fontSize: 12,
        fontWeight: FontWeight.w700,
        letterSpacing: 0.4,
        color: AppColors.onSurfaceVariant,
      ),
    );
  }

  Widget _metricCard(String label, String value) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLow,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.4)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: const TextStyle(fontSize: 11, color: AppColors.onSurfaceVariant)),
          const SizedBox(height: 2),
          Text(value, style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w800, color: AppColors.primary)),
        ],
      ),
    );
  }

  Widget _buildSalaryPanel(Map<String, dynamic> salarySummary) {
    final userCur = salarySummary['user_currency']?.toString() ?? 'USD';
    final disclosed = (salarySummary['disclosed_count'] as num?)?.toInt() ?? 0;
    final medianUSD = (salarySummary['median_usd'] as num?)?.toInt() ?? 0;
    final p75USD = (salarySummary['p75_usd'] as num?)?.toInt() ?? 0;
    final maxUSD = (salarySummary['max_usd'] as num?)?.toInt() ?? 0;
    final medianUser = (salarySummary['median_user_currency'] as num?)?.toDouble() ?? 0.0;

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLow,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.4)),
      ),
      child: disclosed == 0
          ? const Text('No disclosed salaries recorded in matched jobs for this window yet.', style: TextStyle(fontSize: 13))
          : Wrap(
              spacing: 16,
              runSpacing: 8,
              children: [
                Text('Disclosed: $disclosed jobs', style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600)),
                Text('Median: \$${medianUSD} USD/yr (${medianUser.round()} $userCur)', style: const TextStyle(fontSize: 13)),
                Text('75th %ile: \$${p75USD} USD/yr', style: const TextStyle(fontSize: 13)),
                Text('Max: \$${maxUSD} USD/yr', style: const TextStyle(fontSize: 13)),
              ],
            ),
    );
  }

  Widget _buildCalibrationBox(Map<String, dynamic> calibration) {
    final posRoles = (calibration['positive_roles'] as List? ?? []).map((e) => e.toString()).toList();
    final posSkills = (calibration['positive_skills'] as List? ?? []).map((e) => e.toString()).toList();
    final dismissed = (calibration['dismissed_patterns'] as List? ?? []).map((e) => e.toString()).toList();
    final avgApp = (calibration['avg_applied_score'] as num?)?.toDouble() ?? 0.0;

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLow,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.primary.withValues(alpha: 0.2)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Avg Applied Score: ${avgApp.toStringAsFixed(1)}%',
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppColors.primary),
          ),
          const SizedBox(height: 6),
          Text(
            posRoles.isNotEmpty
                ? 'Boosted Roles (Applied/Tailored): ${posRoles.join(', ')}'
                : 'Apply or tailor resumes on jobs to teach the AI your preferred role titles.',
            style: const TextStyle(fontSize: 12),
          ),
          if (posSkills.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text('Top Acted Skills: ${posSkills.join(', ')}', style: const TextStyle(fontSize: 12)),
          ],
          if (dismissed.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text('Dismissed High-Score Patterns: ${dismissed.join(', ')}', style: const TextStyle(fontSize: 12, color: AppColors.error)),
          ],
        ],
      ),
    );
  }
}
