import 'dart:math' as math;
import 'package:fl_chart/fl_chart.dart';
import 'package:flutter/material.dart';
import '../../main.dart' show AppColors;
import '../../models/scraper_telemetry_models.dart';

enum _AiChartMetric { calls, errors }

class _ModelSeriesDescriptor {
  const _ModelSeriesDescriptor({
    required this.key,
    required this.provider,
    required this.modelName,
    required this.totalCalls,
    required this.totalErrors,
    required this.color,
  });

  final String key;
  final String provider;
  final String modelName;
  final int totalCalls;
  final int totalErrors;
  final Color color;
}

/// Displays a dynamic daily multi-model AI API chart with error-code inspection and 30-day totals.
class AiApiTelemetryCard extends StatefulWidget {
  const AiApiTelemetryCard({
    super.key,
    required this.telemetry,
    this.maxDailyPoints = 30,
  });

  final AiApiTelemetrySummary telemetry;
  final int maxDailyPoints;

  @override
  State<AiApiTelemetryCard> createState() => _AiApiTelemetryCardState();
}

class _AiApiTelemetryCardState extends State<AiApiTelemetryCard> {
  static const List<Color> _seriesPalette = [
    Color(0xFF2563EB),
    Color(0xFF059669),
    Color(0xFFD97706),
    Color(0xFF7C3AED),
    Color(0xFFDC2626),
    Color(0xFF0891B2),
    Color(0xFFDB2777),
    Color(0xFF4F46E5),
    Color(0xFF65A30D),
    Color(0xFFEA580C),
  ];

  bool _showModelTotals = false;
  _AiChartMetric _selectedMetric = _AiChartMetric.calls;
  final Set<String> _hiddenSeriesKeys = <String>{};
  int? _selectedDayIndex;

  @override
  void didUpdateWidget(covariant AiApiTelemetryCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    final availableKeys = _buildSeriesKeySet(widget.telemetry);
    _hiddenSeriesKeys.removeWhere((key) => !availableKeys.contains(key));
    if (oldWidget.telemetry.dailySummary.length != widget.telemetry.dailySummary.length) {
      _selectedDayIndex = null;
    }
  }

  @override
  Widget build(BuildContext context) {
    final telemetry = widget.telemetry;
    final hasAnyData = telemetry.dailySummary.isNotEmpty || telemetry.modelTotals.isNotEmpty;
    final chronologicalDays = _buildChronologicalDays(telemetry.dailySummary);
    final seriesList = _buildDynamicSeries(chronologicalDays);
    final seriesColorMap = _buildSeriesColorMap(seriesList, telemetry.modelTotals);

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
                  .map(
                    (modelUsage) => _buildModelRow(
                      modelUsage,
                      showMargin: true,
                      accentColor: seriesColorMap[_composeSeriesKey(modelUsage.provider, modelUsage.modelName)],
                    ),
                  )
                  .toList(),
            )
          else if (chronologicalDays.isEmpty)
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(vertical: 20, horizontal: 12),
              decoration: BoxDecoration(
                color: AppColors.surfaceContainerLow,
                borderRadius: BorderRadius.circular(8),
              ),
              child: const Text(
                'No daily AI call history available yet.',
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
              ),
            )
          else
            _buildDailyChartSection(chronologicalDays, seriesList, seriesColorMap),
        ],
      ),
    );
  }

  Widget _buildDailyChartSection(
    List<AiDailyApiUsage> chronologicalDays,
    List<_ModelSeriesDescriptor> seriesList,
    Map<String, Color> seriesColorMap,
  ) {
    final visibleSeries = seriesList
        .where((series) => !_hiddenSeriesKeys.contains(series.key))
        .toList();
    final effectiveSeries = visibleSeries.isNotEmpty ? visibleSeries : seriesList;
    final clampedIndex = (_selectedDayIndex ?? (chronologicalDays.length - 1))
        .clamp(0, chronologicalDays.length - 1);
    final selectedDay = chronologicalDays[clampedIndex];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Expanded(
              child: Text(
                '${chronologicalDays.length}-day trend • ${seriesList.length} ${seriesList.length == 1 ? 'model' : 'models'} active',
                style: const TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: AppColors.onSurfaceVariant,
                ),
              ),
            ),
            SegmentedButton<_AiChartMetric>(
              segments: const [
                ButtonSegment<_AiChartMetric>(
                  value: _AiChartMetric.calls,
                  label: Text('Calls', style: TextStyle(fontSize: 11)),
                ),
                ButtonSegment<_AiChartMetric>(
                  value: _AiChartMetric.errors,
                  label: Text('Errors', style: TextStyle(fontSize: 11)),
                ),
              ],
              selected: {_selectedMetric},
              onSelectionChanged: (selection) {
                setState(() => _selectedMetric = selection.first);
              },
              style: ButtonStyle(
                visualDensity: VisualDensity.compact,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
            ),
          ],
        ),
        const SizedBox(height: 12),
        SizedBox(
          height: 220,
          child: LineChart(
            _buildChartData(chronologicalDays, effectiveSeries, clampedIndex),
          ),
        ),
        const SizedBox(height: 12),
        Wrap(
          spacing: 8,
          runSpacing: 6,
          children: seriesList.map((series) {
            final isVisible = !_hiddenSeriesKeys.contains(series.key);
            final metricTotal = _selectedMetric == _AiChartMetric.calls
                ? series.totalCalls
                : series.totalErrors;
            return InkWell(
              borderRadius: BorderRadius.circular(16),
              onTap: () => _toggleSeriesVisibility(series.key, seriesList.length),
              child: AnimatedContainer(
                duration: const Duration(milliseconds: 150),
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                decoration: BoxDecoration(
                  color: isVisible
                      ? series.color.withValues(alpha: 0.1)
                      : AppColors.surfaceContainerLow,
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(
                    color: isVisible
                        ? series.color.withValues(alpha: 0.45)
                        : AppColors.outlineVariant.withValues(alpha: 0.5),
                  ),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Container(
                      width: 8,
                      height: 8,
                      decoration: BoxDecoration(
                        color: isVisible ? series.color : AppColors.onSurfaceVariant.withValues(alpha: 0.4),
                        shape: BoxShape.circle,
                      ),
                    ),
                    const SizedBox(width: 6),
                    Text(
                      series.modelName,
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                        color: isVisible ? AppColors.onSurface : AppColors.onSurfaceVariant,
                      ),
                    ),
                    const SizedBox(width: 5),
                    Text(
                      '$metricTotal',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                        color: isVisible ? series.color : AppColors.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
            );
          }).toList(),
        ),
        const SizedBox(height: 14),
        _buildSelectedDayBlock(
          selectedDay,
          clampedIndex,
          chronologicalDays.length,
          seriesColorMap,
        ),
      ],
    );
  }

  LineChartData _buildChartData(
    List<AiDailyApiUsage> chronologicalDays,
    List<_ModelSeriesDescriptor> visibleSeries,
    int selectedDayIndex,
  ) {
    final dayModelLookup = <Map<String, AiModelDailyUsage>>[
      for (final day in chronologicalDays)
        {
          for (final model in day.models)
            _composeSeriesKey(model.provider, model.modelName): model,
        },
    ];

    double maxMetricValue = 0;
    final lineBars = <LineChartBarData>[];

    for (final series in visibleSeries) {
      final spots = <FlSpot>[];
      for (var dayIndex = 0; dayIndex < chronologicalDays.length; dayIndex++) {
        final usage = dayModelLookup[dayIndex][series.key];
        final value = _selectedMetric == _AiChartMetric.calls
            ? (usage?.totalCalls ?? 0).toDouble()
            : (usage?.failedCalls ?? 0).toDouble();
        if (value > maxMetricValue) {
          maxMetricValue = value;
        }
        spots.add(FlSpot(dayIndex.toDouble(), value));
      }

      lineBars.add(
        LineChartBarData(
          spots: spots,
          isCurved: chronologicalDays.length > 2,
          curveSmoothness: 0.3,
          color: series.color,
          barWidth: 2.5,
          isStrokeCapRound: true,
          dotData: FlDotData(
            show: true,
            checkToShowDot: (spot, barData) {
              return chronologicalDays.length <= 14 || spot.x.toInt() == selectedDayIndex;
            },
            getDotPainter: (spot, percent, barData, index) {
              final isSelected = spot.x.toInt() == selectedDayIndex;
              return FlDotCirclePainter(
                radius: isSelected ? 4.5 : 3.0,
                color: isSelected ? series.color : AppColors.surfaceContainerLowest,
                strokeWidth: 2,
                strokeColor: series.color,
              );
            },
          ),
          belowBarData: BarAreaData(show: false),
        ),
      );
    }

    final maxY = maxMetricValue > 0 ? math.max(5.0, (maxMetricValue * 1.25).ceilToDouble()) : 5.0;
    final yInterval = maxY > 4 ? (maxY / 4).ceilToDouble() : 1.0;
    final maxX = math.max(1, chronologicalDays.length - 1).toDouble();

    return LineChartData(
      minX: 0,
      maxX: maxX,
      minY: 0,
      maxY: maxY,
      extraLinesData: ExtraLinesData(
        verticalLines: [
          VerticalLine(
            x: selectedDayIndex.toDouble(),
            color: AppColors.primary.withValues(alpha: 0.25),
            strokeWidth: 1.5,
            dashArray: [4, 4],
          ),
        ],
      ),
      gridData: FlGridData(
        show: true,
        drawVerticalLine: false,
        horizontalInterval: yInterval,
        getDrawingHorizontalLine: (value) => FlLine(
          color: AppColors.outlineVariant.withValues(alpha: 0.3),
          strokeWidth: 1,
        ),
      ),
      titlesData: FlTitlesData(
        topTitles: const AxisTitles(sideTitles: SideTitles(showTitles: false)),
        rightTitles: const AxisTitles(sideTitles: SideTitles(showTitles: false)),
        leftTitles: AxisTitles(
          sideTitles: SideTitles(
            showTitles: true,
            reservedSize: 40,
            interval: yInterval,
            getTitlesWidget: (value, meta) {
              if (value == 0) return const SizedBox.shrink();
              return Text(
                value.toInt().toString(),
                style: const TextStyle(
                  fontSize: 10,
                  fontWeight: FontWeight.w600,
                  color: AppColors.onSurfaceVariant,
                ),
              );
            },
          ),
        ),
        bottomTitles: AxisTitles(
          sideTitles: SideTitles(
            showTitles: true,
            reservedSize: 24,
            interval: math.max(1, (chronologicalDays.length / 7).floor()).toDouble(),
            getTitlesWidget: (value, meta) {
              final dayIndex = value.toInt();
              if (value != dayIndex.toDouble() || dayIndex < 0 || dayIndex >= chronologicalDays.length) {
                return const SizedBox.shrink();
              }
              return Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  _formatShortDate(chronologicalDays[dayIndex].date),
                  style: TextStyle(
                    fontSize: 10,
                    fontWeight: dayIndex == selectedDayIndex ? FontWeight.w800 : FontWeight.w600,
                    color: dayIndex == selectedDayIndex
                        ? AppColors.primary
                        : AppColors.onSurfaceVariant,
                  ),
                ),
              );
            },
          ),
        ),
      ),
      borderData: FlBorderData(show: false),
      lineTouchData: LineTouchData(
        handleBuiltInTouches: true,
        touchCallback: (event, response) {
          if (event is FlTapUpEvent && response?.lineBarSpots != null && response!.lineBarSpots!.isNotEmpty) {
            final tappedIndex = response.lineBarSpots!.first.x
                .round()
                .clamp(0, chronologicalDays.length - 1);
            if (tappedIndex != _selectedDayIndex) {
              setState(() => _selectedDayIndex = tappedIndex);
            }
          }
        },
        touchTooltipData: LineTouchTooltipData(
          getTooltipItems: (touchedSpots) {
            return touchedSpots.asMap().entries.map((entry) {
              final spotIndex = entry.key;
              final spot = entry.value;
              final dayIndex = spot.x.round().clamp(0, chronologicalDays.length - 1);
              final series = visibleSeries[spot.barIndex];
              final usage = dayModelLookup[dayIndex][series.key];
              final header = spotIndex == 0 ? '${chronologicalDays[dayIndex].date}\n' : '';
              final metricSuffix = _selectedMetric == _AiChartMetric.calls
                  ? '${spot.y.toInt()} calls (${usage?.failedCalls ?? 0} err)'
                  : '${spot.y.toInt()} err / ${usage?.totalCalls ?? 0} calls';
              return LineTooltipItem(
                '$header${series.modelName}: $metricSuffix',
                TextStyle(
                  color: Colors.white,
                  fontWeight: FontWeight.w600,
                  fontSize: 11,
                  decorationColor: series.color,
                ),
              );
            }).toList();
          },
        ),
      ),
      lineBarsData: lineBars,
    );
  }

  Widget _buildSelectedDayBlock(
    AiDailyApiUsage dayEntry,
    int currentIndex,
    int totalDays,
    Map<String, Color> seriesColorMap,
  ) {
    final canGoPrevious = currentIndex > 0;
    final canGoNext = currentIndex < totalDays - 1;

    return Container(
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
              IconButton(
                tooltip: 'Previous day',
                visualDensity: VisualDensity.compact,
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 28, minHeight: 28),
                onPressed: canGoPrevious
                    ? () => setState(() => _selectedDayIndex = currentIndex - 1)
                    : null,
                icon: const Icon(Icons.chevron_left, size: 18),
              ),
              const SizedBox(width: 4),
              const Icon(Icons.calendar_today_outlined, size: 13, color: AppColors.primary),
              const SizedBox(width: 6),
              Text(
                dayEntry.date,
                style: const TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w700,
                  color: AppColors.primary,
                ),
              ),
              const SizedBox(width: 4),
              IconButton(
                tooltip: 'Next day',
                visualDensity: VisualDensity.compact,
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 28, minHeight: 28),
                onPressed: canGoNext
                    ? () => setState(() => _selectedDayIndex = currentIndex + 1)
                    : null,
                icon: const Icon(Icons.chevron_right, size: 18),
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
          if (dayEntry.models.isEmpty)
            const Text(
              'No model calls recorded for this day.',
              style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
            )
          else
            ...dayEntry.models.map(
              (modelUsage) => _buildModelRow(
                modelUsage,
                showMargin: false,
                accentColor: seriesColorMap[_composeSeriesKey(modelUsage.provider, modelUsage.modelName)],
              ),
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

  Widget _buildModelRow(
    AiModelDailyUsage modelUsage, {
    required bool showMargin,
    Color? accentColor,
  }) {
    final providerColor = accentColor ?? _colorForProvider(modelUsage.provider);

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

  void _toggleSeriesVisibility(String seriesKey, int totalSeriesCount) {
    setState(() {
      if (_hiddenSeriesKeys.contains(seriesKey)) {
        _hiddenSeriesKeys.remove(seriesKey);
      } else if (_hiddenSeriesKeys.length + 1 < totalSeriesCount) {
        _hiddenSeriesKeys.add(seriesKey);
      }
    });
  }

  List<AiDailyApiUsage> _buildChronologicalDays(List<AiDailyApiUsage> dailySummary) {
    final sorted = List<AiDailyApiUsage>.from(dailySummary)
      ..sort((first, second) => first.date.compareTo(second.date));
    if (widget.maxDailyPoints > 0 && sorted.length > widget.maxDailyPoints) {
      return sorted.sublist(sorted.length - widget.maxDailyPoints);
    }
    return sorted;
  }

  List<_ModelSeriesDescriptor> _buildDynamicSeries(List<AiDailyApiUsage> chronologicalDays) {
    final callsByKey = <String, int>{};
    final errorsByKey = <String, int>{};
    final metaByKey = <String, (String provider, String modelName)>{};

    for (final day in chronologicalDays) {
      for (final model in day.models) {
        final key = _composeSeriesKey(model.provider, model.modelName);
        callsByKey[key] = (callsByKey[key] ?? 0) + model.totalCalls;
        errorsByKey[key] = (errorsByKey[key] ?? 0) + model.failedCalls;
        metaByKey[key] = (model.provider, model.modelName);
      }
    }

    final sortedKeys = callsByKey.keys.toList()
      ..sort((first, second) {
        final volumeDiff = (callsByKey[second] ?? 0).compareTo(callsByKey[first] ?? 0);
        if (volumeDiff != 0) return volumeDiff;
        return first.compareTo(second);
      });

    return [
      for (var index = 0; index < sortedKeys.length; index++)
        _ModelSeriesDescriptor(
          key: sortedKeys[index],
          provider: metaByKey[sortedKeys[index]]!.$1,
          modelName: metaByKey[sortedKeys[index]]!.$2,
          totalCalls: callsByKey[sortedKeys[index]] ?? 0,
          totalErrors: errorsByKey[sortedKeys[index]] ?? 0,
          color: _colorForSeriesIndex(index),
        ),
    ];
  }

  Map<String, Color> _buildSeriesColorMap(
    List<_ModelSeriesDescriptor> seriesList,
    List<AiModelDailyUsage> modelTotals,
  ) {
    final colorMap = <String, Color>{
      for (final series in seriesList) series.key: series.color,
    };
    var nextIndex = seriesList.length;
    for (final model in modelTotals) {
      final key = _composeSeriesKey(model.provider, model.modelName);
      colorMap.putIfAbsent(key, () => _colorForSeriesIndex(nextIndex++));
    }
    return colorMap;
  }

  Set<String> _buildSeriesKeySet(AiApiTelemetrySummary telemetry) {
    final keys = <String>{};
    for (final day in telemetry.dailySummary) {
      for (final model in day.models) {
        keys.add(_composeSeriesKey(model.provider, model.modelName));
      }
    }
    return keys;
  }

  static String _composeSeriesKey(String provider, String modelName) {
    return '${provider.toLowerCase()}::$modelName';
  }

  static Color _colorForSeriesIndex(int index) {
    if (index < _seriesPalette.length) {
      return _seriesPalette[index];
    }
    final hue = (index * 137.508) % 360.0;
    return HSLColor.fromAHSL(1.0, hue, 0.65, 0.45).toColor();
  }

  static Color _colorForProvider(String provider) {
    var hash = 0;
    for (final codeUnit in provider.toLowerCase().codeUnits) {
      hash = (hash * 31 + codeUnit) & 0x7fffffff;
    }
    return _seriesPalette[hash % _seriesPalette.length];
  }

  static String _formatShortDate(String rawDate) {
    if (rawDate.length >= 10) {
      final parts = rawDate.split('-');
      if (parts.length == 3) {
        return '${parts[1]}/${parts[2]}';
      }
    }
    return rawDate;
  }
}
