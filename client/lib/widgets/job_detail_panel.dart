import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';
import '../main.dart' show AppColors;
import '../models/job.dart';
import '../services/api_service.dart';
import '../preferences.dart' as preferences_page;
import '../screens/tailored_documents_screen.dart';
import '../utils/currency_converter.dart';
import 'app_popup_menu_button.dart';
import 'company_logo_avatar.dart';
import 'job_description_renderer.dart';

/// Reusable panel component rendering full job details, match analysis, and interactive action controls.
class JobDetailPanel extends StatefulWidget {
  const JobDetailPanel({
    super.key,
    required this.job,
    this.onStatusChanged,
    this.onJobDismissed,
    this.onFeedbackChanged,
    this.onFeedbackUpdated,
    this.showBackButton = false,
    this.onBackPressed,
    this.isAdmin,
    this.fxRates = const {},
    this.initialDisplayCurrency = 'ORIGINAL',
    this.apiService,
    this.onJobHydrated,
  });

  final MatchedJob job;
  final Function(String status)? onStatusChanged;
  final Function(MatchedJob job)? onJobDismissed;
  final Function(String feedback)? onFeedbackChanged;
  final Function(String feedback, List<String> tags, String reason)? onFeedbackUpdated;
  final bool showBackButton;
  final VoidCallback? onBackPressed;
  final bool? isAdmin;
  final Map<String, double> fxRates;
  final String initialDisplayCurrency;
  final ApiService? apiService;
  final ValueChanged<MatchedJob>? onJobHydrated;

  @override
  State<JobDetailPanel> createState() => _JobDetailPanelState();
}

class _JobDetailPanelState extends State<JobDetailPanel> {
  late final ApiService _apiService = widget.apiService ?? ApiService();
  late MatchedJob _resolvedJob;
  bool _isSaving = false;
  bool _isTailoring = false;
  bool _isSubmittingFeedback = false;
  bool _isLoadingFullDescription = false;
  late String _currentStatus;
  late bool _hasTailoredDocs;
  late bool _isAdmin;
  late String _userFeedback;
  late Set<String> _feedbackTags;
  late String _feedbackReason;
  late final TextEditingController _otherReasonController;
  late Map<String, double> _fxRates;
  late String _displayCurrency;

  static const Map<String, String> _badMatchReasonLabels = {
    'location': 'Location / Visa',
    'yoe': 'Too Senior / YoE',
    'salary': 'Low Pay',
    'employment_type': 'Intern / Freelance / Type',
    'role_domain': 'Wrong Role / Domain',
    'stack': 'Stack Mismatch',
    'other': 'Other',
  };

  @override
  void initState() {
    super.initState();
    _resolvedJob = widget.job;
    _currentStatus = widget.job.applicationStatus;
    _hasTailoredDocs = widget.job.hasTailoredDocs;
    _userFeedback = widget.job.userFeedback;
    _feedbackTags = widget.job.feedbackTags.toSet();
    _feedbackReason = widget.job.feedbackReason;
    _otherReasonController = TextEditingController(text: _feedbackReason);
    _isAdmin = widget.isAdmin ?? ApiService.isMasterAdmin;
    _fxRates = widget.fxRates.isNotEmpty
        ? Map<String, double>.from(widget.fxRates)
        : Map<String, double>.from(CurrencyConverter.defaultFallbackRates);
    _displayCurrency = widget.initialDisplayCurrency;
    if (widget.isAdmin == null && !_isAdmin) {
      _loadAdminStatus();
    }
    if (widget.fxRates.isEmpty && widget.job.salaryText.isNotEmpty) {
      _loadFXRates();
    }
    if (widget.job.jobId.isNotEmpty) {
      _apiService.markJobAsViewed(widget.job.jobId);
    }
    _hydrateFullDescriptionIfNeeded();
  }

  @override
  void didUpdateWidget(covariant JobDetailPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.isAdmin != null) {
      _isAdmin = widget.isAdmin!;
    }
    if (widget.fxRates.isNotEmpty) {
      _fxRates = Map<String, double>.from(widget.fxRates);
    }
    if (oldWidget.initialDisplayCurrency != widget.initialDisplayCurrency) {
      _displayCurrency = widget.initialDisplayCurrency;
    }
    if (oldWidget.job.jobId != widget.job.jobId) {
      _resolvedJob = widget.job;
      _isLoadingFullDescription = false;
      _currentStatus = widget.job.applicationStatus;
      _hasTailoredDocs = widget.job.hasTailoredDocs;
      _userFeedback = widget.job.userFeedback;
      _feedbackTags = widget.job.feedbackTags.toSet();
      _feedbackReason = widget.job.feedbackReason;
      _otherReasonController.text = _feedbackReason;
      _displayCurrency = widget.initialDisplayCurrency;
      if (widget.job.jobId.isNotEmpty) {
        _apiService.markJobAsViewed(widget.job.jobId);
      }
      _hydrateFullDescriptionIfNeeded();
    } else if (_resolvedJob.rawDescription.trim().isEmpty &&
        widget.job.rawDescription.trim().isNotEmpty) {
      _resolvedJob = widget.job;
      _isLoadingFullDescription = false;
    }
  }

  Future<void> _hydrateFullDescriptionIfNeeded() async {
    final targetJobId = _resolvedJob.jobId;
    if (targetJobId.isEmpty || _resolvedJob.rawDescription.trim().isNotEmpty) {
      return;
    }
    _isLoadingFullDescription = true;
    final hydrated = await _apiService.fetchJobById(targetJobId);
    if (!mounted || _resolvedJob.jobId != targetJobId) {
      return;
    }
    MatchedJob? hydratedMerged;
    setState(() {
      _isLoadingFullDescription = false;
      if (hydrated != null) {
        hydratedMerged = hydrated.copyWith(
          applicationStatus: _currentStatus,
          hasTailoredDocs: _hasTailoredDocs || hydrated.hasTailoredDocs,
          userFeedback: _userFeedback,
          feedbackTags: _feedbackTags.toList(),
          feedbackReason: _feedbackReason,
        );
        _resolvedJob = hydratedMerged!;
      }
    });
    if (hydratedMerged != null) {
      widget.onJobHydrated?.call(hydratedMerged!);
    }
  }

  @override
  void dispose() {
    _otherReasonController.dispose();
    super.dispose();
  }

  Future<void> _handleMatchFeedback(String clickedFeedback) async {
    final nextFeedback = _userFeedback == clickedFeedback ? '' : clickedFeedback;
    final previousFeedback = _userFeedback;
    final previousTags = Set<String>.from(_feedbackTags);
    final previousReason = _feedbackReason;
    final nextTags = nextFeedback == 'bad' ? Set<String>.from(_feedbackTags) : <String>{};
    final nextReason = nextFeedback == 'bad' ? _feedbackReason : '';
    final orderedTags = _badMatchReasonLabels.keys.where(nextTags.contains).toList();
    setState(() {
      _userFeedback = nextFeedback;
      _feedbackTags = nextTags;
      _feedbackReason = nextReason;
      if (nextFeedback != 'bad') {
        _otherReasonController.clear();
      }
      _isSubmittingFeedback = true;
    });
    widget.onFeedbackChanged?.call(nextFeedback);
    widget.onFeedbackUpdated?.call(nextFeedback, orderedTags, nextReason);

    final ok = await _apiService.submitMatchFeedback(
      widget.job.jobId,
      nextFeedback.isEmpty ? 'clear' : nextFeedback,
      reason: nextReason,
      tags: orderedTags,
    );
    if (!mounted) return;

    setState(() {
      _isSubmittingFeedback = false;
      if (!ok) {
        _userFeedback = previousFeedback;
        _feedbackTags = previousTags;
        _feedbackReason = previousReason;
        _otherReasonController.text = previousReason;
      }
    });
    if (!ok) {
      final restoredTags = _badMatchReasonLabels.keys.where(previousTags.contains).toList();
      widget.onFeedbackChanged?.call(previousFeedback);
      widget.onFeedbackUpdated?.call(previousFeedback, restoredTags, previousReason);
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Failed to save AI calibration feedback'),
          duration: Duration(seconds: 2),
        ),
      );
    } else {
      final msg = nextFeedback == 'good'
          ? 'Saved as Good Match — future AI batches will prioritize similar roles.'
          : nextFeedback == 'bad'
              ? 'Saved as Bad Match — optionally tag why so good stacks stay protected.'
              : 'Match calibration feedback cleared.';
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(msg),
          duration: const Duration(seconds: 2),
          behavior: SnackBarBehavior.floating,
        ),
      );
    }
  }

  Future<void> _toggleFeedbackTag(String tagKey) async {
    if (_userFeedback != 'bad' || _isSubmittingFeedback) return;
    final previousTags = Set<String>.from(_feedbackTags);
    final previousReason = _feedbackReason;
    final nextTags = Set<String>.from(_feedbackTags);
    var nextReason = _feedbackReason;
    if (!nextTags.add(tagKey)) {
      nextTags.remove(tagKey);
      if (tagKey == 'other') {
        nextReason = '';
      }
    }
    final orderedTags = _badMatchReasonLabels.keys.where(nextTags.contains).toList();
    setState(() {
      _feedbackTags = nextTags;
      _feedbackReason = nextReason;
      if (tagKey == 'other' && !nextTags.contains('other')) {
        _otherReasonController.clear();
      }
      _isSubmittingFeedback = true;
    });
    widget.onFeedbackUpdated?.call('bad', orderedTags, nextReason);

    final ok = await _apiService.submitMatchFeedback(
      widget.job.jobId,
      'bad',
      reason: nextReason,
      tags: orderedTags,
    );
    if (!mounted) return;

    setState(() {
      _isSubmittingFeedback = false;
      if (!ok) {
        _feedbackTags = previousTags;
        _feedbackReason = previousReason;
        _otherReasonController.text = previousReason;
      }
    });
    if (!ok) {
      final restoredTags = _badMatchReasonLabels.keys.where(previousTags.contains).toList();
      widget.onFeedbackUpdated?.call('bad', restoredTags, previousReason);
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Failed to save bad-match reason tag'),
          duration: Duration(seconds: 2),
        ),
      );
    }
  }

  Future<void> _saveOtherFeedbackReason() async {
    if (_userFeedback != 'bad' || _isSubmittingFeedback) return;
    final trimmedReason = _otherReasonController.text.trim();
    final previousReason = _feedbackReason;
    final previousTags = Set<String>.from(_feedbackTags);
    final nextTags = Set<String>.from(_feedbackTags);
    if (trimmedReason.isNotEmpty) {
      nextTags.add('other');
    }
    final orderedTags = _badMatchReasonLabels.keys.where(nextTags.contains).toList();
    setState(() {
      _feedbackReason = trimmedReason;
      _feedbackTags = nextTags;
      _isSubmittingFeedback = true;
    });
    widget.onFeedbackUpdated?.call('bad', orderedTags, trimmedReason);

    final ok = await _apiService.submitMatchFeedback(
      widget.job.jobId,
      'bad',
      reason: trimmedReason,
      tags: orderedTags,
    );
    if (!mounted) return;

    setState(() {
      _isSubmittingFeedback = false;
      if (!ok) {
        _feedbackReason = previousReason;
        _feedbackTags = previousTags;
        _otherReasonController.text = previousReason;
      }
    });
    if (!ok) {
      final restoredTags = _badMatchReasonLabels.keys.where(previousTags.contains).toList();
      widget.onFeedbackUpdated?.call('bad', restoredTags, previousReason);
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Failed to save explanation'),
          duration: Duration(seconds: 2),
        ),
      );
    } else {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Saved custom reason for future AI matching'),
          duration: Duration(seconds: 2),
          behavior: SnackBarBehavior.floating,
        ),
      );
    }
  }

  Future<void> _loadFXRates() async {
    final rates = await _apiService.fetchCurrencyRates();
    if (mounted && rates.isNotEmpty) {
      setState(() => _fxRates = rates);
    }
  }

  Future<void> _loadAdminStatus() async {
    final isAdmin = await _apiService.checkIsMasterAdmin();
    if (mounted && isAdmin != _isAdmin) {
      setState(() => _isAdmin = isAdmin);
    }
  }

  void _copyJobDescriptionAndCompany() {
    Clipboard.setData(ClipboardData(text: _resolvedJob.copyableText));
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text('Copied "${_resolvedJob.company}" JD to clipboard'),
        duration: const Duration(seconds: 2),
        behavior: SnackBarBehavior.floating,
      ),
    );
  }

  void _copyJobUrl() {
    final cleanUrl = widget.job.url.trim();
    if (cleanUrl.isEmpty) return;
    Clipboard.setData(ClipboardData(text: cleanUrl));
    ScaffoldMessenger.of(context).showSnackBar(
      const SnackBar(
        content: Text('Job link copied to clipboard'),
        duration: Duration(seconds: 2),
        behavior: SnackBarBehavior.floating,
      ),
    );
  }

  void _openTailoredDocuments() {
    Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => TailoredDocumentsScreen(initialJobId: widget.job.jobId),
      ),
    );
  }

  Future<void> _handleSaveStatus(String status) async {
    setState(() => _isSaving = true);
    final success = await _apiService.createApplication(widget.job.jobId, status);
    if (!mounted) return;

    setState(() {
      _isSaving = false;
      if (success) {
        _currentStatus = status;
      }
    });

    if (widget.onStatusChanged != null && success) {
      widget.onStatusChanged!(status);
    }

    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(
          success
              ? 'Application status updated to $status'
              : 'Failed to update application status.',
        ),
      ),
    );
  }

  Future<void> _handleDismissJob() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
        title: const Row(
          children: [
            Icon(Icons.visibility_off_outlined, color: AppColors.error),
            SizedBox(width: 8),
            Text('Hide this Job?'),
          ],
        ),
        content: Text(
          'Hide "${widget.job.title}" at "${widget.job.company}" from your feed? It will stay safely stored in the database, but won\'t appear in your matches.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: const Text('Cancel'),
          ),
          ElevatedButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            style: ElevatedButton.styleFrom(
              backgroundColor: AppColors.error,
              foregroundColor: Colors.white,
            ),
            child: const Text('Hide Job'),
          ),
        ],
      ),
    );

    if (confirmed != true || !mounted) return;

    final success = await _apiService.dismissJob(widget.job.jobId);
    if (!mounted) return;

    if (success) {
      if (widget.onJobDismissed != null) {
        widget.onJobDismissed!(widget.job);
      }
    } else {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Failed to hide job. Please try again.')),
      );
    }
  }

  void _showOverleafUnconfiguredDialog() {
    showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
        title: const Row(
          children: [
            Icon(Icons.tune, color: AppColors.primary, size: 22),
            SizedBox(width: 10),
            Text(
              'Overleaf Setup Required',
              style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700),
            ),
          ],
        ),
        content: const Text(
          'To generate and compile LaTeX resumes and cover letters with AI, please configure your Open-Overleaf Server URL in Preferences.',
          style: TextStyle(fontSize: 14, color: AppColors.onSurfaceVariant, height: 1.4),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('Cancel'),
          ),
          ElevatedButton(
            onPressed: () {
              Navigator.of(dialogContext).pop();
              Navigator.of(context).push(
                MaterialPageRoute(
                  builder: (_) => const preferences_page.SetPreferencesScreen(),
                ),
              );
            },
            style: ElevatedButton.styleFrom(
              backgroundColor: AppColors.primary,
              foregroundColor: Colors.white,
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
            ),
            child: const Text('Configure in Preferences'),
          ),
        ],
      ),
    );
  }

  Future<void> _handleTailorApplication() async {
    if (_hasTailoredDocs) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: const Text('Tailored CV and Cover Letter already exist for this job application.'),
          action: SnackBarAction(
            label: 'Open',
            textColor: Colors.white,
            onPressed: _openTailoredDocuments,
          ),
        ),
      );
      return;
    }

    setState(() => _isTailoring = true);
    try {
      final result = await _apiService.tailorApplicationAsync(jobId: widget.job.jobId);
      if (!mounted) return;

      if (result != null &&
          (result['status'] == 'processing' ||
              result['status_code'] == 202 ||
              result['message'] != null)) {
        setState(() => _hasTailoredDocs = true);
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: const Row(
              children: [
                Icon(Icons.check_circle, color: Colors.white, size: 20),
                SizedBox(width: 10),
                Expanded(
                  child: Text(
                    'Tailoring started in background! Resume & Cover Letter will compile in Open-Overleaf and notify you once ready.',
                  ),
                ),
              ],
            ),
            backgroundColor: AppColors.primary,
            duration: const Duration(seconds: 5),
          ),
        );
      } else {
        final errorMessage = result?['error'] as String? ?? '';
        final statusCode = result?['status_code'] as int? ?? 0;
        final isAlreadyTailored = result?['already_tailored'] == true || statusCode == 409;
        final isUnconfigured = result?['unconfigured'] == true || statusCode == 422;

        if (isAlreadyTailored) {
          setState(() => _hasTailoredDocs = true);
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: const Text('Documents have already been generated for this application.'),
              action: SnackBarAction(
                label: 'Open',
                textColor: Colors.white,
                onPressed: _openTailoredDocuments,
              ),
            ),
          );
        } else if (isUnconfigured ||
            errorMessage.toLowerCase().contains('overleaf') ||
            errorMessage.toLowerCase().contains('preferences') ||
            errorMessage.toLowerCase().contains('unconfigured')) {
          _showOverleafUnconfiguredDialog();
        } else {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: Text(
                errorMessage.isNotEmpty
                    ? errorMessage
                    : 'Tailoring failed to start. Please try again.',
              ),
              backgroundColor: Colors.redAccent,
              action: SnackBarAction(
                label: 'Setup',
                textColor: Colors.white,
                onPressed: () {
                  Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => const preferences_page.SetPreferencesScreen(),
                    ),
                  );
                },
              ),
            ),
          );
        }
      }
    } finally {
      if (mounted) setState(() => _isTailoring = false);
    }
  }

  Future<void> _openJobUrl(String urlString) async {
    final cleanUrl = urlString.trim();
    if (cleanUrl.isEmpty) return;
    final Uri? uri = Uri.tryParse(cleanUrl);
    if (uri == null) return;

    try {
      final launched = await launchUrl(uri, mode: LaunchMode.externalApplication);
      if (!launched && mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Could not open URL: $cleanUrl')),
        );
      }
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Could not open URL: $cleanUrl')),
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        if (widget.showBackButton) _buildHeaderBar(),
        Expanded(
          child: SingleChildScrollView(
            padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 20),
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 960),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _buildHeroCard(),
                    const SizedBox(height: 20),
                    _buildSectionTitle('Match Analysis'),
                    const SizedBox(height: 12),
                    _buildMatchAnalysisCard(),
                    const SizedBox(height: 20),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Expanded(child: _buildSectionTitle('Job Description & Requirements')),
                        if (widget.job.url.isNotEmpty) ...[
                          TextButton.icon(
                            onPressed: _copyJobUrl,
                            icon: const Icon(Icons.link_outlined, size: 14),
                            label: const Text('Copy Link', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600)),
                            style: TextButton.styleFrom(
                              foregroundColor: AppColors.primary,
                              visualDensity: VisualDensity.compact,
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                            ),
                          ),
                          const SizedBox(width: 4),
                        ],
                        TextButton.icon(
                          onPressed: _copyJobDescriptionAndCompany,
                          icon: const Icon(Icons.content_copy_outlined, size: 14),
                          label: const Text('Copy JD', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600)),
                          style: TextButton.styleFrom(
                            foregroundColor: AppColors.primary,
                            visualDensity: VisualDensity.compact,
                            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    _buildDescriptionCard(),
                    const SizedBox(height: 24),
                  ],
                ),
              ),
            ),
          ),
        ),
        _buildBottomActionBar(),
      ],
    );
  }

  Widget _buildHeaderBar() {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
      decoration: const BoxDecoration(
        color: AppColors.surface,
        border: Border(
          bottom: BorderSide(color: AppColors.outlineVariant, width: 1),
        ),
      ),
      child: Row(
        children: [
          IconButton(
            icon: const Icon(Icons.arrow_back, color: AppColors.primary),
            onPressed: widget.onBackPressed ?? () => Navigator.maybePop(context),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              widget.job.company,
              style: const TextStyle(
                fontSize: 18,
                fontWeight: FontWeight.w700,
                color: AppColors.primary,
              ),
              overflow: TextOverflow.ellipsis,
            ),
          ),
          if (widget.job.url.isNotEmpty)
            IconButton(
              icon: const Icon(Icons.link_outlined, color: AppColors.onSurfaceVariant),
              tooltip: 'Copy Job Link',
              onPressed: _copyJobUrl,
            ),
          IconButton(
            icon: const Icon(Icons.content_copy_outlined, color: AppColors.onSurfaceVariant),
            tooltip: 'Copy JD & Company',
            onPressed: _copyJobDescriptionAndCompany,
          ),
          IconButton(
            icon: const Icon(Icons.visibility_off_outlined, color: AppColors.onSurfaceVariant),
            tooltip: 'Hide this Job',
            onPressed: _handleDismissJob,
          ),
        ],
      ),
    );
  }

  Widget _buildSectionTitle(String title) {
    return Text(
      title,
      style: const TextStyle(
        fontSize: 17,
        fontWeight: FontWeight.w700,
        color: AppColors.primary,
      ),
    );
  }

  Widget _buildHeroCard() {
    final isHighMatch = widget.job.matchScore >= 80;
    final isModerateMatch = widget.job.matchScore >= 60;

    return Container(
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.outlineVariant),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.04),
            blurRadius: 10,
            offset: const Offset(0, 3),
          )
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      widget.job.title,
                      style: const TextStyle(
                        fontSize: 22,
                        fontWeight: FontWeight.w800,
                        color: AppColors.primary,
                        letterSpacing: -0.3,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Row(
                      children: [
                        CompanyLogoAvatar(
                          companyName: widget.job.company,
                          jobUrl: widget.job.url,
                          size: 26,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            widget.job.company,
                            style: const TextStyle(
                              fontSize: 16,
                              fontWeight: FontWeight.w600,
                              color: AppColors.onSurfaceVariant,
                            ),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 12),
              Column(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: [
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                    decoration: BoxDecoration(
                      color: isHighMatch
                          ? AppColors.matchGreen
                          : isModerateMatch
                              ? AppColors.primaryContainer
                              : AppColors.surfaceContainerHigh,
                      borderRadius: BorderRadius.circular(16),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.bolt,
                          size: 14,
                          color: (isHighMatch || isModerateMatch)
                              ? Colors.white
                              : AppColors.outline,
                        ),
                        const SizedBox(width: 4),
                        Text(
                          widget.job.matchScore > 0
                              ? '${widget.job.matchScore}% Match'
                              : 'Unmatched',
                          style: TextStyle(
                            color: (isHighMatch || isModerateMatch)
                                ? Colors.white
                                : AppColors.outline,
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    'Status: ${_currentStatus == 'unapplied' ? 'NOT APPLIED' : _currentStatus.replaceAll('_', ' ').toUpperCase()}',
                    style: const TextStyle(
                      fontSize: 10,
                      fontWeight: FontWeight.w700,
                      color: AppColors.secondary,
                    ),
                  ),
                ],
              ),
            ],
          ),
          const SizedBox(height: 16),
          const Divider(color: AppColors.outlineVariant),
          const SizedBox(height: 12),
          Wrap(
            spacing: 14,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              _buildBadge(Icons.location_on_outlined, widget.job.location),
              if (widget.job.isRemote)
                _buildBadge(Icons.wifi, 'Remote Position'),
              if (widget.job.employmentTypeDisplay.isNotEmpty)
                _buildBadge(
                  Icons.badge_outlined,
                  widget.job.employmentTypeDisplay,
                  color: widget.job.isSpecialEmploymentType ? AppColors.primary : null,
                  isPill: widget.job.isSpecialEmploymentType,
                ),
              if (widget.job.seniority.isNotEmpty && widget.job.seniority != widget.job.employmentTypeDisplay)
                _buildBadge(Icons.workspace_premium_outlined, widget.job.seniority),
              if (widget.job.salaryText.isNotEmpty) _buildInteractiveSalaryBadge(),
              if (widget.job.scrapedAgoText.isNotEmpty)
                _buildBadge(Icons.schedule_outlined, 'Scraped ${widget.job.scrapedAgoText}'),
              if (widget.job.source.isNotEmpty)
                _buildBadge(Icons.source_outlined, 'Source: ${widget.job.source}'),
              if (_isAdmin && widget.job.aiModel.isNotEmpty)
                _buildBadge(
                  Icons.smart_toy_outlined,
                  'AI: ${widget.job.aiModel}',
                  color: AppColors.secondary,
                  isPill: true,
                ),
            ],
          ),
          if (_hasTailoredDocs) ...[
            const SizedBox(height: 14),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
              decoration: BoxDecoration(
                color: AppColors.matchGreen.withValues(alpha: 0.1),
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: AppColors.matchGreen.withValues(alpha: 0.3)),
              ),
              child: Row(
                children: [
                  const Icon(Icons.check_circle, size: 18, color: AppColors.matchGreen),
                  const SizedBox(width: 10),
                  const Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          'Tailored Documents Generated',
                          style: TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w700,
                            color: AppColors.matchGreen,
                          ),
                        ),
                        SizedBox(height: 2),
                        Text(
                          'CV and Cover Letter are available in your documents workspace.',
                          style: TextStyle(
                            fontSize: 11.5,
                            color: AppColors.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 8),
                  FilledButton.icon(
                    onPressed: _openTailoredDocuments,
                    icon: const Icon(Icons.open_in_new, size: 14),
                    label: const Text('Open', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700)),
                    style: FilledButton.styleFrom(
                      backgroundColor: AppColors.matchGreen,
                      foregroundColor: Colors.white,
                      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                      minimumSize: const Size(0, 32),
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                    ),
                  ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildInteractiveSalaryBadge() {
    final result = widget.job.formattedSalaryIn(_displayCurrency, _fxRates);
    if (result.text.isEmpty) return const SizedBox.shrink();

    final origCode = widget.job.currency.toUpperCase().trim().isEmpty ? 'USD' : widget.job.currency.toUpperCase().trim();
    final nextQuick = CurrencyConverter.nextQuickToggleCurrency(
      currentDisplayCurrency: _displayCurrency,
      jobOriginalCurrency: origCode,
    );
    final quickLabel = nextQuick == 'ORIGINAL' ? 'Original ($origCode)' : 'Convert to $nextQuick';
    final currencies = CurrencyConverter.availableCurrencies(_fxRates);

    return Wrap(
      spacing: 6,
      runSpacing: 4,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        Tooltip(
          message: result.isConverted
              ? 'Original: ${result.originalText} — Click to switch currency'
              : 'Click to convert to $nextQuick',
          child: InkWell(
            onTap: () {
              setState(() => _displayCurrency = nextQuick);
            },
            borderRadius: BorderRadius.circular(6),
            child: Container(
              height: 26,
              padding: const EdgeInsets.symmetric(horizontal: 8),
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: AppColors.matchGreen.withValues(alpha: 0.1),
                borderRadius: BorderRadius.circular(6),
                border: Border.all(color: AppColors.matchGreen.withValues(alpha: 0.25)),
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  const Icon(Icons.payments_outlined, size: 13, color: AppColors.matchGreen),
                  const SizedBox(width: 4),
                  Text(
                    result.text,
                    style: const TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w700,
                      color: AppColors.matchGreen,
                    ),
                  ),
                  if (result.isConverted) ...[
                    const SizedBox(width: 5),
                    Text(
                      '(Orig: ${result.originalText})',
                      style: const TextStyle(
                        fontSize: 10.5,
                        fontWeight: FontWeight.w500,
                        color: AppColors.onSurfaceVariant,
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
        ),
        InkWell(
          onTap: () => setState(() => _displayCurrency = nextQuick),
          borderRadius: BorderRadius.circular(6),
          child: Container(
            height: 26,
            padding: const EdgeInsets.symmetric(horizontal: 8),
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: AppColors.surfaceContainerLow,
              borderRadius: BorderRadius.circular(6),
              border: Border.all(color: AppColors.outlineVariant),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.center,
              children: [
                const Icon(Icons.swap_horiz, size: 13, color: AppColors.primary),
                const SizedBox(width: 4),
                Text(
                  quickLabel,
                  style: const TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w600,
                    color: AppColors.primary,
                  ),
                ),
              ],
            ),
          ),
        ),
        AppPopupMenuButton<String>(
          tooltip: 'Pick any currency',
          position: PopupMenuPosition.under,
          offset: const Offset(0, 6),
          constraints: const BoxConstraints(maxHeight: 340),
          color: AppColors.surfaceContainerLowest,
          surfaceTintColor: Colors.transparent,
          elevation: 6,
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          onSelected: (selected) => setState(() => _displayCurrency = selected),
          itemBuilder: (context) => [
            PopupMenuItem(
              value: 'ORIGINAL',
              child: Text('Original ($origCode)'),
            ),
            const PopupMenuDivider(),
            ...currencies.map(
              (code) => PopupMenuItem(
                value: code,
                child: Text('$code (${CurrencyConverter.currencySymbol(code).trim()})'),
              ),
            ),
          ],
          child: Container(
            height: 26,
            padding: const EdgeInsets.symmetric(horizontal: 5),
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: AppColors.surfaceContainerLow,
              borderRadius: BorderRadius.circular(6),
              border: Border.all(color: AppColors.outlineVariant),
            ),
            child: const Icon(Icons.arrow_drop_down, size: 16, color: AppColors.onSurfaceVariant),
          ),
        ),
      ],
    );
  }

  Widget _buildBadge(
    IconData icon,
    String text, {
    Color? color,
    bool isPill = false,
  }) {
    if (isPill) {
      final pillColor = color ?? AppColors.primary;
      return Container(
        height: 26,
        padding: const EdgeInsets.symmetric(horizontal: 8),
        decoration: BoxDecoration(
          color: pillColor.withValues(alpha: 0.1),
          borderRadius: BorderRadius.circular(6),
          border: Border.all(color: pillColor.withValues(alpha: 0.25)),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            Icon(icon, size: 13, color: pillColor),
            const SizedBox(width: 4),
            Flexible(
              child: Text(
                text,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 12,
                  height: 1.15,
                  fontWeight: FontWeight.w700,
                  color: pillColor,
                ),
              ),
            ),
          ],
        ),
      );
    }

    return Row(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        Icon(icon, size: 15, color: color ?? AppColors.onSurfaceVariant),
        const SizedBox(width: 4),
        Flexible(
          child: Text(
            text,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 13,
              fontWeight: color != null ? FontWeight.w600 : FontWeight.w500,
              color: color ?? AppColors.onSurfaceVariant,
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildMatchAnalysisCard() {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.outlineVariant),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Expanded(
                child: Text(
                  'AI Evaluation Rationale',
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.w700,
                    color: AppColors.primary,
                  ),
                ),
              ),
              if (_isAdmin && widget.job.aiModel.isNotEmpty)
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                  decoration: BoxDecoration(
                    color: AppColors.secondary.withValues(alpha: 0.1),
                    borderRadius: BorderRadius.circular(6),
                    border: Border.all(color: AppColors.secondary.withValues(alpha: 0.25)),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Icon(Icons.smart_toy_outlined, size: 12, color: AppColors.secondary),
                      const SizedBox(width: 4),
                      Text(
                        widget.job.aiModel,
                        style: const TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          color: AppColors.secondary,
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            widget.job.matchReasoning.isNotEmpty
                ? widget.job.matchReasoning
                : 'Direct role compatibility with your profile preferences.',
            style: const TextStyle(
              fontSize: 14,
              height: 1.5,
              color: AppColors.onSurface,
            ),
          ),
          if (widget.job.techStack.isNotEmpty) ...[
            const SizedBox(height: 16),
            const Text(
              'Required Tech Stack',
              style: TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w700,
                color: AppColors.primary,
              ),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: widget.job.techStack
                  .map(
                    (tech) => Chip(
                      label: Text(
                        tech,
                        style: const TextStyle(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                          color: AppColors.primary,
                        ),
                      ),
                      backgroundColor: AppColors.surfaceContainer,
                      side: const BorderSide(color: AppColors.outlineVariant),
                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                    ),
                  )
                  .toList(),
            ),
          ],
          const SizedBox(height: 16),
          const Divider(height: 1, color: AppColors.outlineVariant),
          const SizedBox(height: 12),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            alignment: WrapAlignment.spaceBetween,
            children: [
              Wrap(
                spacing: 6,
                runSpacing: 4,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: const [
                  Icon(Icons.tune, size: 15, color: AppColors.secondary),
                  Text(
                    'Fine-tune AI matching:',
                    style: TextStyle(
                      fontSize: 12.5,
                      fontWeight: FontWeight.w600,
                      color: AppColors.onSurfaceVariant,
                    ),
                  ),
                ],
              ),
              Wrap(
                spacing: 8,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  _buildFeedbackPillButton(
                    label: 'Good Match',
                    feedbackKey: 'good',
                    activeIcon: Icons.thumb_up,
                    inactiveIcon: Icons.thumb_up_outlined,
                    activeColor: AppColors.matchGreen,
                  ),
                  _buildFeedbackPillButton(
                    label: 'Bad Match',
                    feedbackKey: 'bad',
                    activeIcon: Icons.thumb_down,
                    inactiveIcon: Icons.thumb_down_outlined,
                    activeColor: AppColors.error,
                  ),
                ],
              ),
            ],
          ),
          if (_userFeedback == 'bad') ...[
            const SizedBox(height: 10),
            const Text(
              'Why was this a bad match? (Optional — protects matching tech stacks from location/YoE/pay penalties)',
              style: TextStyle(
                fontSize: 11,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 6),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: _badMatchReasonLabels.entries
                  .map((entry) => _buildReasonTagPill(entry.key, entry.value))
                  .toList(),
            ),
            if (_feedbackTags.contains('other') || _feedbackReason.trim().isNotEmpty) ...[
              const SizedBox(height: 8),
              Row(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: [
                  Expanded(
                    child: TextField(
                      controller: _otherReasonController,
                      minLines: 1,
                      maxLines: 2,
                      maxLength: 500,
                      onSubmitted: (_) => _saveOtherFeedbackReason(),
                      style: const TextStyle(fontSize: 12),
                      decoration: InputDecoration(
                        isDense: true,
                        counterText: '',
                        hintText: 'Why isn\'t this a match? (e.g. clearance required, agency role...)',
                        hintStyle: const TextStyle(fontSize: 11.5),
                        contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
                        filled: true,
                        fillColor: AppColors.surfaceContainerLow,
                        border: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(8),
                          borderSide: const BorderSide(color: AppColors.outlineVariant),
                        ),
                        enabledBorder: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(8),
                          borderSide: const BorderSide(color: AppColors.outlineVariant),
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  FilledButton.tonal(
                    onPressed: _isSubmittingFeedback ? null : _saveOtherFeedbackReason,
                    style: FilledButton.styleFrom(
                      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                      minimumSize: const Size(0, 36),
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
                    ),
                    child: const Text('Save', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600)),
                  ),
                ],
              ),
            ],
          ],
        ],
      ),
    );
  }

  Widget _buildReasonTagPill(String tagKey, String label) {
    final isSelected = _feedbackTags.contains(tagKey);
    return InkWell(
      onTap: _isSubmittingFeedback ? null : () => _toggleFeedbackTag(tagKey),
      borderRadius: BorderRadius.circular(14),
      child: Container(
        height: 26,
        padding: const EdgeInsets.symmetric(horizontal: 10),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: isSelected
              ? AppColors.error.withValues(alpha: 0.12)
              : AppColors.surfaceContainerLow,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(
            color: isSelected ? AppColors.error : AppColors.outlineVariant,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            if (isSelected) ...[
              const Icon(
                Icons.check,
                size: 12,
                color: AppColors.error,
              ),
              const SizedBox(width: 4),
            ],
            Text(
              label,
              style: TextStyle(
                fontSize: 11,
                height: 1.15,
                fontWeight: isSelected ? FontWeight.w700 : FontWeight.w500,
                color: isSelected ? AppColors.error : AppColors.onSurfaceVariant,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildFeedbackPillButton({
    required String label,
    required String feedbackKey,
    required IconData activeIcon,
    required IconData inactiveIcon,
    required Color activeColor,
  }) {
    final isSelected = _userFeedback == feedbackKey;
    return InkWell(
      onTap: _isSubmittingFeedback ? null : () => _handleMatchFeedback(feedbackKey),
      borderRadius: BorderRadius.circular(8),
      child: Container(
        height: 30,
        padding: const EdgeInsets.symmetric(horizontal: 10),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: isSelected ? activeColor.withValues(alpha: 0.14) : AppColors.surfaceContainerLow,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(
            color: isSelected ? activeColor : AppColors.outlineVariant,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            Icon(
              isSelected ? activeIcon : inactiveIcon,
              size: 14,
              color: isSelected ? activeColor : AppColors.onSurfaceVariant,
            ),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                fontSize: 12,
                height: 1.15,
                fontWeight: isSelected ? FontWeight.w700 : FontWeight.w600,
                color: isSelected ? activeColor : AppColors.onSurfaceVariant,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildDescriptionCard() {
    final hasRawDesc = _resolvedJob.rawDescription.trim().isNotEmpty;
    final hasSummary = _resolvedJob.summary.trim().isNotEmpty;

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.outlineVariant),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (hasSummary) ...[
            const Text(
              'Summary',
              style: TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w700,
                color: AppColors.primary,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              _resolvedJob.summary,
              style: const TextStyle(
                fontSize: 14,
                height: 1.5,
                color: AppColors.onSurface,
              ),
            ),
            if (hasRawDesc || _isLoadingFullDescription)
              const Divider(height: 24, color: AppColors.outlineVariant),
          ],
          if (_isLoadingFullDescription && !hasRawDesc) ...[
            const Row(
              children: [
                Icon(Icons.hourglass_empty_rounded, size: 15, color: AppColors.onSurfaceVariant),
                SizedBox(width: 8),
                Text(
                  'Loading full job description...',
                  style: TextStyle(
                    fontSize: 13,
                    color: AppColors.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ] else if (hasRawDesc) ...[
            if (hasSummary) const SizedBox(height: 6),
            JobDescriptionRenderer(
              content: _resolvedJob.rawDescription,
              onLinkTap: _openJobUrl,
            ),
          ] else if (!hasSummary) ...[
            const Text(
              'Full job description was not extracted cleanly.',
              style: TextStyle(
                fontSize: 14,
                height: 1.6,
                color: AppColors.onSurfaceVariant,
                fontStyle: FontStyle.italic,
              ),
            ),
            if (widget.job.url.isNotEmpty) ...[
              const SizedBox(height: 12),
              InkWell(
                onTap: () => _openJobUrl(widget.job.url),
                child: Text(
                  widget.job.url,
                  style: const TextStyle(
                    fontSize: 13,
                    color: AppColors.secondary,
                    decoration: TextDecoration.underline,
                  ),
                ),
              ),
            ],
          ],
        ],
      ),
    );
  }

  Widget _buildBottomActionBar() {
    final isBookmarked = _currentStatus == 'bookmarked';
    final isApplied = _currentStatus == 'applied';

    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        border: const Border(
          top: BorderSide(color: AppColors.outlineVariant, width: 1),
        ),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.04),
            blurRadius: 8,
            offset: const Offset(0, -2),
          )
        ],
      ),
      child: SafeArea(
        top: false,
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 1200),
            child: LayoutBuilder(
              builder: (context, constraints) {
                final isWide = constraints.maxWidth >= 700;

                return Row(
                  children: [
                    if (isWide) ...[
                      Expanded(
                        child: SingleChildScrollView(
                          scrollDirection: Axis.horizontal,
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              OutlinedButton.icon(
                                onPressed: _isSaving
                                    ? null
                                    : () => _handleSaveStatus(isBookmarked ? 'unbookmarked' : 'bookmarked'),
                                icon: Icon(
                                  isBookmarked ? Icons.bookmark : Icons.bookmark_border,
                                  color: isBookmarked ? AppColors.matchGreen : AppColors.primary,
                                  size: 16,
                                ),
                                label: Text(
                                  isBookmarked ? 'Saved' : 'Save',
                                  style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                                ),
                                style: OutlinedButton.styleFrom(
                                  foregroundColor: isBookmarked ? AppColors.matchGreen : AppColors.primary,
                                  side: BorderSide(
                                    color: isBookmarked ? AppColors.matchGreen : AppColors.outlineVariant,
                                  ),
                                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                  visualDensity: VisualDensity.compact,
                                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                                ),
                              ),
                              const SizedBox(width: 6),
                              OutlinedButton.icon(
                                onPressed: _isSaving
                                    ? null
                                    : () => _handleSaveStatus(isApplied ? 'not_applied' : 'applied'),
                                icon: Icon(
                                  isApplied ? Icons.check_circle : Icons.check_circle_outline,
                                  color: isApplied ? AppColors.matchGreen : AppColors.primary,
                                  size: 16,
                                ),
                                label: Text(
                                  isApplied ? 'Applied' : 'Mark Applied',
                                  style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                                ),
                                style: OutlinedButton.styleFrom(
                                  foregroundColor: isApplied ? AppColors.matchGreen : AppColors.primary,
                                  side: BorderSide(
                                    color: isApplied ? AppColors.matchGreen : AppColors.outlineVariant,
                                  ),
                                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                  visualDensity: VisualDensity.compact,
                                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                                ),
                              ),
                              if (widget.job.url.isNotEmpty) ...[
                                const SizedBox(width: 6),
                                OutlinedButton.icon(
                                  onPressed: () => _openJobUrl(widget.job.url),
                                  icon: const Icon(
                                    Icons.open_in_new,
                                    color: AppColors.primary,
                                    size: 15,
                                  ),
                                  label: const Text(
                                    'Apply on ATS',
                                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                                  ),
                                  style: OutlinedButton.styleFrom(
                                    foregroundColor: AppColors.primary,
                                    side: const BorderSide(color: AppColors.outlineVariant),
                                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                    visualDensity: VisualDensity.compact,
                                    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                                  ),
                                ),
                                const SizedBox(width: 6),
                                OutlinedButton.icon(
                                  onPressed: _copyJobUrl,
                                  icon: const Icon(
                                    Icons.link_outlined,
                                    color: AppColors.primary,
                                    size: 15,
                                  ),
                                  label: const Text(
                                    'Copy Link',
                                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                                  ),
                                  style: OutlinedButton.styleFrom(
                                    foregroundColor: AppColors.primary,
                                    side: const BorderSide(color: AppColors.outlineVariant),
                                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                    visualDensity: VisualDensity.compact,
                                    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                                  ),
                                ),
                              ],
                              const SizedBox(width: 6),
                              OutlinedButton.icon(
                                onPressed: _copyJobDescriptionAndCompany,
                                icon: const Icon(
                                  Icons.content_copy_outlined,
                                  color: AppColors.primary,
                                  size: 15,
                                ),
                                label: const Text(
                                  'Copy JD',
                                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                                ),
                                style: OutlinedButton.styleFrom(
                                  foregroundColor: AppColors.primary,
                                  side: const BorderSide(color: AppColors.outlineVariant),
                                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                  visualDensity: VisualDensity.compact,
                                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                                ),
                              ),
                              const SizedBox(width: 6),
                              OutlinedButton.icon(
                                onPressed: _handleDismissJob,
                                icon: const Icon(
                                  Icons.visibility_off_outlined,
                                  color: AppColors.error,
                                  size: 15,
                                ),
                                label: const Text(
                                  'Hide',
                                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                                ),
                                style: OutlinedButton.styleFrom(
                                  foregroundColor: AppColors.error,
                                  side: const BorderSide(color: AppColors.outlineVariant),
                                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                  visualDensity: VisualDensity.compact,
                                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                      const SizedBox(width: 8),
                    ] else ...[
                      IconButton.outlined(
                        visualDensity: VisualDensity.compact,
                        onPressed: _isSaving
                            ? null
                            : () => _handleSaveStatus(isBookmarked ? 'unbookmarked' : 'bookmarked'),
                        icon: Icon(
                          isBookmarked ? Icons.bookmark : Icons.bookmark_border,
                          color: isBookmarked ? AppColors.matchGreen : AppColors.primary,
                          size: 19,
                        ),
                        style: IconButton.styleFrom(
                          minimumSize: const Size(36, 36),
                          padding: const EdgeInsets.all(8),
                          side: BorderSide(
                            color: isBookmarked ? AppColors.matchGreen : AppColors.outlineVariant,
                          ),
                        ),
                        tooltip: isBookmarked ? 'Saved' : 'Save Job',
                      ),
                      const SizedBox(width: 6),
                      IconButton.outlined(
                        visualDensity: VisualDensity.compact,
                        onPressed: _isSaving
                            ? null
                            : () => _handleSaveStatus(isApplied ? 'not_applied' : 'applied'),
                        icon: Icon(
                          isApplied ? Icons.check_circle : Icons.check_circle_outline,
                          color: isApplied ? AppColors.matchGreen : AppColors.primary,
                          size: 19,
                        ),
                        style: IconButton.styleFrom(
                          minimumSize: const Size(36, 36),
                          padding: const EdgeInsets.all(8),
                          side: BorderSide(
                            color: isApplied ? AppColors.matchGreen : AppColors.outlineVariant,
                          ),
                        ),
                        tooltip: isApplied ? 'Applied' : 'Mark as Applied',
                      ),
                      if (widget.job.url.isNotEmpty) ...[
                        const SizedBox(width: 6),
                        IconButton.outlined(
                          visualDensity: VisualDensity.compact,
                          onPressed: () => _openJobUrl(widget.job.url),
                          icon: const Icon(
                            Icons.open_in_new,
                            color: AppColors.primary,
                            size: 18,
                          ),
                          style: IconButton.styleFrom(
                            minimumSize: const Size(36, 36),
                            padding: const EdgeInsets.all(8),
                            side: const BorderSide(color: AppColors.outlineVariant),
                          ),
                          tooltip: 'Open ATS Job Listing',
                        ),
                        const SizedBox(width: 6),
                        IconButton.outlined(
                          visualDensity: VisualDensity.compact,
                          onPressed: _copyJobUrl,
                          icon: const Icon(
                            Icons.link_outlined,
                            color: AppColors.primary,
                            size: 18,
                          ),
                          style: IconButton.styleFrom(
                            minimumSize: const Size(36, 36),
                            padding: const EdgeInsets.all(8),
                            side: const BorderSide(color: AppColors.outlineVariant),
                          ),
                          tooltip: 'Copy Job Link',
                        ),
                      ],
                      const SizedBox(width: 6),
                      IconButton.outlined(
                        visualDensity: VisualDensity.compact,
                        onPressed: _copyJobDescriptionAndCompany,
                        icon: const Icon(
                          Icons.content_copy_outlined,
                          color: AppColors.primary,
                          size: 18,
                        ),
                        style: IconButton.styleFrom(
                          minimumSize: const Size(36, 36),
                          padding: const EdgeInsets.all(8),
                          side: const BorderSide(color: AppColors.outlineVariant),
                        ),
                        tooltip: 'Copy JD & Company',
                      ),
                      const SizedBox(width: 6),
                      IconButton.outlined(
                        visualDensity: VisualDensity.compact,
                        onPressed: _handleDismissJob,
                        icon: const Icon(
                          Icons.visibility_off_outlined,
                          color: AppColors.error,
                          size: 18,
                        ),
                        style: IconButton.styleFrom(
                          minimumSize: const Size(36, 36),
                          padding: const EdgeInsets.all(8),
                          side: const BorderSide(color: AppColors.outlineVariant),
                        ),
                        tooltip: 'Hide Job',
                      ),
                    ],
                    if (isWide) ...[
                      if (_hasTailoredDocs)
                        Column(
                          crossAxisAlignment: CrossAxisAlignment.end,
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            ElevatedButton.icon(
                              onPressed: _openTailoredDocuments,
                              icon: const Icon(Icons.description, size: 15, color: Colors.white),
                              label: const Text(
                                'Open Tailored Documents',
                                style: TextStyle(fontWeight: FontWeight.w700, fontSize: 13),
                              ),
                              style: ElevatedButton.styleFrom(
                                backgroundColor: AppColors.matchGreen,
                                foregroundColor: Colors.white,
                                padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 16),
                                shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
                              ),
                            ),
                            const SizedBox(height: 2),
                            const Text(
                              'CV & Cover Letter Ready',
                              style: TextStyle(
                                fontSize: 10,
                                color: AppColors.matchGreen,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ],
                        )
                      else
                        Column(
                          crossAxisAlignment: CrossAxisAlignment.end,
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            ElevatedButton.icon(
                              onPressed: _isTailoring ? null : _handleTailorApplication,
                              icon: _isTailoring
                                  ? const SizedBox(
                                      width: 14,
                                      height: 14,
                                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                                    )
                                  : const Icon(Icons.auto_awesome, size: 15, color: Colors.white),
                              label: Text(
                                _isTailoring ? 'Starting Tailoring...' : 'Tailor Application',
                                style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 13),
                              ),
                              style: ElevatedButton.styleFrom(
                                backgroundColor: AppColors.primary,
                                foregroundColor: Colors.white,
                                padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 16),
                                shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
                              ),
                            ),
                            const SizedBox(height: 2),
                            const Text(
                              'ATS CV & Cover Letter in Overleaf',
                              style: TextStyle(
                                fontSize: 10,
                                color: AppColors.outline,
                                fontWeight: FontWeight.w500,
                              ),
                            ),
                          ],
                        ),
                    ] else ...[
                      const SizedBox(width: 10),
                      if (_hasTailoredDocs)
                        Expanded(
                          child: ElevatedButton.icon(
                            onPressed: _openTailoredDocuments,
                            icon: const Icon(Icons.description, size: 16, color: Colors.white),
                            label: const Text(
                              'Open Tailored Documents',
                              style: TextStyle(fontWeight: FontWeight.w700, fontSize: 13),
                              overflow: TextOverflow.ellipsis,
                              maxLines: 1,
                            ),
                            style: ElevatedButton.styleFrom(
                              backgroundColor: AppColors.matchGreen,
                              foregroundColor: Colors.white,
                              padding: const EdgeInsets.symmetric(vertical: 11, horizontal: 12),
                              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                            ),
                          ),
                        )
                      else
                        Expanded(
                          child: ElevatedButton.icon(
                            onPressed: _isTailoring ? null : _handleTailorApplication,
                            icon: _isTailoring
                                ? const SizedBox(
                                    width: 15,
                                    height: 15,
                                    child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                                  )
                                : const Icon(Icons.auto_awesome, size: 16, color: Colors.white),
                            label: Text(
                              _isTailoring ? 'Tailoring...' : 'Tailor Application',
                              style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 13),
                              overflow: TextOverflow.ellipsis,
                              maxLines: 1,
                            ),
                            style: ElevatedButton.styleFrom(
                              backgroundColor: AppColors.primary,
                              foregroundColor: Colors.white,
                              padding: const EdgeInsets.symmetric(vertical: 11, horizontal: 12),
                              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                            ),
                          ),
                        ),
                    ],
                  ],
                );
              },
            ),
            ),
          ),
        ),
      );
    }
}
