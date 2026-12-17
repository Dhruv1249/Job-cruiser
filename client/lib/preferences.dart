import "dart:async";
import "package:flutter/foundation.dart" show kIsWeb;
import "package:flutter/material.dart";
import "package:url_launcher/url_launcher.dart";
import "auth.dart";
import "main.dart" show AppColors;
import "services/api_service.dart";
import "services/app_version_service.dart";
import "screens/edit_profile_screen.dart";

void main() {
  runApp(const SetPreferencesApp());
}

/// Structured summary of user target preferences saved locally and remotely.
class PreferenceSummary {
  const PreferenceSummary({
    required this.industries,
    required this.targetRoles,
    required this.baseSalary,
    required this.equityExpectation,
  });

  final List<String> industries;
  final List<String> targetRoles;
  final double baseSalary;
  final String equityExpectation;

  String get salaryLabel => "\$${baseSalary.toInt()}k+";

  Map<String, dynamic> toJson() {
    return {
      "industries": industries,
      "targetRoles": targetRoles,
      "baseSalary": baseSalary,
      "equityExpectation": equityExpectation,
    };
  }

  static PreferenceSummary fromJson(Map<String, dynamic> json) {
    return PreferenceSummary(
      industries: List<String>.from(json["industries"] as List<dynamic>? ?? const []),
      targetRoles: List<String>.from(json["targetRoles"] as List<dynamic>? ?? const []),
      baseSalary: (json["baseSalary"] as num?)?.toDouble() ?? 0,
      equityExpectation: json["equityExpectation"] as String? ?? "",
    );
  }
}

/// Standalone entry wrapper for preferences screen.
class SetPreferencesApp extends StatelessWidget {
  const SetPreferencesApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: "Set Preferences",
      debugShowCheckedModeBanner: false,
      theme: ThemeData(
        scaffoldBackgroundColor: AppColors.background,
        useMaterial3: true,
        fontFamily: "Inter",
        colorScheme: const ColorScheme.light(
          primary: AppColors.primary,
          surface: AppColors.surface,
          onSurface: AppColors.onSurface,
        ),
      ),
      home: const SetPreferencesScreen(),
    );
  }
}

/// Dedicated screen for configuring job matching criteria, search filters, compensation targets, and Open-Overleaf formatting.
class SetPreferencesScreen extends StatefulWidget {
  const SetPreferencesScreen({super.key, this.initialPreferences});

  final PreferenceSummary? initialPreferences;

  @override
  State<SetPreferencesScreen> createState() => _SetPreferencesScreenState();
}

class _SetPreferencesScreenState extends State<SetPreferencesScreen> {
  late final Set<String> _selectedIndustries;
  late final List<String> _currentTargets;
  late final TextEditingController _roleController;
  late final TextEditingController _overleafUrlController;
  late final TextEditingController _overleafSecretController;
  late final TextEditingController _overleafProjectController;
  late final TextEditingController _resumeTemplateController;
  late final TextEditingController _coverLetterTemplateController;
  late final TextEditingController _locationController;
  late final TextEditingController _industryController;
  late final TextEditingController _salaryInputController;
  late final TextEditingController _customMatchingPromptController;
  late final TextEditingController _excludedKeywordController;
  late final TextEditingController _excludedCompanyController;

  late double _baseSalary;
  late String _equityExpectation;
  final Set<String> _selectedWorkModels = {};
  final Set<String> _selectedSeniorities = {};
  final Set<String> _selectedEmploymentTypes = {};
  final List<String> _excludedKeywords = [];
  final List<String> _excludedCompanies = [];
  AppVersionDetails? _appVersionDetails;

  bool _aiMatchingEnabled = true;
  String _matchingStrictness = "balanced";
  int _minMatchScoreCutoff = 35;
  bool _useFeedbackCalibration = true;
  String _preferredSalaryPeriod = "yearly";
  Map<String, double> _fxRates = const {"USD": 1.0, "INR": 85.0, "EUR": 0.92, "GBP": 0.79};
  Map<String, dynamic>? _calibrationSummary;
  bool _isResettingMatches = false;

  bool _anyRole = true;
  bool _anyIndustry = true;
  bool _anyLocation = true;
  bool _anyWorkModel = true;
  bool _anySalary = true;
  bool _hasConfiguredSecret = false;
  bool _obscureSecret = true;

  final List<String> _supportedCurrencies = [
    "USD",
    "INR",
    "EUR",
    "GBP",
    "CAD",
    "SGD",
    "AUD",
    "JPY",
    "AED",
    "CHF",
  ];

  final List<String> _allIndustries = [
    "Fintech",
    "Enterprise SaaS",
    "AI / ML",
    "Healthtech",
    "E-commerce",
    "Cybersecurity",
    "Edtech",
    "Consumer Tech",
    "Cloud / DevOps",
    "Web3 / Crypto",
    "Gaming",
    "Hardware / IoT",
    "Biotech",
    "Media & Entertainment",
    "Logistics & Supply Chain",
    "Aerospace",
  ];

  final List<String> _popularRoleSuggestions = [
    "Backend Engineer",
    "Fullstack SDE",
    "Frontend Engineer",
    "DevOps / SRE",
    "Data Engineer",
    "Machine Learning Engineer",
    "Mobile Engineer (iOS/Android)",
    "Engineering Manager",
    "Product Manager",
    "System Architect",
    "Embedded Systems Engineer",
    "Security Engineer",
    "QA / Automation Engineer",
  ];

  final List<String> _availableLocations = [
    "Global Remote",
    "Remote in my Country",
    "On-site / Hybrid in my Country",
    "North America Remote",
    "Europe Remote",
    "APAC Remote",
  ];
  late Set<String> _selectedLocations;
  String _currency = "USD";
  int _targetResumePages = 1;
  int _targetCoverLetterPages = 1;
  bool _matchThresholdNotificationEnabled = false;
  int _matchThresholdPercentage = 80;
  String _notificationEvaluationMode = "both";
  late TextEditingController _notificationCriteriaController;
  bool _autoSyncProfile = true;
  int _syncIntervalHours = 24;
  String? _lastSyncedAt;

  @override
  void initState() {
    super.initState();
    _selectedLocations = {};
    _selectedIndustries = {};
    _currentTargets = [];
    _roleController = TextEditingController();
    _overleafUrlController = TextEditingController();
    _overleafSecretController = TextEditingController();
    _overleafProjectController = TextEditingController(text: "job_applications");
    _resumeTemplateController = TextEditingController(text: "templates/resume.tex");
    _coverLetterTemplateController = TextEditingController(text: "templates/cover_letter.tex");
    _locationController = TextEditingController();
    _industryController = TextEditingController();
    _salaryInputController = TextEditingController();
    _customMatchingPromptController = TextEditingController();
    _excludedKeywordController = TextEditingController();
    _excludedCompanyController = TextEditingController();
    _notificationCriteriaController = TextEditingController();
    _notificationCriteriaController.addListener(_onCriteriaPromptChanged);
    _baseSalary = 0.0;
    _equityExpectation = "";

    _loadSavedPreferences();
    _loadAppVersionDetails();
  }

  Future<void> _loadAppVersionDetails() async {
    const service = AppVersionService();
    final details = await service.getVersionDetails();
    if (!mounted) return;
    setState(() => _appVersionDetails = details);
  }

  Future<void> _loadSavedPreferences() async {
    final results = await Future.wait([
      ApiService().fetchPreferences(),
      ApiService().fetchCurrencyRates(),
      ApiService().fetchMatchedJobsStats(days: 30),
    ]);
    if (!mounted) return;

    final apiPref = results[0] as Map<String, dynamic>?;
    final fxRates = results[1] as Map<String, double>;
    final stats = results[2] as Map<String, dynamic>?;

    setState(() {
      if (fxRates.isNotEmpty) {
        _fxRates = fxRates;
      }
      if (stats != null && stats["ai_calibration_summary"] is Map) {
        _calibrationSummary = Map<String, dynamic>.from(stats["ai_calibration_summary"] as Map);
      }
    });

    if (apiPref != null) {
      setState(() {
        if (apiPref["currency"] != null && (apiPref["currency"] as String).isNotEmpty) {
          _currency = (apiPref["currency"] as String).toUpperCase();
        }
        if (apiPref["preferred_salary_period"] != null && (apiPref["preferred_salary_period"] as String).isNotEmpty) {
          _preferredSalaryPeriod = apiPref["preferred_salary_period"].toString().toLowerCase();
        }
        _aiMatchingEnabled = apiPref["ai_matching_enabled"] as bool? ?? false;
        _customMatchingPromptController.text = apiPref["custom_matching_prompt"]?.toString() ?? "";
        _matchingStrictness = apiPref["matching_strictness"]?.toString() ?? "balanced";
        _minMatchScoreCutoff = (apiPref["min_match_score_cutoff"] as num?)?.toInt() ?? 35;
        _useFeedbackCalibration = apiPref["use_feedback_calibration"] as bool? ?? true;

        _selectedSeniorities
          ..clear()
          ..addAll((apiPref["target_seniorities"] as List? ?? []).map((e) => e.toString()));
        _selectedEmploymentTypes
          ..clear()
          ..addAll((apiPref["target_employment_types"] as List? ?? []).map((e) => e.toString()));
        _excludedKeywords
          ..clear()
          ..addAll((apiPref["excluded_keywords"] as List? ?? []).map((e) => e.toString()).where((s) => s.trim().isNotEmpty));
        _excludedCompanies
          ..clear()
          ..addAll((apiPref["excluded_companies"] as List? ?? []).map((e) => e.toString()).where((s) => s.trim().isNotEmpty));

        final loadedRoles = (apiPref["target_roles"] as List? ?? [])
            .map((item) => item.toString())
            .where((role) => role != "Any Role" && role != "All Roles")
            .toList();
        _anyRole = loadedRoles.isEmpty;
        _currentTargets
          ..clear()
          ..addAll(loadedRoles);

        final loadedIndustries = (apiPref["target_industries"] as List? ?? [])
            .map((item) => item.toString())
            .where((industry) => industry != "Any Industry")
            .toList();
        _anyIndustry = loadedIndustries.isEmpty;
        _selectedIndustries
          ..clear()
          ..addAll(loadedIndustries);

        final loadedLocations = (apiPref["target_locations"] as List? ?? [])
            .map((item) => item.toString())
            .toList();
        if (loadedLocations.isEmpty || loadedLocations.contains("Any Location")) {
          _anyLocation = true;
          _selectedLocations.clear();
        } else {
          _anyLocation = false;
          _selectedLocations
            ..clear()
            ..addAll(loadedLocations);
        }

        final num? val = apiPref["min_salary"] as num?;
        if (val != null && val > 0) {
          _anySalary = false;
          _baseSalary = val.toDouble();
          _salaryInputController.text = val.toInt().toString();
        } else {
          _anySalary = true;
          _baseSalary = 0.0;
          _salaryInputController.clear();
        }

        final loadedWorkModels = (apiPref["work_models"] as List? ?? [])
            .map((item) => item.toString())
            .toList();
        if (loadedWorkModels.isEmpty || loadedWorkModels.contains("any")) {
          _anyWorkModel = true;
          _selectedWorkModels.clear();
        } else {
          _anyWorkModel = false;
          _selectedWorkModels
            ..clear()
            ..addAll(loadedWorkModels);
        }

        if (apiPref["target_resume_pages"] != null) {
          _targetResumePages = (apiPref["target_resume_pages"] as num).toInt().clamp(1, 4);
        }
        if (apiPref["target_cover_letter_pages"] != null) {
          _targetCoverLetterPages = (apiPref["target_cover_letter_pages"] as num).toInt().clamp(1, 4);
        }
        if (apiPref["match_threshold_notification_enabled"] != null) {
          _matchThresholdNotificationEnabled = apiPref["match_threshold_notification_enabled"] == true;
        }
        if (apiPref["match_threshold_percentage"] != null && (apiPref["match_threshold_percentage"] as num) > 0) {
          _matchThresholdPercentage = (apiPref["match_threshold_percentage"] as num).toInt().clamp(50, 100);
        }
        if (apiPref["notification_prompt_criteria"] != null) {
          _notificationCriteriaController.text = apiPref["notification_prompt_criteria"].toString();
        }
        if (apiPref["notification_evaluation_mode"] != null && (apiPref["notification_evaluation_mode"] as String).isNotEmpty) {
          _notificationEvaluationMode = apiPref["notification_evaluation_mode"].toString();
        }
      });
    }

    final overleaf = await ApiService().fetchOverleafConfig();
    if (overleaf != null && mounted) {
      final Map<String, dynamic> config = (overleaf["data"] is Map<String, dynamic>)
          ? Map<String, dynamic>.from(overleaf["data"] as Map)
          : overleaf;
      setState(() {
        _overleafUrlController.text = config["deployment_url"] ?? "";
        _overleafProjectController.text = config["project_name"] ?? "job_applications";
        if (config["resume_template_path"] != null && (config["resume_template_path"] as String).isNotEmpty) {
          _resumeTemplateController.text = config["resume_template_path"] as String;
        }
        if (config["cover_letter_template_path"] != null && (config["cover_letter_template_path"] as String).isNotEmpty) {
          _coverLetterTemplateController.text = config["cover_letter_template_path"] as String;
        }
        _hasConfiguredSecret = config["has_secret"] == true;
        if (config["mcp_secret"] != null && (config["mcp_secret"] as String).isNotEmpty) {
          _overleafSecretController.text = config["mcp_secret"] as String;
        }
        _autoSyncProfile = config["auto_sync_profile"] as bool? ?? true;
        _syncIntervalHours = (config["sync_interval_hours"] as num?)?.toInt() ?? 24;
        _lastSyncedAt = config["last_synced_at"] as String?;
      });
    }
  }

  void _onCriteriaPromptChanged() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    _roleController.dispose();
    _overleafUrlController.dispose();
    _overleafSecretController.dispose();
    _overleafProjectController.dispose();
    _resumeTemplateController.dispose();
    _coverLetterTemplateController.dispose();
    _locationController.dispose();
    _industryController.dispose();
    _salaryInputController.dispose();
    _customMatchingPromptController.dispose();
    _excludedKeywordController.dispose();
    _excludedCompanyController.dispose();
    _notificationCriteriaController.removeListener(_onCriteriaPromptChanged);
    _notificationCriteriaController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 4,
      child: Scaffold(
        appBar: _buildAppBar(),
        body: Column(
          children: [
            Container(
              color: AppColors.surface,
              child: const TabBar(
                isScrollable: true,
                tabAlignment: TabAlignment.start,
                labelColor: AppColors.primary,
                unselectedLabelColor: AppColors.onSurfaceVariant,
                indicatorColor: AppColors.primary,
                tabs: [
                  Tab(icon: Icon(Icons.auto_awesome, size: 18), text: "AI & Prompt"),
                  Tab(icon: Icon(Icons.work_outline, size: 18), text: "Roles & Locations"),
                  Tab(icon: Icon(Icons.payments_outlined, size: 18), text: "Comp & Alerts"),
                  Tab(icon: Icon(Icons.description_outlined, size: 18), text: "Overleaf & App"),
                ],
              ),
            ),
            const Divider(height: 1, color: AppColors.outlineVariant),
            Expanded(
              child: TabBarView(
                children: [
                  SingleChildScrollView(
                    padding: const EdgeInsets.symmetric(horizontal: 20.0, vertical: 20.0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        _buildHeader(),
                        const SizedBox(height: 16),
                        _buildProfileEditBanner(),
                        const SizedBox(height: 20),
                        _buildAIMatchingOverviewCard(),
                        const SizedBox(height: 20),
                        _buildCustomMatchingPromptCard(),
                        const SizedBox(height: 20),
                        _buildStrictnessAndCalibrationCard(),
                        const SizedBox(height: 20),
                        _buildDealbreakersCard(),
                        const SizedBox(height: 24),
                      ],
                    ),
                  ),
                  SingleChildScrollView(
                    padding: const EdgeInsets.symmetric(horizontal: 20.0, vertical: 20.0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        _buildDesiredRoles(),
                        const SizedBox(height: 20),
                        _buildSeniorityAndEmploymentCard(),
                        const SizedBox(height: 20),
                        _buildTargetIndustries(),
                        const SizedBox(height: 20),
                        _buildTargetLocations(),
                        const SizedBox(height: 20),
                        _buildWorkModels(),
                        const SizedBox(height: 24),
                      ],
                    ),
                  ),
                  SingleChildScrollView(
                    padding: const EdgeInsets.symmetric(horizontal: 20.0, vertical: 20.0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        _buildCompensationTarget(),
                        const SizedBox(height: 20),
                        _buildMatchNotificationCard(),
                        const SizedBox(height: 24),
                      ],
                    ),
                  ),
                  SingleChildScrollView(
                    padding: const EdgeInsets.symmetric(horizontal: 20.0, vertical: 20.0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        _buildOverleafCard(),
                        const SizedBox(height: 20),
                        _buildPageBudgetCard(),
                        const SizedBox(height: 20),
                        _buildAppVersionCard(),
                        const SizedBox(height: 20),
                        _buildVersionFooter(),
                        const SizedBox(height: 24),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            Container(
              padding: const EdgeInsets.fromLTRB(20, 12, 20, 16),
              decoration: BoxDecoration(
                color: AppColors.surface,
                border: Border(
                  top: BorderSide(color: AppColors.outlineVariant.withValues(alpha: 0.4)),
                ),
              ),
              child: _buildSaveButton(),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildProfileEditBanner() {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.5)),
      ),
      child: Row(
        children: [
          const Icon(Icons.person_outline, size: 20, color: AppColors.primary),
          const SizedBox(width: 12),
          const Expanded(
            child: Text(
              "Looking to update your contact links, bio, skills, or projects?",
              style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
            ),
          ),
          TextButton(
            onPressed: () {
              Navigator.of(context).push(
                MaterialPageRoute(builder: (_) => const EditProfileScreen()),
              );
            },
            child: const Text("Edit Profile"),
          ),
        ],
      ),
    );
  }

  Widget _buildTargetLocations() {
    return _buildSectionCard(
      icon: Icons.location_on,
      title: "Target Locations",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Text(
                "ANY LOCATION / NO PREFERENCE",
                style: TextStyle(
                  fontFamily: "Geist",
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                  color: AppColors.onSurfaceVariant,
                ),
              ),
              Switch(
                value: _anyLocation,
                onChanged: (val) {
                  setState(() {
                    _anyLocation = val;
                  });
                },
              ),
            ],
          ),
          if (!_anyLocation) ...[
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: ({..._availableLocations, ..._selectedLocations}).map((loc) {
                final isSelected = _selectedLocations.contains(loc);
                return FilterChip(
                  label: Text(loc),
                  selected: isSelected,
                  selectedColor: AppColors.primary.withValues(alpha: 0.15),
                  checkmarkColor: AppColors.primary,
                  onSelected: (val) {
                    setState(() {
                      if (val) {
                        _selectedLocations.add(loc);
                      } else {
                        _selectedLocations.remove(loc);
                      }
                    });
                  },
                );
              }).toList(),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _locationController,
              decoration: InputDecoration(
                hintText: "Add custom city, country, or timezone (e.g. Berlin, Germany / Remote UTC+1)",
                border: const OutlineInputBorder(),
                isDense: true,
                suffixIcon: IconButton(
                  icon: const Icon(Icons.add_circle, color: AppColors.primary),
                  onPressed: () {
                    final custom = _locationController.text.trim();
                    if (custom.isNotEmpty) {
                      setState(() {
                        _selectedLocations.add(custom);
                        _locationController.clear();
                      });
                    }
                  },
                ),
              ),
              onSubmitted: (val) {
                final custom = val.trim();
                if (custom.isNotEmpty) {
                  setState(() {
                    _selectedLocations.add(custom);
                    _locationController.clear();
                  });
                }
              },
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildWorkModels() {
    final models = [
      {"key": "remote", "label": "Remote"},
      {"key": "hybrid", "label": "Hybrid"},
      {"key": "onsite", "label": "On-site"},
    ];

    return _buildSectionCard(
      icon: Icons.business,
      title: "Work Models",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Text(
                "ANY WORK MODEL / NO PREFERENCE",
                style: TextStyle(
                  fontFamily: "Geist",
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                  color: AppColors.onSurfaceVariant,
                ),
              ),
              Switch(
                value: _anyWorkModel,
                onChanged: (val) {
                  setState(() {
                    _anyWorkModel = val;
                  });
                },
              ),
            ],
          ),
          if (!_anyWorkModel) ...[
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              children: models.map((m) {
                final isSelected = _selectedWorkModels.contains(m["key"]);
                return FilterChip(
                  label: Text(m["label"]!),
                  selected: isSelected,
                  selectedColor: AppColors.primary.withValues(alpha: 0.15),
                  checkmarkColor: AppColors.primary,
                  onSelected: (val) {
                    setState(() {
                      if (val) {
                        _selectedWorkModels.add(m["key"]!);
                      } else {
                        _selectedWorkModels.remove(m["key"]!);
                      }
                    });
                  },
                );
              }).toList(),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildOverleafCard() {
    return _buildSectionCard(
      icon: Icons.description,
      title: "Open-Overleaf TeX Sync & Format Guidance",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text(
            "Self-hosted Open-Overleaf server for automated LaTeX resume & cover letter compilation.",
            style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
          ),
          const SizedBox(height: 16),
          TextField(
            controller: _overleafUrlController,
            decoration: const InputDecoration(
              labelText: "Open-Overleaf Server URL",
              hintText: "e.g. https://overleaf.example.com",
              border: OutlineInputBorder(),
              helperText: "Base URL of your running Open-Overleaf instance or MCP endpoint",
            ),
          ),
          const SizedBox(height: 14),
          TextField(
            controller: _overleafSecretController,
            obscureText: _obscureSecret,
            decoration: InputDecoration(
              labelText: _hasConfiguredSecret ? "MCP Secret / Access Token" : "MCP Secret / Access Token (Required)",
              hintText: _hasConfiguredSecret ? "•••••••••••••••• (Configured & Encrypted)" : "e.g. OVERLEAF_MCP_SECRET or OVERLEAF_MCP_TOKEN",
              border: const OutlineInputBorder(),
              helperText: _hasConfiguredSecret
                  ? "Access token is securely encrypted (AES-256-GCM). Enter a new value to update."
                  : "Required for private authentication. Encrypted with AES-256 at rest.",
              suffixIcon: IconButton(
                icon: Icon(_obscureSecret ? Icons.visibility_off : Icons.visibility),
                onPressed: () => setState(() => _obscureSecret = !_obscureSecret),
              ),
            ),
          ),
          const SizedBox(height: 14),
          TextField(
            controller: _overleafProjectController,
            decoration: const InputDecoration(
              labelText: "Project / Workspace Name",
              hintText: "job_applications",
              border: OutlineInputBorder(),
              helperText: "Top-level folder or workspace in Open-Overleaf (defaults to job_applications)",
            ),
          ),
          const SizedBox(height: 20),
          const Divider(),
          const SizedBox(height: 12),
          Row(
            children: const [
              Icon(Icons.palette_outlined, size: 18, color: AppColors.primary),
              SizedBox(width: 8),
              Text(
                "Baseline Format & Style Guidance",
                style: TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
              ),
            ],
          ),
          const SizedBox(height: 6),
          const Text(
            "The AI uses these LaTeX templates as visual & structural blueprints (fonts, margins, macro structures) when tailoring for each job.",
            style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
          ),
          const SizedBox(height: 14),
          TextField(
            controller: _resumeTemplateController,
            decoration: const InputDecoration(
              labelText: "Resume Baseline Template Path",
              hintText: "templates/resume.tex",
              border: OutlineInputBorder(),
              helperText: "Path to baseline resume .tex inside your Overleaf project",
            ),
          ),
          const SizedBox(height: 14),
          TextField(
            controller: _coverLetterTemplateController,
            decoration: const InputDecoration(
              labelText: "Cover Letter Baseline Template Path",
              hintText: "templates/cover_letter.tex",
              border: OutlineInputBorder(),
              helperText: "Path to baseline cover letter .tex inside your Overleaf project",
            ),
          ),
          const SizedBox(height: 14),
          Row(
            children: [
              Expanded(
                child: OutlinedButton.icon(
                  icon: const Icon(Icons.open_in_browser, size: 16),
                  label: const Text("Edit in Overleaf"),
                  onPressed: () async {
                    final rawUrl = _overleafUrlController.text.trim();
                    if (rawUrl.isEmpty) {
                      ScaffoldMessenger.of(context).showSnackBar(
                        const SnackBar(content: Text("Please configure your Open-Overleaf URL first")),
                      );
                      return;
                    }
                    final project = _overleafProjectController.text.trim().isEmpty ? "job_applications" : _overleafProjectController.text.trim();
                    final uri = Uri.parse("${rawUrl.replaceAll(RegExp(r"/+$"), "")}/?project=$project");
                    if (await canLaunchUrl(uri)) {
                      await launchUrl(uri, mode: LaunchMode.externalApplication);
                    } else {
                      if (!mounted) return;
                      ScaffoldMessenger.of(context).showSnackBar(
                        SnackBar(content: Text("Could not launch: $uri")),
                      );
                    }
                  },
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: OutlinedButton.icon(
                  icon: const Icon(Icons.refresh, size: 16),
                  label: const Text("Reset Defaults"),
                  onPressed: () async {
                    final ok = await ApiService().seedDefaultTemplates();
                    if (!mounted) return;
                    ScaffoldMessenger.of(context).showSnackBar(
                      SnackBar(
                        content: Text(
                          ok
                              ? "Default resume and cover letter formats restored in Open-Overleaf!"
                              : "Failed to restore default formats. Check server connection.",
                        ),
                      ),
                    );
                  },
                ),
              ),
            ],
          ),
          const Divider(height: 24, color: AppColors.outlineVariant),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      "Auto-Sync Profile to Overleaf",
                      style: TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                        color: AppColors.primary,
                      ),
                    ),
                    SizedBox(height: 2),
                    Text(
                      "Automatically synchronizes candidate profile files (JSON, Markdown, LaTeX vars) on profile updates and periodically.",
                      style: TextStyle(
                        fontSize: 12,
                        color: AppColors.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              Switch(
                value: _autoSyncProfile,
                onChanged: (val) => setState(() => _autoSyncProfile = val),
              ),
            ],
          ),
          if (_autoSyncProfile) ...[
            const SizedBox(height: 8),
            DropdownButtonFormField<int>(
              initialValue: _syncIntervalHours,
              decoration: const InputDecoration(
                labelText: "Periodic Auto-Sync Frequency",
                border: OutlineInputBorder(),
                helperText: "Frequency to automatically refresh profile files in Overleaf in background",
              ),
              items: const [
                DropdownMenuItem(value: 6, child: Text("Every 6 hours")),
                DropdownMenuItem(value: 12, child: Text("Every 12 hours")),
                DropdownMenuItem(value: 24, child: Text("Daily (Every 24 hours)")),
                DropdownMenuItem(value: 48, child: Text("Every 2 days (48 hours)")),
                DropdownMenuItem(value: 168, child: Text("Weekly (Every 7 days)")),
              ],
              onChanged: (val) {
                if (val != null) setState(() => _syncIntervalHours = val);
              },
            ),
          ],
          if (_lastSyncedAt != null && _lastSyncedAt!.isNotEmpty) ...[
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: AppColors.surfaceContainerHigh,
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: AppColors.outlineVariant),
              ),
              child: Row(
                children: [
                  const Icon(Icons.check_circle_outline, size: 16, color: AppColors.successGreen),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      "Last Synced: ${_lastSyncedAt!}",
                      style: const TextStyle(
                        fontSize: 12,
                        color: AppColors.onSurfaceVariant,
                        fontWeight: FontWeight.w500,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ],
          const SizedBox(height: 12),
          SizedBox(
            width: double.infinity,
            child: OutlinedButton.icon(
              icon: const Icon(Icons.cloud_sync_outlined, size: 18),
              label: const Text("Sync Candidate Profile Files to Overleaf"),
              onPressed: () async {
                final result = await ApiService().syncProfileToOverleaf();
                if (!mounted) return;
                if (result != null && result["ok"] == true) {
                  setState(() {
                    _lastSyncedAt = DateTime.now().toUtc().toIso8601String();
                  });
                  ScaffoldMessenger.of(context).showSnackBar(
                    const SnackBar(
                      content: Text("Candidate profile files (profile.json, PROFILE.md, profile_vars.tex) synced to Open-Overleaf!"),
                      backgroundColor: AppColors.successGreen,
                    ),
                  );
                } else {
                  ScaffoldMessenger.of(context).showSnackBar(
                    SnackBar(
                      content: Text(result?["error"]?.toString() ?? "Failed to sync profile. Check Open-Overleaf connection."),
                      backgroundColor: AppColors.error,
                    ),
                  );
                }
              },
            ),
          ),
          const SizedBox(height: 16),
          SizedBox(
            width: double.infinity,
            child: ElevatedButton.icon(
              icon: const Icon(Icons.save, size: 18),
              label: const Text("Save Overleaf & Format Settings"),
              onPressed: () async {
                final url = _overleafUrlController.text.trim();
                final secret = _overleafSecretController.text.trim();
                final project = _overleafProjectController.text.trim();
                final resumeTemplate = _resumeTemplateController.text.trim();
                final coverLetterTemplate = _coverLetterTemplateController.text.trim();

                if (url.isEmpty) {
                  ScaffoldMessenger.of(context).showSnackBar(
                    const SnackBar(content: Text("Please enter your Open-Overleaf Server URL")),
                  );
                  return;
                }

                if (!_hasConfiguredSecret && secret.isEmpty) {
                  ScaffoldMessenger.of(context).showSnackBar(
                    const SnackBar(content: Text("Please provide your MCP Secret / Access Token to secure your Open-Overleaf connection")),
                  );
                  return;
                }

                final ok = await ApiService().saveOverleafConfig(
                  deploymentUrl: url,
                  mcpSecret: secret.isNotEmpty ? secret : null,
                  projectName: project.isNotEmpty ? project : "job_applications",
                  resumeTemplatePath: resumeTemplate.isNotEmpty ? resumeTemplate : "templates/resume.tex",
                  coverLetterTemplatePath: coverLetterTemplate.isNotEmpty ? coverLetterTemplate : "templates/cover_letter.tex",
                  autoSyncProfile: _autoSyncProfile,
                  syncIntervalHours: _syncIntervalHours,
                );

                if (!mounted) return;
                if (ok && secret.isNotEmpty) {
                  setState(() {
                    _hasConfiguredSecret = true;
                    _overleafSecretController.text = secret;
                  });
                }
                if (ok) {
                  unawaited(ApiService().syncProfileToOverleaf());
                }
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text(
                      ok
                          ? "Open-Overleaf configuration saved and profile synced successfully!"
                          : "Failed to save Open-Overleaf configuration",
                    ),
                  ),
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildPageBudgetCard() {
    return _buildSectionCard(
      icon: Icons.auto_stories,
      title: "Target Page Limits",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text(
            "Configure strict page budgets. The AI tailoring engine applies multi-pass tightening loops to fit your content cleanly across the full page without leaving empty white space.",
            style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
          ),
          const SizedBox(height: 16),
          const Text(
            "Resume Target Length",
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: AppColors.primary),
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [1, 2, 3, 4].map((page) {
              final isSelected = _targetResumePages == page;
              return ChoiceChip(
                label: Text("$page ${page == 1 ? "Page" : "Pages"}"),
                selected: isSelected,
                selectedColor: AppColors.primary.withValues(alpha: 0.15),
                checkmarkColor: AppColors.primary,
                onSelected: (selected) {
                  if (selected) setState(() => _targetResumePages = page);
                },
              );
            }).toList(),
          ),
          const SizedBox(height: 16),
          const Text(
            "Cover Letter Target Length",
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: AppColors.primary),
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [1, 2, 3, 4].map((page) {
              final isSelected = _targetCoverLetterPages == page;
              return ChoiceChip(
                label: Text("$page ${page == 1 ? "Page" : "Pages"}"),
                selected: isSelected,
                selectedColor: AppColors.primary.withValues(alpha: 0.15),
                checkmarkColor: AppColors.primary,
                onSelected: (selected) {
                  if (selected) setState(() => _targetCoverLetterPages = page);
                },
              );
            }).toList(),
          ),
        ],
      ),
    );
  }

  Widget _buildAppVersionCard() {
    final versionText = _appVersionDetails?.compactVersion ?? "v1.0.0+1";
    final platformText = _appVersionDetails?.platformName ?? (kIsWeb ? "Web" : "Mobile");
    final buildText = _appVersionDetails != null ? "Build ${_appVersionDetails!.buildNumber}" : "Build 1";

    return _buildSectionCard(
      icon: Icons.info_outline,
      title: "App Version & Environment",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text(
            "Current client build specifications and deployment platform runtime.",
            style: TextStyle(fontSize: 13, color: AppColors.onSurfaceVariant),
          ),
          const SizedBox(height: 16),
          _buildVersionRow(
            icon: Icons.info_outline,
            label: "Version",
            value: versionText,
          ),
          const Divider(height: 20, color: AppColors.surfaceContainerHigh),
          _buildVersionRow(
            icon: kIsWeb ? Icons.language : Icons.devices,
            label: "Platform",
            value: platformText,
          ),
          const Divider(height: 20, color: AppColors.surfaceContainerHigh),
          _buildVersionRow(
            icon: Icons.tag,
            label: "Build Number",
            value: buildText,
          ),
        ],
      ),
    );
  }

  Widget _buildVersionRow({
    required IconData icon,
    required String label,
    required String value,
  }) {
    return Row(
      mainAxisAlignment: MainAxisAlignment.spaceBetween,
      children: [
        Row(
          children: [
            Icon(icon, color: AppColors.secondary, size: 20),
            const SizedBox(width: 8),
            Text(
              label,
              style: const TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w500,
                color: AppColors.onSurface,
              ),
            ),
          ],
        ),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
          decoration: BoxDecoration(
            color: AppColors.surfaceContainerHigh,
            borderRadius: BorderRadius.circular(6),
          ),
          child: Text(
            value,
            style: const TextStyle(
              fontSize: 12,
              fontWeight: FontWeight.w600,
              color: AppColors.onSurface,
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildVersionFooter() {
    final displayText = _appVersionDetails?.displayVersion ?? "v1.0.0 • ${kIsWeb ? "Web" : "Mobile"}";
    return Center(
      child: Text(
        "Job Cruiser $displayText",
        style: const TextStyle(
          fontSize: 12,
          fontWeight: FontWeight.w500,
          color: AppColors.outline,
        ),
      ),
    );
  }

  PreferredSizeWidget _buildAppBar() {
    return AppBar(
      backgroundColor: AppColors.surface,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      centerTitle: true,
      leading: IconButton(
        icon: const Icon(Icons.arrow_back, color: AppColors.onSurfaceVariant),
        onPressed: () => Navigator.maybePop(context),
        splashRadius: 24,
      ),
      title: const Text(
        "Preferences",
        style: TextStyle(
          color: AppColors.onSurface,
          fontSize: 20,
          fontWeight: FontWeight.bold,
          letterSpacing: -0.01,
        ),
      ),
      actions: [
        IconButton(
          icon: const Icon(Icons.logout, color: AppColors.error),
          tooltip: "Sign Out",
          onPressed: () async {
            await ApiService().clearToken();
            if (!mounted) return;
            Navigator.pushAndRemoveUntil(
              context,
              MaterialPageRoute(builder: (_) => const AuthScreen()),
              (route) => false,
            );
          },
        ),
      ],
      bottom: PreferredSize(
        preferredSize: const Size.fromHeight(1),
        child: Container(
          color: AppColors.outlineVariant.withValues(alpha: 0.5),
          height: 1,
        ),
      ),
    );
  }

  Widget _buildHeader() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const Text(
          "Job Search Preferences",
          style: TextStyle(
            fontSize: 28,
            fontWeight: FontWeight.bold,
            letterSpacing: -0.02,
            color: AppColors.primary,
            height: 1.2,
          ),
        ),
        const SizedBox(height: 4),
        const Text(
          "Fine-tune your criteria to receive higher-compatibility role matches and configure document tailoring settings.",
          style: TextStyle(
            fontSize: 14,
            color: AppColors.onSurfaceVariant,
            height: 1.4,
          ),
        ),
      ],
    );
  }

  Widget _buildTargetIndustries() {
    return _buildSectionCard(
      icon: Icons.domain,
      title: "Target Industries",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Text(
                "ANY INDUSTRY / ALL INDUSTRIES",
                style: TextStyle(
                  fontFamily: "Geist",
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                  color: AppColors.onSurfaceVariant,
                ),
              ),
              Switch(
                value: _anyIndustry,
                onChanged: (val) {
                  setState(() {
                    _anyIndustry = val;
                  });
                },
              ),
            ],
          ),
          if (!_anyIndustry) ...[
            const SizedBox(height: 12),
            const Text(
              "Select priority sectors or add custom industries below.",
              style: TextStyle(
                fontSize: 14,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 16),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: ({..._allIndustries, ..._selectedIndustries}).map((industry) {
                final isSelected = _selectedIndustries.contains(industry);
                return GestureDetector(
                  onTap: () {
                    setState(() {
                      if (isSelected) {
                        _selectedIndustries.remove(industry);
                      } else {
                        _selectedIndustries.add(industry);
                      }
                    });
                  },
                  child: AnimatedContainer(
                    duration: const Duration(milliseconds: 200),
                    padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
                    decoration: BoxDecoration(
                      color: isSelected ? AppColors.slate900 : AppColors.surface,
                      border: Border.all(
                        color: isSelected ? AppColors.slate900 : AppColors.outlineVariant,
                      ),
                      borderRadius: BorderRadius.circular(999),
                    ),
                    child: Text(
                      industry,
                      style: TextStyle(
                        fontSize: 14,
                        color: isSelected ? Colors.white : AppColors.secondary,
                        fontWeight: FontWeight.w400,
                      ),
                    ),
                  ),
                );
              }).toList(),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _industryController,
              decoration: InputDecoration(
                hintText: "Add custom industry (e.g. Robotics, Developer Tools, Climate Tech)",
                border: const OutlineInputBorder(),
                isDense: true,
                suffixIcon: IconButton(
                  icon: const Icon(Icons.add_circle, color: AppColors.primary),
                  onPressed: () {
                    final custom = _industryController.text.trim();
                    if (custom.isNotEmpty) {
                      setState(() {
                        _selectedIndustries.add(custom);
                        _industryController.clear();
                      });
                    }
                  },
                ),
              ),
              onSubmitted: (val) {
                final custom = val.trim();
                if (custom.isNotEmpty) {
                  setState(() {
                    _selectedIndustries.add(custom);
                    _industryController.clear();
                  });
                }
              },
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildDesiredRoles() {
    return _buildSectionCard(
      icon: Icons.work,
      title: "Desired Roles",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Text(
                "ANY ROLE / ALL ROLES",
                style: TextStyle(
                  fontFamily: "Geist",
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                  color: AppColors.onSurfaceVariant,
                ),
              ),
              Switch(
                value: _anyRole,
                onChanged: (val) {
                  setState(() {
                    _anyRole = val;
                  });
                },
              ),
            ],
          ),
          if (!_anyRole) ...[
            const SizedBox(height: 12),
            const Text(
              "QUICK ADD POPULAR ROLES",
              style: TextStyle(
                fontFamily: "Geist",
                fontSize: 12,
                fontWeight: FontWeight.w500,
                letterSpacing: 0.5,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              runSpacing: 6,
              children: _popularRoleSuggestions.map((role) {
                final isSelected = _currentTargets.contains(role);
                return FilterChip(
                  label: Text(role, style: const TextStyle(fontSize: 12)),
                  selected: isSelected,
                  onSelected: (val) {
                    setState(() {
                      if (val) {
                        if (!_currentTargets.contains(role)) {
                          _currentTargets.add(role);
                        }
                      } else {
                        _currentTargets.remove(role);
                      }
                    });
                  },
                );
              }).toList(),
            ),
            const SizedBox(height: 16),
            const Text(
              "ADD CUSTOM ROLE",
              style: TextStyle(
                fontFamily: "Geist",
                fontSize: 12,
                fontWeight: FontWeight.w500,
                letterSpacing: 0.5,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            Container(
              decoration: BoxDecoration(
                color: AppColors.surface,
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.5)),
              ),
              child: TextField(
                controller: _roleController,
                decoration: InputDecoration(
                  hintText: "e.g. Distributed Systems Engineer",
                  hintStyle: const TextStyle(
                    color: AppColors.outline,
                    fontSize: 14,
                  ),
                  contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
                  border: InputBorder.none,
                  suffixIcon: IconButton(
                    icon: const Icon(Icons.add_circle, color: AppColors.primary),
                    onPressed: () {
                      final text = _roleController.text.trim();
                      if (text.isNotEmpty && !_currentTargets.contains(text)) {
                        setState(() {
                          _currentTargets.add(text);
                          _roleController.clear();
                        });
                      }
                    },
                  ),
                ),
                onSubmitted: (value) {
                  final text = value.trim();
                  if (text.isNotEmpty && !_currentTargets.contains(text)) {
                    setState(() {
                      _currentTargets.add(text);
                      _roleController.clear();
                    });
                  }
                },
              ),
            ),
            if (_currentTargets.isNotEmpty) ...[
              const SizedBox(height: 16),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: _currentTargets.map((role) {
                  return Chip(
                    label: Text(role),
                    deleteIcon: const Icon(Icons.close, size: 16),
                    onDeleted: () {
                      setState(() {
                        _currentTargets.remove(role);
                      });
                    },
                    backgroundColor: AppColors.surfaceContainer,
                    side: const BorderSide(color: AppColors.outlineVariant),
                  );
                }).toList(),
              ),
            ],
          ],
        ],
      ),
    );
  }

  double _computeUSDAnnualEquivalent() {
    final parsed = double.tryParse(_salaryInputController.text.trim()) ?? _baseSalary;
    if (parsed <= 0) return 0;
    double annualLocal = parsed;
    if (_preferredSalaryPeriod == "monthly" || _preferredSalaryPeriod == "stipend") {
      annualLocal = parsed * 12;
    } else if (_preferredSalaryPeriod == "hourly") {
      annualLocal = parsed * 2080;
    }
    final rate = _fxRates[_currency.toUpperCase()] ?? 1.0;
    if (rate <= 0) return annualLocal;
    return annualLocal / rate;
  }

  Widget _buildCompensationTarget() {
    final usdEq = _computeUSDAnnualEquivalent();
    final currentCurrencies = _supportedCurrencies.contains(_currency)
        ? _supportedCurrencies
        : [_currency, ..._supportedCurrencies];

    return _buildSectionCard(
      icon: Icons.attach_money,
      title: "Compensation & Live Currency Floor",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Text(
                "ANY SALARY / NO MINIMUM",
                style: TextStyle(
                  fontFamily: "Geist",
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                  color: AppColors.onSurfaceVariant,
                ),
              ),
              Switch(
                value: _anySalary,
                onChanged: (val) {
                  setState(() {
                    _anySalary = val;
                    if (val) {
                      _baseSalary = 0.0;
                      _salaryInputController.clear();
                    }
                  });
                },
              ),
            ],
          ),
          if (!_anySalary) ...[
            const SizedBox(height: 14),
            Row(
              children: [
                Expanded(
                  child: DropdownButtonFormField<String>(
                    initialValue: _currency,
                    decoration: const InputDecoration(
                      labelText: "Currency",
                      border: OutlineInputBorder(),
                      isDense: true,
                    ),
                    items: currentCurrencies
                        .map((code) => DropdownMenuItem(value: code, child: Text(code)))
                        .toList(),
                    onChanged: (val) {
                      if (val != null) setState(() => _currency = val);
                    },
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: DropdownButtonFormField<String>(
                    initialValue: _preferredSalaryPeriod,
                    decoration: const InputDecoration(
                      labelText: "Pay Period",
                      border: OutlineInputBorder(),
                      isDense: true,
                    ),
                    items: const [
                      DropdownMenuItem(value: "yearly", child: Text("Yearly / CTC")),
                      DropdownMenuItem(value: "monthly", child: Text("Monthly")),
                      DropdownMenuItem(value: "hourly", child: Text("Hourly")),
                      DropdownMenuItem(value: "stipend", child: Text("Stipend (Monthly)")),
                    ],
                    onChanged: (val) {
                      if (val != null) setState(() => _preferredSalaryPeriod = val);
                    },
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            TextField(
              controller: _salaryInputController,
              keyboardType: TextInputType.number,
              decoration: InputDecoration(
                labelText: "Minimum Amount ($_currency per $_preferredSalaryPeriod)",
                hintText: _currency == "INR" ? "e.g. 1500000 (for 15 LPA)" : "e.g. 80000",
                border: const OutlineInputBorder(),
                isDense: true,
              ),
              onChanged: (val) {
                setState(() {
                  _baseSalary = double.tryParse(val.trim()) ?? 0.0;
                });
              },
            ),
            if (usdEq > 0) ...[
              const SizedBox(height: 8),
              Text(
                "AI FX Reference: ≈ \$${usdEq.round()} USD/year (1 USD = ${(_fxRates[_currency] ?? 1.0).toStringAsFixed(2)} $_currency)",
                style: const TextStyle(fontSize: 12, color: AppColors.primary, fontWeight: FontWeight.w600),
              ),
            ],
          ],
          const SizedBox(height: 24),
          const Text(
            "EQUITY EXPECTATION",
            style: TextStyle(
              fontFamily: "Geist",
              fontSize: 12,
              fontWeight: FontWeight.w500,
              letterSpacing: 0.5,
              color: AppColors.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              _buildEquityOption("Standard"),
              const SizedBox(width: 8),
              _buildEquityOption("Meaningful"),
              const SizedBox(width: 8),
              _buildEquityOption("Founder Level"),
            ],
          ),
        ],
      ),
    );
  }

  Widget _buildAIMatchingOverviewCard() {
    return _buildSectionCard(
      icon: Icons.smart_toy_outlined,
      title: "AI Matching Engine",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text("Enable Automatic AI Job Matching", style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600)),
            subtitle: const Text(
              "Automatically evaluates new incoming jobs against your profile, custom matching prompt, and currency-converted targets.",
              style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
            ),
            value: _aiMatchingEnabled,
            onChanged: (val) => setState(() => _aiMatchingEnabled = val),
          ),
          const SizedBox(height: 8),
          Container(
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: AppColors.surfaceContainerLow,
              borderRadius: BorderRadius.circular(8),
            ),
            child: Row(
              children: [
                const Icon(Icons.schedule, size: 16, color: AppColors.primary),
                const SizedBox(width: 8),
                const Expanded(
                  child: Text(
                    "Updated prompts & rules automatically apply from your next incoming jobs onwards without wiping existing matches.",
                    style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
                  ),
                ),
                TextButton(
                  onPressed: _isResettingMatches
                      ? null
                      : () async {
                          setState(() => _isResettingMatches = true);
                          final ok = await ApiService().resetUserMatches();
                          if (!mounted) return;
                          setState(() => _isResettingMatches = false);
                          ScaffoldMessenger.of(context).showSnackBar(
                            SnackBar(
                              content: Text(ok
                                  ? "Queued full background re-evaluation with updated settings."
                                  : "Could not trigger re-evaluation."),
                            ),
                          );
                        },
                  child: Text(_isResettingMatches ? "Queuing..." : "Re-score Past"),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildCustomMatchingPromptCard() {
    final presets = [
      "Prioritize distributed systems & backend roles in Go/Rust; score CMS/WordPress agencies low.",
      "Boost product startups; prefer roles with ownership and modern cloud-native stacks.",
      "Treat 0-1 YoE / fresher roles favorably based on project depth without penalizing tenure.",
      "Require explicit visa sponsorship or unrestricted global remote.",
    ];
    return _buildSectionCard(
      icon: Icons.psychology_outlined,
      title: "Custom AI Matching Prompt",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text(
            "Direct instructions sent to the AI scorer when ranking & reasoning about incoming jobs (separate from notification alerts).",
            style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _customMatchingPromptController,
            minLines: 4,
            maxLines: 8,
            decoration: InputDecoration(
              hintText: "e.g. Prioritize Go/Distributed Systems & AI Infra roles. Penalize agency/consultancy roles or pure frontend UI work...",
              filled: true,
              fillColor: AppColors.surfaceContainerLow,
              border: OutlineInputBorder(borderRadius: BorderRadius.circular(8)),
              suffixIcon: _customMatchingPromptController.text.isNotEmpty
                  ? IconButton(
                      icon: const Icon(Icons.clear, size: 16),
                      onPressed: () => setState(() => _customMatchingPromptController.clear()),
                    )
                  : null,
            ),
            onChanged: (_) => setState(() {}),
          ),
          const SizedBox(height: 10),
          const Text("QUICK INSERT EXAMPLES", style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: AppColors.onSurfaceVariant)),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: presets.map((preset) {
              return ActionChip(
                label: Text(preset.length > 46 ? "${preset.substring(0, 46)}..." : preset, style: const TextStyle(fontSize: 11)),
                onPressed: () {
                  final existing = _customMatchingPromptController.text.trim();
                  setState(() {
                    _customMatchingPromptController.text = existing.isEmpty ? preset : "$existing\n$preset";
                  });
                },
              );
            }).toList(),
          ),
        ],
      ),
    );
  }

  Widget _buildStrictnessAndCalibrationCard() {
    final posRoles = (_calibrationSummary?["positive_roles"] as List? ?? []).map((e) => e.toString()).toList();
    final dismissed = (_calibrationSummary?["dismissed_patterns"] as List? ?? []).map((e) => e.toString()).toList();

    return _buildSectionCard(
      icon: Icons.tune,
      title: "Strictness & AI Feedback Calibration",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text("MATCHING STRICTNESS", style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.onSurfaceVariant)),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            children: [
              _strictnessChip("broad", "Broad (25%+)", 25),
              _strictnessChip("balanced", "Balanced (35%+)", 35),
              _strictnessChip("strict", "Strict (50%+)", 50),
            ],
          ),
          const SizedBox(height: 12),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              const Text("Minimum Is-Matched Cutoff", style: TextStyle(fontSize: 13)),
              Text("$_minMatchScoreCutoff%", style: const TextStyle(fontWeight: FontWeight.bold, color: AppColors.primary)),
            ],
          ),
          Slider(
            value: _minMatchScoreCutoff.toDouble().clamp(15, 85),
            min: 15,
            max: 85,
            divisions: 14,
            onChanged: (val) => setState(() => _minMatchScoreCutoff = val.round()),
          ),
          const Divider(),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text("Learn from Apply / Tailor / Dismiss Stats", style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600)),
            subtitle: const Text(
              "Feeds aggregated patterns from jobs you applied to, tailored for, or dismissed into future AI scoring batches.",
              style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
            ),
            value: _useFeedbackCalibration,
            onChanged: (val) => setState(() => _useFeedbackCalibration = val),
          ),
          if (_useFeedbackCalibration && (posRoles.isNotEmpty || dismissed.isNotEmpty)) ...[
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: AppColors.surfaceContainerLow,
                borderRadius: BorderRadius.circular(8),
              ),
              child: Text(
                "Current Signals — Boosted: ${posRoles.isEmpty ? "None yet" : posRoles.join(", ")} | Dismissed: ${dismissed.isEmpty ? "None yet" : dismissed.join(", ")}",
                style: const TextStyle(fontSize: 11, color: AppColors.onSurfaceVariant),
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _strictnessChip(String key, String label, int defaultCutoff) {
    final selected = _matchingStrictness == key;
    return ChoiceChip(
      label: Text(label, style: const TextStyle(fontSize: 12)),
      selected: selected,
      onSelected: (val) {
        if (val) {
          setState(() {
            _matchingStrictness = key;
            _minMatchScoreCutoff = defaultCutoff;
          });
        }
      },
    );
  }

  Widget _buildDealbreakersCard() {
    return _buildSectionCard(
      icon: Icons.block_outlined,
      title: "Dealbreakers (Hard Exclusions)",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _buildTagInputGroup(
            label: "Excluded Keywords / Technologies",
            hint: "e.g. wordpress, php, cold calling",
            controller: _excludedKeywordController,
            items: _excludedKeywords,
          ),
          const SizedBox(height: 14),
          _buildTagInputGroup(
            label: "Excluded Companies",
            hint: "e.g. Revature, StaffingCo",
            controller: _excludedCompanyController,
            items: _excludedCompanies,
          ),
        ],
      ),
    );
  }

  Widget _buildTagInputGroup({
    required String label,
    required String hint,
    required TextEditingController controller,
    required List<String> items,
  }) {
    void addToken(String raw) {
      final token = raw.trim();
      if (token.isNotEmpty && !items.any((e) => e.toLowerCase() == token.toLowerCase())) {
        setState(() {
          items.add(token);
          controller.clear();
        });
      }
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.onSurfaceVariant)),
        const SizedBox(height: 6),
        TextField(
          controller: controller,
          decoration: InputDecoration(
            hintText: hint,
            border: const OutlineInputBorder(),
            isDense: true,
            suffixIcon: IconButton(
              icon: const Icon(Icons.add_circle, color: AppColors.primary),
              onPressed: () => addToken(controller.text),
            ),
          ),
          onSubmitted: addToken,
        ),
        if (items.isNotEmpty) ...[
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: items.map((entry) {
              return Chip(
                label: Text(entry, style: const TextStyle(fontSize: 12)),
                onDeleted: () => setState(() => items.remove(entry)),
              );
            }).toList(),
          ),
        ],
      ],
    );
  }

  Widget _buildSeniorityAndEmploymentCard() {
    final seniorities = [
      {"key": "intern", "label": "Intern"},
      {"key": "entry", "label": "Entry / Junior"},
      {"key": "mid", "label": "Mid-Level"},
      {"key": "senior", "label": "Senior"},
      {"key": "staff", "label": "Staff / Principal"},
    ];
    final empTypes = [
      {"key": "full_time", "label": "Full-Time"},
      {"key": "intern", "label": "Intern"},
      {"key": "intern_ppo", "label": "Intern + PPO"},
      {"key": "contract", "label": "Contractual"},
      {"key": "part_time", "label": "Part-Time"},
      {"key": "freelance", "label": "Freelance"},
    ];
    return _buildSectionCard(
      icon: Icons.badge_outlined,
      title: "Seniority & Employment Types",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text("TARGET SENIORITIES (LEAVE EMPTY FOR ANY)", style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.onSurfaceVariant)),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: seniorities.map((s) {
              final k = s["key"]!;
              final sel = _selectedSeniorities.contains(k);
              return FilterChip(
                label: Text(s["label"]!, style: const TextStyle(fontSize: 12)),
                selected: sel,
                onSelected: (v) => setState(() => v ? _selectedSeniorities.add(k) : _selectedSeniorities.remove(k)),
              );
            }).toList(),
          ),
          const SizedBox(height: 16),
          const Text("EMPLOYMENT TYPES (LEAVE EMPTY FOR ANY)", style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.onSurfaceVariant)),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: empTypes.map((e) {
              final k = e["key"]!;
              final sel = _selectedEmploymentTypes.contains(k);
              return FilterChip(
                label: Text(e["label"]!, style: const TextStyle(fontSize: 12)),
                selected: sel,
                onSelected: (v) => setState(() => v ? _selectedEmploymentTypes.add(k) : _selectedEmploymentTypes.remove(k)),
              );
            }).toList(),
          ),
        ],
      ),
    );
  }

  Widget _buildEquityOption(String label) {
    final isSelected = _equityExpectation == label;
    return Expanded(
      child: GestureDetector(
        onTap: () {
          setState(() {
            _equityExpectation = label;
          });
        },
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 200),
          padding: const EdgeInsets.symmetric(vertical: 8),
          decoration: BoxDecoration(
            color: isSelected ? AppColors.slate900 : AppColors.surface,
            border: Border.all(
              color: isSelected ? AppColors.slate900 : AppColors.outlineVariant,
            ),
            borderRadius: BorderRadius.circular(6),
          ),
          alignment: Alignment.center,
          child: Text(
            label,
            style: TextStyle(
              fontSize: 14,
              color: isSelected ? Colors.white : AppColors.secondary,
              fontWeight: FontWeight.w400,
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildSectionCard({
    required IconData icon,
    required String title,
    required Widget child,
  }) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: AppColors.surfaceContainerLowest,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.3)),
        boxShadow: [
          BoxShadow(
            color: const Color(0xFF0F172A).withValues(alpha: 0.02),
            blurRadius: 12,
            offset: const Offset(0, 4),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon, size: 20, color: AppColors.secondary),
              const SizedBox(width: 8),
              Text(
                title,
                style: const TextStyle(
                  fontFamily: "Geist",
                  fontSize: 14,
                  fontWeight: FontWeight.w600,
                  letterSpacing: -0.01,
                  color: AppColors.onSurface,
                ),
              ),
            ],
          ),
          const SizedBox(height: 16),
          Material(
            type: MaterialType.transparency,
            child: child,
          ),
        ],
      ),
    );
  }

  Widget _buildMatchNotificationCard() {
    return _buildSectionCard(
      icon: Icons.notifications_active_outlined,
      title: "Match Notifications",
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: const [
                    Text(
                      "NOTIFY ON HIGH MATCHES",
                      style: TextStyle(
                        fontFamily: "Geist",
                        fontSize: 12,
                        fontWeight: FontWeight.w500,
                        color: AppColors.onSurfaceVariant,
                      ),
                    ),
                    SizedBox(height: 4),
                    Text(
                      "Receive in-app alerts and notifications when new job matches meet or exceed your percentage threshold.",
                      style: TextStyle(
                        fontSize: 13,
                        color: AppColors.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
              Switch(
                value: _matchThresholdNotificationEnabled,
                onChanged: (val) {
                  setState(() {
                    _matchThresholdNotificationEnabled = val;
                  });
                },
              ),
            ],
          ),
          if (_matchThresholdNotificationEnabled) ...[
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 12),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                const Text(
                  "MATCH SCORE THRESHOLD",
                  style: TextStyle(
                    fontFamily: "Geist",
                    fontSize: 12,
                    fontWeight: FontWeight.w500,
                    letterSpacing: 0.5,
                    color: AppColors.onSurfaceVariant,
                  ),
                ),
                Text(
                  "${_matchThresholdPercentage.toInt()}%",
                  style: const TextStyle(
                    fontSize: 18,
                    fontWeight: FontWeight.bold,
                    color: AppColors.primary,
                  ),
                ),
              ],
            ),
            Slider(
              value: _matchThresholdPercentage.toDouble().clamp(50.0, 95.0),
              min: 50.0,
              max: 95.0,
              divisions: 9,
              label: "${_matchThresholdPercentage.toInt()}%",
              onChanged: (val) {
                setState(() {
                  _matchThresholdPercentage = val.round();
                });
              },
            ),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: const [
                Text("50% (Broad)", style: TextStyle(fontSize: 11, color: AppColors.onSurfaceVariant)),
                Text("80% (Recommended)", style: TextStyle(fontSize: 11, color: AppColors.onSurfaceVariant)),
                Text("95% (Strict)", style: TextStyle(fontSize: 11, color: AppColors.onSurfaceVariant)),
              ],
            ),
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 12),
            const Text(
              "NOTIFICATION EVALUATION MODE",
              style: TextStyle(
                fontFamily: "Geist",
                fontSize: 12,
                fontWeight: FontWeight.w500,
                letterSpacing: 0.5,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 4),
            const Text(
              "Choose whether alerts require the match score threshold, custom prompt, or both.",
              style: TextStyle(
                fontSize: 12,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                _buildModeChoiceChip("both", "Both (Score & Prompt)"),
                _buildModeChoiceChip("score_only", "Match Score Only"),
                _buildModeChoiceChip("prompt_only", "Custom Prompt Only"),
                _buildModeChoiceChip("either", "Either (Score or Prompt)"),
              ],
            ),
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                color: AppColors.surfaceContainerLow,
                borderRadius: BorderRadius.circular(6),
                border: Border.all(color: AppColors.outlineVariant.withValues(alpha: 0.5)),
              ),
              child: Row(
                children: [
                  const Icon(Icons.info_outline, size: 16, color: AppColors.primary),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      _getNotificationModeDescription(_notificationEvaluationMode),
                      style: const TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 16),
            const Divider(),
            const SizedBox(height: 12),
            const Text(
              "CUSTOM NOTIFICATION CRITERIA (PROMPT)",
              style: TextStyle(
                fontFamily: "Geist",
                fontSize: 12,
                fontWeight: FontWeight.w500,
                letterSpacing: 0.5,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 4),
            const Text(
              "Optional criteria prompt evaluated by AI matcher. Only jobs satisfying this prompt will trigger push alerts.",
              style: TextStyle(
                fontSize: 12,
                color: AppColors.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _notificationCriteriaController,
              minLines: 4,
              maxLines: 10,
              keyboardType: TextInputType.multiline,
              textInputAction: TextInputAction.newline,
              style: const TextStyle(
                fontSize: 13,
                height: 1.45,
                fontFamily: "Inter",
                color: AppColors.onSurface,
              ),
              decoration: InputDecoration(
                hintText: "e.g. Only notify if role is direct Full-Time or Intern + PPO. Reject internships < 30k/mo or CTC < 10 LPA.",
                hintStyle: const TextStyle(fontSize: 12, color: AppColors.outlineVariant),
                filled: true,
                fillColor: AppColors.surfaceContainerLow,
                contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
                suffixIcon: _notificationCriteriaController.text.trim().isNotEmpty
                    ? IconButton(
                        icon: const Icon(Icons.clear, size: 16, color: AppColors.onSurfaceVariant),
                        tooltip: "Clear prompt",
                        onPressed: () {
                          setState(() {
                            _notificationCriteriaController.clear();
                          });
                        },
                      )
                    : null,
                border: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(8),
                  borderSide: const BorderSide(color: AppColors.outlineVariant),
                ),
                enabledBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(8),
                  borderSide: const BorderSide(color: AppColors.outlineVariant),
                ),
                focusedBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(8),
                  borderSide: const BorderSide(color: AppColors.primary, width: 1.5),
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildModeChoiceChip(String modeKey, String label) {
    final isSelected = _notificationEvaluationMode == modeKey;
    return ChoiceChip(
      label: Text(label, style: const TextStyle(fontSize: 12)),
      selected: isSelected,
      selectedColor: AppColors.primary.withValues(alpha: 0.15),
      checkmarkColor: AppColors.primary,
      onSelected: (selected) {
        if (selected) {
          setState(() => _notificationEvaluationMode = modeKey);
        }
      },
    );
  }

  String _getNotificationModeDescription(String mode) {
    switch (mode) {
      case "score_only":
        return "Alerts when match score meets threshold, completely ignoring custom prompt.";
      case "prompt_only":
        return "Alerts when custom prompt criteria is satisfied, ignoring numeric score threshold.";
      case "either":
        return "Alerts if match score meets threshold OR custom prompt criteria is satisfied.";
      case "both":
      default:
        return "Alerts only when match score meets threshold AND custom prompt criteria is satisfied.";
    }
  }

  Widget _buildSaveButton() {
    return SizedBox(
      width: double.infinity,
      child: ElevatedButton(
        onPressed: () async {
          final apiService = ApiService();
          final profile = await apiService.fetchProfile();
          final String fetchedName = profile?["full_name"]?.toString() ?? "";
          final String fullName = fetchedName.trim().isNotEmpty && fetchedName != "User"
              ? fetchedName
              : "Candidate";

          final int parsedSalary = int.tryParse(_salaryInputController.text.trim()) ?? _baseSalary.toInt();
          final int rawSalary = (_anySalary || parsedSalary <= 0) ? 0 : parsedSalary;

          final targetRolesPayload = (_anyRole || _currentTargets.isEmpty) ? <String>["All Roles"] : _currentTargets.toList();
          final targetIndustriesPayload = (_anyIndustry || _selectedIndustries.isEmpty) ? <String>[] : _selectedIndustries.toList();
          final targetLocationsPayload = _anyLocation || _selectedLocations.isEmpty
              ? ["Any Location"]
              : _selectedLocations.toList();
          final workModelsPayload = _anyWorkModel || _selectedWorkModels.isEmpty
              ? ["any"]
              : _selectedWorkModels.toList();

          final saveSuccess = await apiService.savePreferences({
            "full_name": fullName,
            "target_roles": targetRolesPayload,
            "target_industries": targetIndustriesPayload,
            "target_locations": targetLocationsPayload,
            "work_models": workModelsPayload,
            "min_salary": rawSalary,
            "currency": _currency,
            "preferred_salary_period": _preferredSalaryPeriod,
            "ai_matching_enabled": _aiMatchingEnabled,
            "sync_ai_matching_flag": true,
            "custom_matching_prompt": _customMatchingPromptController.text.trim(),
            "matching_strictness": _matchingStrictness,
            "min_match_score_cutoff": _minMatchScoreCutoff,
            "target_seniorities": _selectedSeniorities.toList(),
            "target_employment_types": _selectedEmploymentTypes.toList(),
            "excluded_keywords": _excludedKeywords.toList(),
            "excluded_companies": _excludedCompanies.toList(),
            "use_feedback_calibration": _useFeedbackCalibration,
            "target_resume_pages": _targetResumePages,
            "target_cover_letter_pages": _targetCoverLetterPages,
            "match_threshold_notification_enabled": _matchThresholdNotificationEnabled,
            "match_threshold_percentage": _matchThresholdPercentage,
            "notification_prompt_criteria": _notificationCriteriaController.text.trim(),
            "notification_evaluation_mode": _notificationEvaluationMode,
          });

          if (!mounted) return;
          if (saveSuccess) {
            Navigator.pop(context, true);
          } else {
            ScaffoldMessenger.of(context).showSnackBar(
              const SnackBar(
                content: Text("Failed to save preferences. Please check server connection."),
                backgroundColor: AppColors.error,
              ),
            );
          }
        },
        style: ElevatedButton.styleFrom(
          backgroundColor: AppColors.successGreen,
          foregroundColor: Colors.white,
          padding: const EdgeInsets.symmetric(vertical: 16),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(8),
          ),
          elevation: 4,
          shadowColor: AppColors.successGreen.withValues(alpha: 0.4),
        ),
        child: Row(
          mainAxisAlignment: MainAxisAlignment.center,
          children: const [
            Text(
              "Save Preferences",
              style: TextStyle(
                fontSize: 20,
                fontWeight: FontWeight.w600,
                letterSpacing: -0.01,
              ),
            ),
            SizedBox(width: 8),
            Icon(Icons.check_circle, size: 24),
          ],
        ),
      ),
    );
  }
}
