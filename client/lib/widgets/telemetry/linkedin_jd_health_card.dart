import 'package:flutter/material.dart';
import '../../main.dart' show AppColors;
import '../../models/scraper_telemetry_models.dart';

/// Displays LinkedIn job description extraction coverage and alerts when JDs fail to scrape.
class LinkedInJdHealthCard extends StatelessWidget {
  const LinkedInJdHealthCard({
    super.key,
    required this.health,
  });

  final LinkedInEnrichmentHealth health;

  Color _statusColor() {
    switch (health.status) {
      case 'failing':
        return AppColors.error;
      case 'degraded':
        return const Color(0xFFD97706);
      case 'healthy':
        return AppColors.matchGreen;
      default:
        return AppColors.secondary;
    }
  }

  IconData _statusIcon() {
    switch (health.status) {
      case 'failing':
        return Icons.error_outline;
      case 'degraded':
        return Icons.warning_amber_rounded;
      case 'healthy':
        return Icons.verified_outlined;
      default:
        return Icons.hourglass_empty_rounded;
    }
  }

  @override
  Widget build(BuildContext context) {
    final badgeColor = _statusColor();
    final isAlert = health.status == 'failing' || health.status == 'degraded';

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: isAlert ? badgeColor.withValues(alpha: 0.05) : AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(
          color: isAlert ? badgeColor.withValues(alpha: 0.45) : AppColors.outlineVariant.withValues(alpha: 0.5),
        ),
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
                  color: badgeColor.withValues(alpha: 0.1),
                  borderRadius: BorderRadius.circular(8),
                ),
                child: Icon(_statusIcon(), size: 18, color: badgeColor),
              ),
              const SizedBox(width: 10),
              const Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'LinkedIn JD Extraction Health',
                      style: TextStyle(
                        fontSize: 15,
                        fontWeight: FontWeight.w700,
                        color: AppColors.primary,
                      ),
                    ),
                    Text(
                      'Tracks raw_desc enrichment coverage (>= 80 chars required for AI scoring)',
                      style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
                    ),
                  ],
                ),
              ),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                decoration: BoxDecoration(
                  color: badgeColor.withValues(alpha: 0.12),
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: badgeColor.withValues(alpha: 0.35)),
                ),
                child: Text(
                  health.status.toUpperCase(),
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w800,
                    color: badgeColor,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              _buildMetricPill('24h Coverage', '${health.coveragePct24h.toStringAsFixed(1)}%', badgeColor),
              _buildMetricPill('24h Enriched', '${health.enriched24h}/${health.total24h}', AppColors.primary),
              _buildMetricPill(
                '24h Missing JD',
                '${health.missingDesc24h}',
                health.missingDesc24h > 0 ? badgeColor : AppColors.matchGreen,
              ),
              _buildMetricPill('7d Missing JD', '${health.missingDesc7d}/${health.total7d}', AppColors.secondary),
            ],
          ),
          if (isAlert) ...[
            const SizedBox(height: 10),
            Text(
              'Warning: ${health.missingDesc24h} of ${health.total24h} LinkedIn jobs scraped in the last 24h have missing descriptions (<80 chars) and will not be AI-evaluated. Check scraper logs for LinkedIn selector changes or proxy blocks.',
              style: TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w600,
                color: badgeColor,
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildMetricPill(String label, String value, Color color) {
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
}
