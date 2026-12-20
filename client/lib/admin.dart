import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'main.dart' show AppColors;
import 'models/scraper_telemetry_models.dart';
import 'services/api_service.dart';
import 'utils/file_download_helper.dart';
import 'widgets/app_popup_menu_button.dart';
import 'widgets/telemetry/ingestion_timeline_chart.dart';
import 'widgets/telemetry/score_distribution_chart.dart';
import 'widgets/telemetry/scraper_run_history_card.dart';
import 'widgets/telemetry/source_quality_leaderboard.dart';
import 'widgets/telemetry/source_volume_chart.dart';
import 'widgets/telemetry/telemetry_kpi_grid.dart';
import 'widgets/telemetry/ai_api_telemetry_card.dart';
import 'widgets/telemetry/linkedin_jd_health_card.dart';

/// Screen for Master Admin Control Panel.
class MasterAdminScreen extends StatefulWidget {
  const MasterAdminScreen({super.key});

  @override
  State<MasterAdminScreen> createState() => _MasterAdminScreenState();
}

class _MasterAdminScreenState extends State<MasterAdminScreen>
    with SingleTickerProviderStateMixin {
  late TabController _tabController;
  final ApiService _apiService = ApiService();

  final TextEditingController _emailController = TextEditingController();
  final TextEditingController _notesController = TextEditingController();
  final TextEditingController _manualKeywordController = TextEditingController();

  List<Map<String, dynamic>> _whitelistedEmails = [];
  List<Map<String, dynamic>> _pendingKeywords = [];
  List<Map<String, dynamic>> _masterKeywords = [];
  List<Map<String, dynamic>> _registeredUsers = [];
  ScraperTelemetryData? _telemetryData;
  bool _isLoading = true;
  bool _isPipelineStopped = false;
  bool _isRestartingPipeline = false;
  bool _isAddingKeyword = false;
  bool _isExportingKeywords = false;

  @override
  void initState() {
    super.initState();
    _tabController = TabController(length: 4, vsync: this);
    _loadAdminData();
  }

  @override
  void dispose() {
    _tabController.dispose();
    _emailController.dispose();
    _notesController.dispose();
    _manualKeywordController.dispose();
    super.dispose();
  }

  Future<void> _loadAdminData({bool forceRefreshTelemetry = false}) async {
    setState(() {
      _isLoading = true;
    });

    final results = await Future.wait([
      _apiService.fetchWhitelistedEmails(),
      _apiService.fetchPendingKeywords(),
      _apiService.fetchMasterKeywordsForAdmin(),
      _apiService.fetchUsersForAdmin(),
      _apiService.fetchScraperTelemetryData(forceRefresh: forceRefreshTelemetry),
      _apiService.fetchAIPipelineStatus(),
    ]);

    final emails = results[0] as List<Map<String, dynamic>>;
    final keywords = results[1] as List<Map<String, dynamic>>;
    final masterKw = results[2] as List<Map<String, dynamic>>;
    final users = results[3] as List<Map<String, dynamic>>;
    final telemetry = results[4] as ScraperTelemetryData?;
    final pipelineStatus = results[5] as Map<String, dynamic>?;

    if (!mounted) return;

    setState(() {
      _whitelistedEmails = emails;
      _pendingKeywords = keywords;
      _masterKeywords = masterKw;
      _registeredUsers = users;
      _telemetryData = telemetry;
      _isPipelineStopped = pipelineStatus?['is_permanently_stopped'] == true;
      _isLoading = false;
    });
  }

  Future<void> _restartAIPipeline() async {
    setState(() {
      _isRestartingPipeline = true;
    });

    final success = await _apiService.restartAIPipeline();

    if (!mounted) return;

    setState(() {
      _isRestartingPipeline = false;
    });

    if (success) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('AI matching pipeline restarted and resumed successfully.'),
        ),
      );
      _loadAdminData();
    } else {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Failed to restart AI matching pipeline.'),
        ),
      );
    }
  }

  Future<void> _addManualMasterKeyword() async {
    final rawText = _manualKeywordController.text.trim();
    if (rawText.isEmpty) return;

    // Split by comma (and newlines)
    final tokens = rawText
        .split(RegExp(r'[,;\n]+'))
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();

    if (tokens.isEmpty) return;

    // Deduplicate within the input while preserving order
    final seen = <String>{};
    final uniqueTokens = <String>[];
    for (final token in tokens) {
      final lower = token.toLowerCase();
      if (!seen.contains(lower)) {
        seen.add(lower);
        uniqueTokens.add(token);
      }
    }

    setState(() {
      _isAddingKeyword = true;
    });

    try {
      final result = await _apiService.addMasterKeywords(uniqueTokens, category: 'scraper');

      if (!mounted) return;

      if (result.addedCount > 0) {
        _manualKeywordController.clear();
        String msg = 'Added ${result.addedCount} keyword${result.addedCount > 1 ? 's' : ''} to master dictionary';
        if (result.skipped.isNotEmpty) {
          msg += ' (${result.skipped.length} already existed: ${result.skipped.join(', ')})';
        }
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(msg),
            backgroundColor: AppColors.primary,
          ),
        );
        _loadAdminData();
      } else {
        String msg = 'No new keywords added.';
        if (result.skipped.isNotEmpty) {
          msg += ' Already exists: ${result.skipped.join(', ')}';
        } else {
          msg += ' Failed to add keyword(s).';
        }
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(msg),
            backgroundColor: AppColors.error,
          ),
        );
      }
    } finally {
      if (mounted) {
        setState(() {
          _isAddingKeyword = false;
        });
      }
    }
  }

  Future<void> _exportKeywords(String type) async {
    if (_masterKeywords.isEmpty && type != 'pending_json') {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('No active master keywords to export.')),
      );
      return;
    }

    setState(() {
      _isExportingKeywords = true;
    });

    try {
      final List<String> keywordStrings = _masterKeywords
          .map((item) => (item['keyword'] as String? ?? '').trim())
          .where((k) => k.isNotEmpty)
          .toList();

      String content = '';
      String fileName = '';
      String mimeType = '';
      String successLabel = '';

      switch (type) {
        case 'json_list':
          content = const JsonEncoder.withIndent('  ').convert(keywordStrings);
          fileName = 'master_keywords.json';
          mimeType = 'application/json';
          successLabel = '${keywordStrings.length} keywords as JSON list';
          break;
        case 'json_full':
          content = const JsonEncoder.withIndent('  ').convert(_masterKeywords);
          fileName = 'master_keywords_full.json';
          mimeType = 'application/json';
          successLabel = '${_masterKeywords.length} master keywords with metadata';
          break;
        case 'txt_comma':
          content = keywordStrings.join(', ');
          fileName = 'master_keywords.txt';
          mimeType = 'text/plain;charset=utf-8';
          successLabel = '${keywordStrings.length} keywords as comma-separated text';
          break;
        case 'txt_lines':
          content = keywordStrings.join('\n');
          fileName = 'master_keywords.txt';
          mimeType = 'text/plain;charset=utf-8';
          successLabel = '${keywordStrings.length} keywords as newline list';
          break;
        case 'pending_json':
          content = const JsonEncoder.withIndent('  ').convert(_pendingKeywords);
          fileName = 'pending_keywords.json';
          mimeType = 'application/json';
          successLabel = '${_pendingKeywords.length} pending keywords';
          break;
        default:
          return;
      }

      final bytes = utf8.encode(content);
      await FileDownloadHelper.downloadAndOpenFile(
        bytes: bytes,
        fileName: fileName,
        mimeType: mimeType,
      );

      if (!mounted) return;

      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('Exported $successLabel ($fileName)'),
          action: SnackBarAction(
            label: 'Copy text',
            textColor: Colors.white,
            onPressed: () {
              Clipboard.setData(ClipboardData(text: content));
              ScaffoldMessenger.of(context).showSnackBar(
                const SnackBar(
                  content: Text('Exported content copied to clipboard!'),
                  duration: Duration(seconds: 2),
                ),
              );
            },
          ),
        ),
      );
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('Export failed: $e'),
          backgroundColor: AppColors.error,
        ),
      );
    } finally {
      if (mounted) {
        setState(() {
          _isExportingKeywords = false;
        });
      }
    }
  }

  Future<void> _deleteMasterKeyword(int id, String keyword) async {
    final success = await _apiService.deleteMasterKeyword(id);

    if (!mounted) return;

    if (success) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Deleted keyword "$keyword"')),
      );
      _loadAdminData();
    }
  }

  Future<void> _toggleUserAIMatching(String userId, bool enabled) async {
    final success = await _apiService.toggleUserAIMatching(userId, enabled);

    if (!mounted) return;

    if (success) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            enabled
                ? 'AI Job Matching enabled for user'
                : 'AI Job Matching disabled for user',
          ),
        ),
      );
      _loadAdminData();
    } else {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Failed to update user AI matching state')),
      );
    }
  }

  Future<void> _addWhitelistedEmail() async {
    final email = _emailController.text.trim();
    if (email.isEmpty) return;

    final success = await _apiService.addWhitelistedEmail(
      email,
      _notesController.text.trim(),
    );

    if (!mounted) return;

    if (success) {
      _emailController.clear();
      _notesController.clear();
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Added $email to whitelist')),
      );
      _loadAdminData();
    } else {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Failed to add email to whitelist')),
      );
    }
  }

  Future<void> _removeWhitelistedEmail(String id, String email) async {
    final success = await _apiService.deleteWhitelistedEmail(id);

    if (!mounted) return;

    if (success) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Removed $email from whitelist')),
      );
      _loadAdminData();
    }
  }

  Future<void> _processKeyword(String id, bool approve) async {
    final success = await _apiService.approveKeyword(id, approve);

    if (!mounted) return;

    if (success) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            approve ? 'Approved keyword recommendation' : 'Rejected keyword',
          ),
        ),
      );
      _loadAdminData();
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: _buildAppBar(),
      body: _isLoading
          ? const Center(child: CircularProgressIndicator())
          : TabBarView(
              controller: _tabController,
              children: [
                _buildUsersTab(),
                _buildWhitelistTab(),
                _buildKeywordQueueTab(),
                _buildScraperTelemetryTab(),
              ],
            ),
    );
  }

  PreferredSizeWidget _buildAppBar() {
    return AppBar(
      backgroundColor: AppColors.surface,
      elevation: 0,
      scrolledUnderElevation: 0,
      title: const Text(
        'Master Admin Control',
        style: TextStyle(
          color: AppColors.primary,
          fontSize: 20,
          fontWeight: FontWeight.bold,
        ),
      ),
      bottom: TabBar(
        controller: _tabController,
        labelColor: AppColors.primary,
        indicatorColor: AppColors.primary,
        isScrollable: true,
        tabAlignment: TabAlignment.start,
        tabs: const [
          Tab(text: 'User AI Search'),
          Tab(text: 'Access Whitelist'),
          Tab(text: 'Keywords Queue'),
          Tab(text: 'Scraper Telemetry'),
        ],
      ),
    );
  }

  Widget _buildWhitelistTab() {
    return SingleChildScrollView(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              color: AppColors.surfaceContainerLowest,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: AppColors.outlineVariant),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Add New Whitelisted User',
                  style: TextStyle(
                    fontSize: 16,
                    fontWeight: FontWeight.bold,
                    color: AppColors.primary,
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _emailController,
                  keyboardType: TextInputType.emailAddress,
                  decoration: const InputDecoration(
                    labelText: 'User Email Address',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _notesController,
                  decoration: const InputDecoration(
                    labelText: 'Notes / User Role (Optional)',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
                const SizedBox(height: 16),
                SizedBox(
                  width: double.infinity,
                  child: ElevatedButton.icon(
                    onPressed: _addWhitelistedEmail,
                    icon: const Icon(Icons.person_add),
                    label: const Text('Add to Access Whitelist'),
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.primary,
                      foregroundColor: Colors.white,
                      padding: const EdgeInsets.symmetric(vertical: 12),
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 24),
          const Text(
            'Whitelisted Accounts',
            style: TextStyle(
              fontSize: 18,
              fontWeight: FontWeight.bold,
              color: AppColors.primary,
            ),
          ),
          const SizedBox(height: 12),
          ListView.builder(
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            itemCount: _whitelistedEmails.length,
            itemBuilder: (context, index) {
              final item = _whitelistedEmails[index];
              return Card(
                margin: const EdgeInsets.only(bottom: 8),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(8),
                  side: const BorderSide(color: AppColors.outlineVariant),
                ),
                child: ListTile(
                  leading: const Icon(Icons.verified_user, color: AppColors.successGreen),
                  title: Text(item['email'] ?? ''),
                  subtitle: Text(item['notes']?.isEmpty ?? true ? 'No notes' : item['notes']),
                  trailing: IconButton(
                    icon: const Icon(Icons.delete_outline, color: AppColors.error),
                    onPressed: () => _removeWhitelistedEmail(
                      item['id'] as String,
                      item['email'] as String,
                    ),
                  ),
                ),
              );
            },
          ),
        ],
      ),
    );
  }

  Widget _buildKeywordQueueTab() {
    return SingleChildScrollView(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              color: AppColors.surfaceContainerLowest,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: AppColors.outlineVariant),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Add Master Keyword Manually',
                  style: TextStyle(
                    fontSize: 16,
                    fontWeight: FontWeight.bold,
                    color: AppColors.primary,
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _manualKeywordController,
                  minLines: 1,
                  maxLines: 3,
                  decoration: const InputDecoration(
                    labelText: 'Keyword(s) (comma-separated, e.g. rust, Kubernetes, fastapi)',
                    hintText: 'Enter keyword(s) separated by commas',
                    helperText: 'You can add multiple keywords at once using commas as separators',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
                const SizedBox(height: 14),
                SizedBox(
                  width: double.infinity,
                  child: ElevatedButton.icon(
                    onPressed: _isAddingKeyword ? null : _addManualMasterKeyword,
                    icon: _isAddingKeyword
                        ? const SizedBox(
                            width: 16,
                            height: 16,
                            child: CircularProgressIndicator(
                              strokeWidth: 2,
                              color: Colors.white,
                            ),
                          )
                        : const Icon(Icons.add),
                    label: Text(_isAddingKeyword ? 'Adding...' : 'Add Master Keyword(s)'),
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.primary,
                      foregroundColor: Colors.white,
                      padding: const EdgeInsets.symmetric(vertical: 12),
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 24),
          const Text(
            'Pending Keyword Recommendations from Gemini Flash',
            style: TextStyle(
              fontSize: 16,
              fontWeight: FontWeight.bold,
              color: AppColors.primary,
            ),
          ),
          const SizedBox(height: 4),
          const Text(
            'Extracted from candidate CVs and bio text. Approving adds them to the master dictionary.',
            style: TextStyle(
              fontSize: 13,
              color: AppColors.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 12),
          _pendingKeywords.isEmpty
              ? const Padding(
                  padding: EdgeInsets.symmetric(vertical: 12),
                  child: Text(
                    'No pending keyword suggestions for review.',
                    style: TextStyle(color: AppColors.onSurfaceVariant, fontStyle: FontStyle.italic),
                  ),
                )
              : ListView.builder(
                  shrinkWrap: true,
                  physics: const NeverScrollableScrollPhysics(),
                  itemCount: _pendingKeywords.length,
                  itemBuilder: (context, index) {
                    final item = _pendingKeywords[index];
                    return Card(
                      margin: const EdgeInsets.only(bottom: 8),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                        side: const BorderSide(color: AppColors.outlineVariant),
                      ),
                      child: ListTile(
                        leading: const Icon(Icons.auto_awesome, color: AppColors.primary),
                        title: Text(
                          item['keyword'] ?? '',
                          style: const TextStyle(fontWeight: FontWeight.bold),
                        ),
                        trailing: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            IconButton(
                              icon: const Icon(Icons.check_circle, color: AppColors.successGreen),
                              onPressed: () => _processKeyword(
                                item['id'] as String,
                                true,
                              ),
                            ),
                            IconButton(
                              icon: const Icon(Icons.cancel, color: AppColors.error),
                              onPressed: () => _processKeyword(
                                item['id'] as String,
                                false,
                              ),
                            ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
          const SizedBox(height: 24),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Text(
                'Current Master Keywords (${_masterKeywords.length})',
                style: const TextStyle(
                  fontSize: 16,
                  fontWeight: FontWeight.bold,
                  color: AppColors.primary,
                ),
              ),
              AppPopupMenuButton<String>(
                tooltip: 'Export current keywords',
                enabled: _masterKeywords.isNotEmpty && !_isExportingKeywords,
                onSelected: (type) => _exportKeywords(type),
                itemBuilder: (context) => [
                  const PopupMenuItem(
                    value: 'json_list',
                    child: Row(
                      children: [
                        Icon(Icons.data_object, size: 18, color: AppColors.primary),
                        SizedBox(width: 8),
                        Text('Export as JSON (Keywords List)'),
                      ],
                    ),
                  ),
                  const PopupMenuItem(
                    value: 'json_full',
                    child: Row(
                      children: [
                        Icon(Icons.code, size: 18, color: AppColors.primary),
                        SizedBox(width: 8),
                        Text('Export as JSON (Full Metadata)'),
                      ],
                    ),
                  ),
                  const PopupMenuDivider(),
                  const PopupMenuItem(
                    value: 'txt_comma',
                    child: Row(
                      children: [
                        Icon(Icons.short_text, size: 18, color: AppColors.primary),
                        SizedBox(width: 8),
                        Text('Export as TXT (Comma-separated)'),
                      ],
                    ),
                  ),
                  const PopupMenuItem(
                    value: 'txt_lines',
                    child: Row(
                      children: [
                        Icon(Icons.format_list_bulleted, size: 18, color: AppColors.primary),
                        SizedBox(width: 8),
                        Text('Export as TXT (One per line)'),
                      ],
                    ),
                  ),
                  if (_pendingKeywords.isNotEmpty) ...[
                    const PopupMenuDivider(),
                    const PopupMenuItem(
                      value: 'pending_json',
                      child: Row(
                        children: [
                          Icon(Icons.auto_awesome, size: 18, color: AppColors.primary),
                          SizedBox(width: 8),
                          Text('Export Pending Recommendations (JSON)'),
                        ],
                      ),
                    ),
                  ],
                ],
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                  decoration: BoxDecoration(
                    color: AppColors.surfaceContainerLowest,
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(
                      color: _masterKeywords.isEmpty
                          ? AppColors.outlineVariant.withValues(alpha: 0.5)
                          : AppColors.outlineVariant,
                    ),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (_isExportingKeywords)
                        const SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      else
                        Icon(
                          Icons.file_download_outlined,
                          size: 16,
                          color: _masterKeywords.isEmpty
                              ? Colors.grey
                              : AppColors.primary,
                        ),
                      const SizedBox(width: 6),
                      Text(
                        'Export',
                        style: TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                          color: _masterKeywords.isEmpty
                              ? Colors.grey
                              : AppColors.primary,
                        ),
                      ),
                      const SizedBox(width: 2),
                      Icon(
                        Icons.arrow_drop_down,
                        size: 18,
                        color: _masterKeywords.isEmpty
                            ? Colors.grey
                            : AppColors.primary,
                      ),
                    ],
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          const Text(
            'Keywords used by the scraper orchestrator and AI match engine.',
            style: TextStyle(
              fontSize: 13,
              color: AppColors.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 12),
          _masterKeywords.isEmpty
              ? const Padding(
                  padding: EdgeInsets.symmetric(vertical: 12),
                  child: Text(
                    'No active master keywords.',
                    style: TextStyle(color: AppColors.onSurfaceVariant, fontStyle: FontStyle.italic),
                  ),
                )
              : ListView.builder(
                  shrinkWrap: true,
                  physics: const NeverScrollableScrollPhysics(),
                  itemCount: _masterKeywords.length,
                  itemBuilder: (context, index) {
                    final item = _masterKeywords[index];
                    final int id = (item['id'] as num?)?.toInt() ?? 0;
                    final String kw = item['keyword'] as String? ?? '';
                    final String cat = item['category'] as String? ?? 'general';

                    return Card(
                      margin: const EdgeInsets.only(bottom: 6),
                      elevation: 0,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                        side: const BorderSide(color: AppColors.outlineVariant),
                      ),
                      child: ListTile(
                        dense: true,
                        leading: const Icon(Icons.label_outline, size: 20, color: AppColors.primary),
                        title: Text(
                          kw,
                          style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14),
                        ),
                        subtitle: Text('Category: $cat', style: const TextStyle(fontSize: 11)),
                        trailing: IconButton(
                          icon: const Icon(Icons.delete_outline, size: 18, color: AppColors.error),
                          onPressed: () => _deleteMasterKeyword(id, kw),
                        ),
                      ),
                    );
                  },
                ),
        ],
      ),
    );
  }

  Widget _buildUsersTab() {
    return SingleChildScrollView(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text(
            'User AI Job Matching Controls',
            style: TextStyle(
              fontSize: 20,
              fontWeight: FontWeight.bold,
              color: AppColors.primary,
            ),
          ),
          const SizedBox(height: 4),
          const Text(
            'Only Master Admin can enable or disable background AI job matching per user account.',
            style: TextStyle(
              fontSize: 13,
              color: AppColors.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 16),
          _buildPipelineStatusCard(),
          const SizedBox(height: 16),
          _registeredUsers.isEmpty
              ? const Padding(
                  padding: EdgeInsets.all(32),
                  child: Center(
                    child: Text('No registered users found in system.'),
                  ),
                )
              : ListView.builder(
                  shrinkWrap: true,
                  physics: const NeverScrollableScrollPhysics(),
                  itemCount: _registeredUsers.length,
                  itemBuilder: (context, index) {
                    final u = _registeredUsers[index];
                    final String userId = u['id'] as String;
                    final String email = u['primary_email'] as String? ?? 'No email';
                    final String name = u['full_name'] as String? ?? '';
                    final bool aiEnabled = u['ai_matching_enabled'] as bool? ?? false;
                    final bool isAdmin = u['is_master_admin'] as bool? ?? false;

                    return Card(
                      margin: const EdgeInsets.only(bottom: 8),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                        side: const BorderSide(color: AppColors.outlineVariant),
                      ),
                      child: ListTile(
                        leading: CircleAvatar(
                          backgroundColor: isAdmin
                              ? AppColors.primaryContainer
                              : AppColors.surfaceContainerHigh,
                          child: Icon(
                            isAdmin ? Icons.admin_panel_settings : Icons.person,
                            color: isAdmin ? Colors.white : AppColors.outline,
                          ),
                        ),
                        title: Text(
                          name.isNotEmpty ? '$name ($email)' : email,
                          style: const TextStyle(fontWeight: FontWeight.bold),
                        ),
                        subtitle: Text(
                          isAdmin
                              ? 'Role: Master Admin'
                              : 'AI Matching: ${aiEnabled ? "ENABLED" : "DISABLED"}',
                        ),
                        trailing: Switch(
                          value: aiEnabled,
                          onChanged: (val) {
                            _toggleUserAIMatching(userId, val);
                          },
                        ),
                      ),
                    );
                  },
                ),
        ],
      ),
    );
  }

  Widget _buildPipelineStatusCard() {
    if (_isPipelineStopped) {
      return Container(
        width: double.infinity,
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(
          color: AppColors.error.withValues(alpha: 0.08),
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: AppColors.error.withValues(alpha: 0.6), width: 1.5),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: const [
                Icon(Icons.warning_amber_rounded, color: AppColors.error, size: 24),
                SizedBox(width: 8),
                Text(
                  'AI Evaluation Pipeline Stopped',
                  style: TextStyle(
                    fontSize: 16,
                    fontWeight: FontWeight.bold,
                    color: AppColors.error,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 8),
            const Text(
              'All configured AI models exceeded error thresholds (e.g. rate limits or quotas). Background job matching is paused.',
              style: TextStyle(
                fontSize: 13,
                color: AppColors.onSurface,
                height: 1.35,
              ),
            ),
            const SizedBox(height: 14),
            ElevatedButton.icon(
              onPressed: _isRestartingPipeline ? null : _restartAIPipeline,
              icon: _isRestartingPipeline
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                    )
                  : const Icon(Icons.restart_alt, size: 18),
              label: const Text('Restart AI Pipeline'),
              style: ElevatedButton.styleFrom(
                backgroundColor: AppColors.error,
                foregroundColor: Colors.white,
                padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
              ),
            ),
          ],
        ),
      );
    }

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.outlineVariant),
      ),
      child: Row(
        children: [
          Container(
            padding: const EdgeInsets.all(8),
            decoration: BoxDecoration(
              color: AppColors.matchGreen.withValues(alpha: 0.12),
              shape: BoxShape.circle,
            ),
            child: const Icon(Icons.check_circle_outline, color: AppColors.matchGreen, size: 20),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: const [
                Text(
                  'AI Matching Pipeline: Active',
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.bold,
                    color: AppColors.primary,
                  ),
                ),
                SizedBox(height: 2),
                Text(
                  'Background worker evaluates incoming jobs across configured models.',
                  style: TextStyle(
                    fontSize: 12,
                    color: AppColors.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
          OutlinedButton.icon(
            onPressed: _isRestartingPipeline ? null : _restartAIPipeline,
            icon: _isRestartingPipeline
                ? const SizedBox(
                    width: 14,
                    height: 14,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Icons.refresh, size: 16),
            label: const Text('Reset', style: TextStyle(fontSize: 12)),
            style: OutlinedButton.styleFrom(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildScraperTelemetryTab() {
    if (_telemetryData == null) {
      return Center(
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            const Icon(Icons.insights, size: 48, color: AppColors.secondary),
            const SizedBox(height: 12),
            const Text(
              'No Telemetry Data Available',
              style: TextStyle(
                fontSize: 16,
                fontWeight: FontWeight.w700,
                color: AppColors.primary,
              ),
            ),
            const SizedBox(height: 6),
            const Text(
              'Failed to retrieve scraper statistics or runs are still initializing.',
              style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
            ),
            const SizedBox(height: 16),
            ElevatedButton.icon(
              onPressed: _loadAdminData,
              icon: const Icon(Icons.refresh),
              label: const Text('Retry'),
              style: ElevatedButton.styleFrom(
                backgroundColor: AppColors.primary,
                foregroundColor: Colors.white,
              ),
            ),
          ],
        ),
      );
    }

    final telemetry = _telemetryData!;

    return RefreshIndicator(
      onRefresh: () => _loadAdminData(forceRefreshTelemetry: true),
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Text(
                        'Scraper Telemetry Dashboard',
                        style: TextStyle(
                          fontSize: 22,
                          fontWeight: FontWeight.bold,
                          color: AppColors.primary,
                          letterSpacing: -0.5,
                        ),
                      ),
                      const SizedBox(height: 4),
                      Text(
                        'Live ingest volume, AI match quality analytics, source yields, and run logs',
                        style: TextStyle(
                          fontSize: 13,
                          color: AppColors.onSurfaceVariant.withValues(alpha: 0.85),
                        ),
                      ),
                    ],
                  ),
                ),
                IconButton(
                  icon: const Icon(Icons.refresh, color: AppColors.primary),
                  tooltip: 'Refresh Telemetry',
                  onPressed: () => _loadAdminData(forceRefreshTelemetry: true),
                ),
              ],
            ),
            const SizedBox(height: 18),
            _buildPipelineStatusCard(),
            const SizedBox(height: 16),
            LinkedInJdHealthCard(health: telemetry.linkedinEnrichmentHealth),
            const SizedBox(height: 16),
            TelemetryKpiGrid(kpis: telemetry.kpis),
            const SizedBox(height: 16),
            AiApiTelemetryCard(telemetry: telemetry.aiApiTelemetry),
            const SizedBox(height: 16),
            IngestionTimelineChart(timeline: telemetry.ingestionTimeline),
            const SizedBox(height: 16),
            LayoutBuilder(
              builder: (context, constraints) {
                if (constraints.maxWidth >= 960) {
                  return Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        child: SourceQualityLeaderboard(
                          sourcesQuality: telemetry.sourcesQuality,
                        ),
                      ),
                      const SizedBox(width: 16),
                      Expanded(
                        child: SourceVolumeChart(
                          sourcesVolume: telemetry.sourcesVolume,
                        ),
                      ),
                    ],
                  );
                }
                return Column(
                  children: [
                    SourceQualityLeaderboard(
                      sourcesQuality: telemetry.sourcesQuality,
                    ),
                    const SizedBox(height: 16),
                    SourceVolumeChart(
                      sourcesVolume: telemetry.sourcesVolume,
                    ),
                  ],
                );
              },
            ),
            const SizedBox(height: 16),
            ScoreDistributionChart(
              scoreDistribution: telemetry.scoreDistribution,
              topCompanies: telemetry.topCompanies,
            ),
            const SizedBox(height: 16),
            ScraperRunHistoryCard(
              runHealth: telemetry.runHealth,
              runs: telemetry.runs,
            ),
            const SizedBox(height: 32),
          ],
        ),
      ),
    );
  }
}
