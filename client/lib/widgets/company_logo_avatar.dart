import 'package:flutter/material.dart';
import '../main.dart' show AppColors;

/// Reusable widget for dynamically displaying company logos using free APIs
/// with in-memory domain resolution caching and stylized initial letter fallbacks.
class CompanyLogoAvatar extends StatefulWidget {
  const CompanyLogoAvatar({
    super.key,
    required this.companyName,
    this.jobUrl = '',
    this.size = 28.0,
  });

  final String companyName;
  final String jobUrl;
  final double size;

  /// Clears cached domain lookup stages for deterministic testing or memory relief.
  static void clearDomainCache() {
    _CompanyLogoAvatarState._domainStageCache.clear();
  }

  @override
  State<CompanyLogoAvatar> createState() => _CompanyLogoAvatarState();
}

class _CompanyLogoAvatarState extends State<CompanyLogoAvatar> {
  static const int _maximumLogoProviderStages = 4;
  static const int _maxCachedDomains = 500;
  static final Map<String, int> _domainStageCache = <String, int>{};
  int _logoStage = 0;

  @override
  void initState() {
    super.initState();
    _syncStageFromCache();
  }

  @override
  void didUpdateWidget(covariant CompanyLogoAvatar oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.companyName != widget.companyName || oldWidget.jobUrl != widget.jobUrl) {
      _syncStageFromCache();
    }
  }

  void _syncStageFromCache() {
    final domain = _extractDomain();
    _logoStage = domain != null ? (_domainStageCache[domain] ?? 0) : _maximumLogoProviderStages;
  }

  static void _recordDomainStage(String domain, int stage) {
    if (_domainStageCache.length >= _maxCachedDomains && !_domainStageCache.containsKey(domain)) {
      _domainStageCache.remove(_domainStageCache.keys.first);
    }
    _domainStageCache[domain] = stage;
  }

  String _resolveLogoUrl(String domain, int stage) {
    switch (stage) {
      case 0:
        return 'https://unavatar.io/$domain?fallback=false';
      case 1:
        return 'https://api.companyenrich.com/logo/$domain';
      case 2:
        return 'https://icon.horse/icon/$domain';
      case 3:
        return 'https://www.google.com/s2/favicons?domain=$domain&sz=128';
      default:
        return '';
    }
  }

  String? _extractDomain() {
    final cleanUrl = widget.jobUrl.trim();
    if (cleanUrl.isNotEmpty) {
      final uri = Uri.tryParse(cleanUrl);
      if (uri != null && uri.host.isNotEmpty) {
        String host = uri.host.toLowerCase();
        if (host.startsWith('www.')) {
          host = host.substring(4);
        }
        final parts = host.split('.');
        if (parts.length >= 2) {
          final secondLast = parts[parts.length - 2];
          if (secondLast == 'greenhouse' || secondLast == 'lever' || secondLast == 'ashbyhq' || secondLast == 'workdaysite') {
            final pathSegments = uri.pathSegments.where((s) => s.isNotEmpty).toList();
            if (pathSegments.isNotEmpty) {
              return '${pathSegments.first.toLowerCase()}.com';
            }
          }
          return host;
        }
      }
    }

    final cleanCompany = widget.companyName.trim().replaceAll(RegExp(r'[^a-zA-Z0-9]'), '').toLowerCase();
    if (cleanCompany.isNotEmpty && cleanCompany != 'unknown') {
      return '$cleanCompany.com';
    }

    return null;
  }

  @override
  Widget build(BuildContext context) {
    final domain = _extractDomain();

    if (domain == null || _logoStage >= _maximumLogoProviderStages) {
      return _buildLetterAvatar();
    }

    final String logoUrl = _resolveLogoUrl(domain, _logoStage);
    final int decodeDimension = (widget.size * 2).round().clamp(24, 256);

    return ClipRRect(
      borderRadius: BorderRadius.circular(widget.size * 0.25),
      child: Container(
        width: widget.size,
        height: widget.size,
        color: AppColors.surfaceContainerLowest,
        child: Image.network(
          logoUrl,
          key: ValueKey<String>(logoUrl),
          width: widget.size,
          height: widget.size,
          cacheWidth: decodeDimension,
          cacheHeight: decodeDimension,
          fit: BoxFit.contain,
          frameBuilder: (context, child, frame, wasSynchronouslyLoaded) {
            if (wasSynchronouslyLoaded || frame != null) {
              _recordDomainStage(domain, _logoStage);
            }
            return child;
          },
          errorBuilder: (context, error, stackTrace) {
            final int nextStage = _logoStage + 1;
            _recordDomainStage(domain, nextStage);
            WidgetsBinding.instance.addPostFrameCallback((_) {
              if (mounted && _logoStage < nextStage) {
                setState(() {
                  _logoStage = nextStage;
                });
              }
            });
            return _buildLetterAvatar();
          },
        ),
      ),
    );
  }

  Widget _buildLetterAvatar() {
    final firstLetter = widget.companyName.trim().isNotEmpty
        ? widget.companyName.trim()[0].toUpperCase()
        : 'C';

    return Container(
      width: widget.size,
      height: widget.size,
      decoration: BoxDecoration(
        color: AppColors.primaryContainer,
        borderRadius: BorderRadius.circular(widget.size * 0.25),
        border: Border.all(color: AppColors.outlineVariant, width: 1.0),
      ),
      child: Center(
        child: Text(
          firstLetter,
          style: TextStyle(
            color: AppColors.onPrimaryContainer,
            fontSize: widget.size * 0.45,
            fontWeight: FontWeight.w700,
          ),
        ),
      ),
    );
  }
}
