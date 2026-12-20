import 'package:flutter/material.dart';
import '../../main.dart' show AppColors;
import '../../models/scraper_telemetry_models.dart';

/// Displays daily per-model AI API request counts and error-code breakdowns.
class AiApiTelemetryCard extends StatefulWidget {
  const AiApiTelemetryCard({
    super.key,
    required this.telemetry,
  });

  final AiApiTelemetrySummary telemetry;

  @override
  State<AiApiTelemetryCard> createState() => _AiApiTelemetryCardState();
}

class _AiApiTelemetryCardState extends State<AiApiTelemetryCard> {
  bool _showModelTotals = false;

  @override
  Widget build(BuildContext context) {
    final telemetry = widget.telemetry;
    final hasAnyData = telemetry.dailySummary.isNotEmpty || telemetry.modelTotals.isNotEmpty;

    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.5)),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.02),
            blurRadius: 6,
            offset: const Offset(0, 2),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: AppColors.primary.withValues(alpha: 0.08),
                  borderRadius: BorderRadius.circular(8),
                ),
                child: const Icon(Icons.api_outlined, size: 18, color: AppColors.primary),
              ),
              const SizedBox(width: 10),
              const Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'AI Model API Calls & Error Codes',
                      style: TextStyle(
                        fontSize: 15,
                        fontWeight: FontWeight.w700,
                        color: AppColors.primary,
                      ),
                    ),
                    Text(
                      'Daily per-model request volume and provider error tracking',
                      style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
                    ),
                  ],
                ),
              ),
              SegmentedButton<bool>(
                segments: const [
                  ButtonSegment<bool>(value: false, label: Text('Daily', style: TextStyle(fontSize: 12))),
                  ButtonSegment<bool>(value: true, label: Text('30d Totals', style: TextStyle(fontSize: 12))),
                ],
                selected: {_showModelTotals},
                onSelectionChanged: (selection) {
                  setState(() => _showModelTotals = selection.first);
                },
                style: ButtonStyle(
                  visualDensity: VisualDensity.compact,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              _buildSummaryPill('Today Calls', '${telemetry.totalCallsToday}', AppColors.primary),
              _buildSummaryPill(
                'Today Errors',
                '${telemetry.totalErrorsToday}',
                telemetry.totalErrorsToday > 0 ? AppColors.error : AppColors.matchGreen,
              ),
              _buildSummaryPill('7d Calls', '${telemetry.totalCalls7d}', AppColors.secondary),
              _buildSummaryPill('30d Calls', '${telemetry.totalCalls30d}', AppColors.secondary),
            ],
          ),
          const SizedBox(height: 14),
          if (!hasAnyData)
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(vertical: 20, horizontal: 12),
              decoration: BoxDecoration(
                color: AppColors.surfaceContainerLow,
                borderRadius: BorderRadius.circular(8),
              ),
              child: const Text(
                'No AI model API calls recorded yet.',
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
              ),
            )
          else if (_showModelTotals)
            Column(
              children: telemetry.modelTotals
                  .map((modelUsage) => _buildModelRow(modelUsage, showMargin: true))
                  .toList(),
            )
          else
            Column(
              children: telemetry.dailySummary
                  .take(14)
                  .map((dayEntry) => _buildDayBlock(dayEntry))
                  .toList(),
            ),
        ],
      ),
    );
  }

  Widget _buildSummaryPill(String label, String value, Color color) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.08),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: color.withValues(alpha: 0.25)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            '$label: ',
            style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: color),
          ),
          Text(
            value,
            style: TextStyle(fontSize: 12, fontWeight: FontWeight.w800, color: color),
          ),
        ],
      ),
    );
  }

  Widget _buildDayBlock(AiDailyApiUsage dayEntry) {
    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLow,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.4)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.calendar_today_outlined, size: 14, color: AppColors.primary),
              const SizedBox(width: 6),
              Text(
                dayEntry.date,
                style: const TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w700,
                  color: AppColors.primary,
                ),
              ),
              const Spacer(),
              Text(
                '${dayEntry.totalCalls} calls • ${dayEntry.successCalls} ok • ${dayEntry.failedCalls} err',
                style: TextStyle(
                  fontSize: 11,
                  fontWeight: FontWeight.w600,
                  color: dayEntry.failedCalls > 0 ? AppColors.error : AppColors.onSurfaceVariant,
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          ...dayEntry.models.map((modelUsage) => _buildModelRow(modelUsage, showMargin: false)),
        ],
      ),
    );
  }

  Widget _buildModelRow(AiModelDailyUsage modelUsage, {required bool showMargin}) {
    final isGemini = modelUsage.provider.toLowerCase().contains('gemini');
    final providerColor = isGemini ? const Color(0xFF2563EB) : const Color(0xFF059669);

    return Container(
      margin: EdgeInsets.only(bottom: showMargin ? 8 : 6),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.35)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                decoration: BoxDecoration(
                  color: providerColor.withValues(alpha: 0.12),
                  borderRadius: BorderRadius.circular(4),
                ),
                child: Text(
                  modelUsage.provider.toUpperCase(),
                  style: TextStyle(
                    fontSize: 10,
                    fontWeight: FontWeight.w700,
                    color: providerColor,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  modelUsage.modelName,
                  style: const TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                    color: AppColors.onSurface,
                  ),
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              Text(
                '${modelUsage.totalCalls} calls',
                style: const TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                  color: AppColors.primary,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                '(${modelUsage.successCalls} ok / ${modelUsage.failedCalls} err)',
                style: TextStyle(
                  fontSize: 11,
                  color: modelUsage.failedCalls > 0 ? AppColors.error : AppColors.onSurfaceVariant,
                ),
              ),
            ],
          ),
          if (modelUsage.errorCodes.isNotEmpty) ...[
            const SizedBox(height: 6),
            Wrap(
              spacing: 6,
              runSpacing: 4,
              children: modelUsage.errorCodes.map((errStat) {
                final chip = Container(
                  padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                  decoration: BoxDecoration(
                    color: AppColors.error.withValues(alpha: 0.1),
                    borderRadius: BorderRadius.circular(6),
                    border: Border.all(color: AppColors.error.withValues(alpha: 0.35)),
                  ),
                  child: Text(
                    '${errStat.errorCode} ×${errStat.count}',
                    style: const TextStyle(
                      fontSize: 11,
                      fontWeight: FontWeight.w700,
                      color: AppColors.error,
                    ),
                  ),
                );
                if (errStat.lastErrorMessage.isNotEmpty) {
                  return Tooltip(
                    message: errStat.lastErrorMessage,
                    child: chip,
                  );
                }
                return chip;
              }).toList(),
            ),
          ],
        ],
      ),
    );
  }
}
