import 'package:flutter/material.dart';
import '../main.dart' show AppColors;
import '../models/job_filter_state.dart';
import '../models/job_source_option.dart';
import '../services/api_service.dart';
import '../utils/currency_converter.dart';

/// Interactive modal dialog and bottom sheet allowing deep customization of all job filter and sorting dimensions.
class JobFilterDialog extends StatefulWidget {
  const JobFilterDialog({
    super.key,
    required this.initialFilterState,
    required this.onApply,
    this.fxRates = const {},
    this.availableSources = const [],
  });

  final JobFilterState initialFilterState;
  final ValueChanged<JobFilterState> onApply;
  final Map<String, double> fxRates;
  final List<JobSourceOption> availableSources;

  /// Shows the filter interface adaptively as a modal dialog on wide screens and a bottom sheet on mobile.
  static Future<void> show(
    BuildContext context, {
    required JobFilterState currentState,
    required ValueChanged<JobFilterState> onApply,
    Map<String, double> fxRates = const {},
    List<JobSourceOption> availableSources = const [],
  }) async {
    final screenWidth = MediaQuery.of(context).size.width;
    if (screenWidth >= 768) {
      await showDialog<void>(
        context: context,
        builder: (dialogContext) => Dialog(
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 580, maxHeight: 720),
            child: JobFilterDialog(
              initialFilterState: currentState,
              fxRates: fxRates,
              availableSources: availableSources,
              onApply: (updated) {
                onApply(updated);
                Navigator.of(dialogContext).pop();
              },
            ),
          ),
        ),
      );
    } else {
      await showModalBottomSheet<void>(
        context: context,
        isScrollControlled: true,
        backgroundColor: Colors.transparent,
        builder: (sheetContext) => Container(
          decoration: const BoxDecoration(
            color: AppColors.surfaceContainerLowest,
            borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
          ),
          constraints: BoxConstraints(
            maxHeight: MediaQuery.of(sheetContext).size.height * 0.88,
          ),
          child: Material(
            type: MaterialType.transparency,
            child: JobFilterDialog(
              initialFilterState: currentState,
              fxRates: fxRates,
              availableSources: availableSources,
              onApply: (updated) {
                onApply(updated);
                Navigator.of(sheetContext).pop();
              },
            ),
          ),
        ),
      );
    }
  }

  @override
  State<JobFilterDialog> createState() => _JobFilterDialogState();
}

class _JobFilterDialogState extends State<JobFilterDialog> {
  late String _matchScope;
  late double _minScore;
  late double _maxScore;
  late int? _recencyHours;
  late String _customUnit;
  late String _viewMode;
  late String _workModel;
  late String _applicationStatus;
  late String _source;
  late String _sortBy;
  late Set<String> _selectedWorkModels;
  late Set<String> _selectedEmploymentTypes;
  late Set<String> _selectedSeniorities;
  late String _salaryCurrency;
  late String _salaryPeriod;
  late Map<String, double> _fxRates;
  late List<JobSourceOption> _availableSources;
  late bool _salaryDisclosedOnly;
  late int? _maxRequiredYoE;
  late bool _easyApplyOnly;
  late bool _tailoredOnly;
  late bool _criteriaMetOnly;
  late TextEditingController _customTimeController;
  late TextEditingController _salaryMinController;
  late TextEditingController _currencySearchController;

  final List<int?> _recencyPresets = [null, 6, 12, 24, 48, 72, 168, 336];

  @override
  void initState() {
    super.initState();
    final initial = widget.initialFilterState;
    _matchScope = initial.matchScope;
    _minScore = initial.minScore.toDouble().clamp(0.0, 100.0);
    _maxScore = initial.maxScore.toDouble().clamp(0.0, 100.0);
    _recencyHours = initial.recencyHours;
    _customUnit = (_recencyHours != null && _recencyHours! % 24 == 0 && _recencyHours! >= 24) ? 'days' : 'hours';
    _viewMode = initial.viewMode;
    _workModel = initial.workModel;
    _applicationStatus = initial.applicationStatus;
    _source = initial.source;
    _sortBy = initial.sortBy;
    _selectedWorkModels = Set<String>.from(initial.workModels);
    _selectedEmploymentTypes = Set<String>.from(initial.employmentTypes);
    _selectedSeniorities = Set<String>.from(initial.seniorities);
    _fxRates = widget.fxRates.isNotEmpty
        ? Map<String, double>.from(widget.fxRates)
        : Map<String, double>.from(CurrencyConverter.defaultFallbackRates);
    _availableSources = List<JobSourceOption>.from(widget.availableSources);
    _salaryCurrency = initial.salaryCurrency.trim().isNotEmpty ? initial.salaryCurrency.toUpperCase() : 'USD';
    _salaryPeriod = CurrencyConverter.supportedPeriods.contains(initial.salaryPeriod.toLowerCase())
        ? initial.salaryPeriod.toLowerCase()
        : 'yearly';
    final initialSal = initial.salaryMin ?? initial.salaryMinUSD ?? 0;
    _salaryMinController = TextEditingController(text: initialSal > 0 ? initialSal.toString() : '');
    _currencySearchController = TextEditingController(text: _salaryCurrency);
    _salaryDisclosedOnly = initial.salaryDisclosedOnly;
    _maxRequiredYoE = initial.maxRequiredYoE;
    _easyApplyOnly = initial.easyApplyOnly;
    _tailoredOnly = initial.tailoredOnly;
    _criteriaMetOnly = initial.criteriaMetOnly;

    if (widget.fxRates.isEmpty) {
      _loadFXRates();
    }
    if (widget.availableSources.isEmpty) {
      _loadAvailableSources();
    }

    final isPreset = _recencyPresets.contains(_recencyHours);
    final initialText = (!isPreset && _recencyHours != null && _recencyHours! > 0)
        ? (_customUnit == 'days' ? (_recencyHours! ~/ 24).toString() : _recencyHours.toString())
        : '';
    _customTimeController = TextEditingController(text: initialText);
  }

  Future<void> _loadFXRates() async {
    final liveRates = await ApiService().fetchCurrencyRates();
    if (!mounted || liveRates.isEmpty) return;
    setState(() => _fxRates = liveRates);
  }

  Future<void> _loadAvailableSources() async {
    final liveSources = await ApiService().fetchJobSources();
    if (!mounted || liveSources.isEmpty) return;
    setState(() => _availableSources = liveSources);
  }

  @override
  void dispose() {
    _customTimeController.dispose();
    _salaryMinController.dispose();
    _currencySearchController.dispose();
    super.dispose();
  }

  void _handleReset() {
    setState(() {
      _matchScope = 'all';
      _minScore = 0.0;
      _maxScore = 100.0;
      _recencyHours = null;
      _viewMode = 'all';
      _workModel = 'all';
      _applicationStatus = 'all';
      _source = 'all';
      _sortBy = 'score_desc';
      _selectedWorkModels.clear();
      _selectedEmploymentTypes.clear();
      _selectedSeniorities.clear();
      _salaryCurrency = 'USD';
      _currencySearchController.text = 'USD';
      _salaryPeriod = 'yearly';
      _salaryMinController.clear();
      _salaryDisclosedOnly = false;
      _maxRequiredYoE = null;
      _easyApplyOnly = false;
      _tailoredOnly = false;
      _criteriaMetOnly = false;
      _customTimeController.clear();
    });
  }

  void _updateCustomRecency(String text) {
    final parsed = int.tryParse(text.trim());
    if (parsed != null && parsed > 0) {
      setState(() {
        _recencyHours = _customUnit == 'days' ? parsed * 24 : parsed;
      });
    }
  }

  void _handleApply() {
    int? finalHours = _recencyHours;
    final customText = _customTimeController.text.trim();
    if (customText.isNotEmpty) {
      final parsed = int.tryParse(customText);
      if (parsed != null && parsed > 0) {
        finalHours = _customUnit == 'days' ? parsed * 24 : parsed;
      }
    }

    final currencies = CurrencyConverter.availableCurrencies(_fxRates);
    final typedCurrency = _currencySearchController.text.trim().toUpperCase();
    final resolvedCurrency = currencies.contains(typedCurrency) ? typedCurrency : _salaryCurrency;
    final parsedMin = int.tryParse(_salaryMinController.text.replaceAll(',', '').trim()) ?? 0;
    final cleanSalaryMin = parsedMin > 0 ? parsedMin : null;
    final convertedUSD = cleanSalaryMin != null
        ? CurrencyConverter.convertToAnnualUSD(
            amount: cleanSalaryMin.toDouble(),
            currency: resolvedCurrency,
            period: _salaryPeriod,
            rates: _fxRates,
          ).round()
        : null;

    final updated = widget.initialFilterState.copyWith(
      matchScope: _matchScope,
      minScore: _minScore.toInt(),
      maxScore: _maxScore.toInt(),
      recencyHours: () => finalHours,
      viewMode: _viewMode,
      workModel: _workModel,
      applicationStatus: _applicationStatus,
      source: _source,
      sortBy: _sortBy,
      workModels: _selectedWorkModels.toList(),
      employmentTypes: _selectedEmploymentTypes.toList(),
      seniorities: _selectedSeniorities.toList(),
      salaryMin: () => cleanSalaryMin,
      salaryCurrency: resolvedCurrency,
      salaryPeriod: _salaryPeriod,
      salaryMinUSD: () => (convertedUSD != null && convertedUSD > 0) ? convertedUSD : null,
      salaryDisclosedOnly: _salaryDisclosedOnly,
      maxRequiredYoE: () => _maxRequiredYoE,
      easyApplyOnly: _easyApplyOnly,
      tailoredOnly: _tailoredOnly,
      criteriaMetOnly: _criteriaMetOnly,
    );

    widget.onApply(updated);
  }


  @override
  Widget build(BuildContext context) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        _buildHeader(),
        const Divider(height: 1, color: AppColors.outlineVariant),
        Flexible(
          child: SingleChildScrollView(
            padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                _buildSectionTitle('Sort Order'),
                const SizedBox(height: 8),
                _buildSortSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Match Scope'),
                const SizedBox(height: 8),
                _buildMatchScopeSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Match Score Range (${_minScore.toInt()}% – ${_maxScore.toInt()}%)'),
                const SizedBox(height: 8),
                _buildScoreRangeSlider(),
                const SizedBox(height: 20),
                _buildSectionTitle('Posting / Scraped Recency'),
                const SizedBox(height: 8),
                _buildRecencySelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Work Model (Legacy Quick Toggle)'),
                const SizedBox(height: 8),
                _buildWorkModelSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Work Arrangements (Remote / Hybrid / On-site)'),
                const SizedBox(height: 8),
                _buildMultiWorkModelsSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Employment Type'),
                const SizedBox(height: 8),
                _buildEmploymentTypesSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Experience & Seniority'),
                const SizedBox(height: 8),
                _buildSenioritiesAndYoESelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Compensation & Live FX Filter'),
                const SizedBox(height: 8),
                _buildCompensationFilterSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('ATS Quick Toggles'),
                const SizedBox(height: 8),
                _buildAtsQuickToggles(),
                const SizedBox(height: 20),
                _buildSectionTitle('Viewing Status'),
                const SizedBox(height: 8),
                _buildViewStatusSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Job Source / Portal'),
                const SizedBox(height: 8),
                _buildSourceSelector(),
                const SizedBox(height: 20),
                _buildSectionTitle('Pipeline CRM Status'),
                const SizedBox(height: 8),
                _buildApplicationStatusSelector(),
                const SizedBox(height: 12),

              ],
            ),
          ),
        ),
        const Divider(height: 1, color: AppColors.outlineVariant),
        _buildFooterActions(),
      ],
    );
  }

  Widget _buildHeader() {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 14),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          const Row(
            children: [
              Icon(Icons.tune, size: 20, color: AppColors.primary),
              SizedBox(width: 8),
              Text(
                'Filter & Sort Options',
                style: TextStyle(
                  fontSize: 18,
                  fontWeight: FontWeight.w700,
                  color: AppColors.primary,
                ),
              ),
            ],
          ),
          IconButton(
            icon: const Icon(Icons.close, size: 20, color: AppColors.onSurfaceVariant),
            onPressed: () => Navigator.maybePop(context),
          ),
        ],
      ),
    );
  }

  Widget _buildSectionTitle(String title) {
    return Text(
      title,
      style: const TextStyle(
        fontSize: 13,
        fontWeight: FontWeight.w700,
        color: AppColors.primary,
        letterSpacing: -0.1,
      ),
    );
  }

  Widget _buildSortSelector() {
    final sortOptions = [
      {'key': 'score_desc', 'label': 'Match Score (Highest First)', 'icon': Icons.bolt},
      {'key': 'date_desc', 'label': 'Date (Newest Scraped First)', 'icon': Icons.schedule},
      {'key': 'date_asc', 'label': 'Date (Oldest First)', 'icon': Icons.history},
      {'key': 'salary_desc', 'label': 'Salary (Highest Eq.)', 'icon': Icons.attach_money},
      {'key': 'yoe_asc', 'label': 'Lowest Required YoE', 'icon': Icons.school_outlined},
    ];

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: sortOptions.map((opt) {
        final isSelected = _sortBy == opt['key'];
        return ChoiceChip(
          avatar: Icon(
            opt['icon'] as IconData,
            size: 14,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          label: Text(opt['label'] as String),
          selected: isSelected,
          selectedColor: AppColors.primary,
          labelStyle: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          onSelected: (selected) {
            if (selected) {
              setState(() => _sortBy = opt['key'] as String);
            }
          },
        );
      }).toList(),
    );
  }

  Widget _buildMatchScopeSelector() {
    final scopes = [
      {'key': 'all', 'label': 'All Jobs (Both)'},
      {'key': 'matched_only', 'label': 'Matched Only'},
      {'key': 'unmatched_only', 'label': 'Unmatched Only'},
    ];

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: scopes.map((s) {
        final isSelected = _matchScope == s['key'];
        return ChoiceChip(
          label: Text(s['label']!),
          selected: isSelected,
          selectedColor: AppColors.primary,
          labelStyle: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          onSelected: (selected) {
            if (selected) {
              setState(() => _matchScope = s['key']!);
            }
          },
        );
      }).toList(),
    );
  }

  Widget _buildScoreRangeSlider() {
    return Column(
      children: [
        RangeSlider(
          values: RangeValues(_minScore, _maxScore),
          min: 0,
          max: 100,
          divisions: 20,
          activeColor: AppColors.primary,
          inactiveColor: AppColors.surfaceContainerHigh,
          labels: RangeLabels('${_minScore.toInt()}%', '${_maxScore.toInt()}%'),
          onChanged: (values) {
            setState(() {
              _minScore = values.start;
              _maxScore = values.end;
            });
          },
        ),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            Text(
              'Min: ${_minScore.toInt()}%',
              style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.secondary),
            ),
            Wrap(
              spacing: 6,
              children: [
                _buildQuickScoreButton('All (0%+)', 0, 100),
                _buildQuickScoreButton('60%+', 60, 100),
                _buildQuickScoreButton('80%+', 80, 100),
                _buildQuickScoreButton('90%+', 90, 100),
              ],
            ),
            Text(
              'Max: ${_maxScore.toInt()}%',
              style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.secondary),
            ),
          ],
        ),
      ],
    );
  }

  Widget _buildQuickScoreButton(String label, double min, double max) {
    final isSelected = _minScore == min && _maxScore == max;
    return InkWell(
      onTap: () => setState(() {
        _minScore = min;
        _maxScore = max;
      }),
      borderRadius: BorderRadius.circular(6),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
        decoration: BoxDecoration(
          color: isSelected ? AppColors.primary : AppColors.surfaceContainer,
          borderRadius: BorderRadius.circular(6),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
        ),
      ),
    );
  }

  Widget _buildRecencySelector() {
    final presets = [
      {'hours': null, 'label': 'Any Time'},
      {'hours': 6, 'label': '6 Hours'},
      {'hours': 12, 'label': '12 Hours'},
      {'hours': 24, 'label': '24 Hours (1d)'},
      {'hours': 48, 'label': '2 Days'},
      {'hours': 72, 'label': '3 Days'},
      {'hours': 168, 'label': 'Past Week (7d)'},
      {'hours': 336, 'label': 'Past 2 Weeks (14d)'},
    ];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: presets.map((p) {
            final hoursVal = p['hours'] as int?;
            final isSelected = _recencyHours == hoursVal && _customTimeController.text.isEmpty;
            return ChoiceChip(
              label: Text(p['label'] as String),
              selected: isSelected,
              selectedColor: AppColors.primary,
              labelStyle: TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w600,
                color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
              ),
              onSelected: (selected) {
                if (selected) {
                  setState(() {
                    _recencyHours = hoursVal;
                    _customTimeController.clear();
                  });
                }
              },
            );
          }).toList(),
        ),
        const SizedBox(height: 10),
        Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            const Text(
              'Or custom:',
              style: TextStyle(fontSize: 12, color: AppColors.onSurfaceVariant),
            ),
            const SizedBox(width: 8),
            SizedBox(
              width: 80,
              child: TextField(
                controller: _customTimeController,
                keyboardType: TextInputType.number,
                textAlignVertical: TextAlignVertical.center,
                decoration: const InputDecoration(
                  hintText: 'e.g. 8',
                  contentPadding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                  border: OutlineInputBorder(),
                  isDense: true,
                ),
                style: const TextStyle(fontSize: 13),
                onChanged: (val) {
                  _updateCustomRecency(val);
                },
              ),
            ),
            const SizedBox(width: 8),
            DropdownButton<String>(
              value: _customUnit,
              isDense: true,
              underline: const SizedBox(),
              alignment: AlignmentDirectional.centerStart,
              items: const [
                DropdownMenuItem(value: 'hours', child: Text('hours ago', style: TextStyle(fontSize: 12))),
                DropdownMenuItem(value: 'days', child: Text('days ago', style: TextStyle(fontSize: 12))),
              ],
              onChanged: (newUnit) {
                if (newUnit != null) {
                  setState(() {
                    _customUnit = newUnit;
                    _updateCustomRecency(_customTimeController.text);
                  });
                }
              },
            ),
          ],
        ),
      ],
    );
  }

  Widget _buildWorkModelSelector() {
    final models = [
      {'key': 'all', 'label': 'All Locations'},
      {'key': 'remote_only', 'label': 'Remote Only'},
      {'key': 'onsite_hybrid', 'label': 'On-site / Hybrid'},
    ];

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: models.map((m) {
        final isSelected = _workModel == m['key'];
        return ChoiceChip(
          label: Text(m['label']!),
          selected: isSelected,
          selectedColor: AppColors.primary,
          labelStyle: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          onSelected: (selected) {
            if (selected) {
              setState(() => _workModel = m['key']!);
            }
          },
        );
      }).toList(),
    );
  }

  Widget _buildViewStatusSelector() {
    final views = [
      {'key': 'all', 'label': 'All (Viewed & Unviewed)'},
      {'key': 'unviewed', 'label': 'Unviewed Only'},
      {'key': 'viewed', 'label': 'Viewed Only'},
    ];

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: views.map((v) {
        final isSelected = _viewMode == v['key'];
        return ChoiceChip(
          label: Text(v['label']!),
          selected: isSelected,
          selectedColor: AppColors.primary,
          labelStyle: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          onSelected: (selected) {
            if (selected) {
              setState(() => _viewMode = v['key']!);
            }
          },
        );
      }).toList(),
    );
  }

  Widget _buildApplicationStatusSelector() {
    final statuses = [
      {'key': 'all', 'label': 'All'},
      {'key': 'unapplied', 'label': 'Unapplied'},
      {'key': 'bookmarked', 'label': 'Saved / Bookmarked'},
      {'key': 'applied', 'label': 'Applied'},
    ];

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: statuses.map((st) {
        final isSelected = _applicationStatus == st['key'];
        return ChoiceChip(
          label: Text(st['label']!),
          selected: isSelected,
          selectedColor: AppColors.primary,
          labelStyle: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          onSelected: (selected) {
            if (selected) {
              setState(() => _applicationStatus = st['key']!);
            }
          },
        );
      }).toList(),
    );
  }

  Widget _buildSourceSelector() {
    final sources = <JobSourceOption>[
      const JobSourceOption(key: 'all', label: 'All Sources'),
      ...JobSourceOption.resolveOptions(
        availableSources: _availableSources,
        selectedSource: _source,
      ),
    ];

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: sources.map((sourceOption) {
        final isSelected = _source == sourceOption.key;
        return ChoiceChip(
          label: Text(sourceOption.label),
          selected: isSelected,
          selectedColor: AppColors.primary,
          labelStyle: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: isSelected ? Colors.white : AppColors.onSurfaceVariant,
          ),
          onSelected: (selected) {
            if (selected) {
              setState(() => _source = sourceOption.key);
            }
          },
        );
      }).toList(),
    );
  }

  Widget _buildMultiWorkModelsSelector() {
    final options = [
      {'key': 'remote', 'label': 'Remote'},
      {'key': 'hybrid', 'label': 'Hybrid'},
      {'key': 'onsite', 'label': 'On-site'},
    ];
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: options.map((opt) {
        final key = opt['key']!;
        final selected = _selectedWorkModels.contains(key);
        return FilterChip(
          label: Text(opt['label']!, style: const TextStyle(fontSize: 12)),
          selected: selected,
          selectedColor: AppColors.primary.withValues(alpha: 0.15),
          checkmarkColor: AppColors.primary,
          onSelected: (val) {
            setState(() {
              if (val) {
                _selectedWorkModels.add(key);
              } else {
                _selectedWorkModels.remove(key);
              }
            });
          },
        );
      }).toList(),
    );
  }

  Widget _buildEmploymentTypesSelector() {
    final options = [
      {'key': 'full_time', 'label': 'Full-Time'},
      {'key': 'intern', 'label': 'Intern'},
      {'key': 'intern_ppo', 'label': 'Intern + PPO'},
      {'key': 'contract', 'label': 'Contractual'},
      {'key': 'part_time', 'label': 'Part-Time'},
      {'key': 'freelance', 'label': 'Freelance'},
    ];
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: options.map((opt) {
        final key = opt['key']!;
        final selected = _selectedEmploymentTypes.contains(key);
        return FilterChip(
          label: Text(opt['label']!, style: const TextStyle(fontSize: 12)),
          selected: selected,
          selectedColor: AppColors.primary.withValues(alpha: 0.15),
          checkmarkColor: AppColors.primary,
          onSelected: (val) {
            setState(() {
              if (val) {
                _selectedEmploymentTypes.add(key);
              } else {
                _selectedEmploymentTypes.remove(key);
              }
            });
          },
        );
      }).toList(),
    );
  }

  Widget _buildSenioritiesAndYoESelector() {
    final seniorities = [
      {'key': 'intern', 'label': 'Intern'},
      {'key': 'entry', 'label': 'Entry / Junior'},
      {'key': 'mid', 'label': 'Mid-Level'},
      {'key': 'senior', 'label': 'Senior'},
      {'key': 'staff', 'label': 'Staff / Lead'},
    ];
    final yoeOptions = <int?>[null, 1, 2, 3, 5];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: seniorities.map((opt) {
            final key = opt['key']!;
            final selected = _selectedSeniorities.contains(key);
            return FilterChip(
              label: Text(opt['label']!, style: const TextStyle(fontSize: 12)),
              selected: selected,
              selectedColor: AppColors.primary.withValues(alpha: 0.15),
              checkmarkColor: AppColors.primary,
              onSelected: (val) {
                setState(() {
                  if (val) {
                    _selectedSeniorities.add(key);
                  } else {
                    _selectedSeniorities.remove(key);
                  }
                });
              },
            );
          }).toList(),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: yoeOptions.map((yoe) {
            final selected = _maxRequiredYoE == yoe;
            return ChoiceChip(
              label: Text(yoe == null ? 'Any YoE' : 'Max $yoe YoE', style: const TextStyle(fontSize: 12)),
              selected: selected,
              onSelected: (val) {
                if (val) {
                  setState(() => _maxRequiredYoE = yoe);
                }
              },
            );
          }).toList(),
        ),
      ],
    );
  }

  List<Map<String, dynamic>> _quickSalaryPresets() {
    final period = _salaryPeriod;
    if (_salaryCurrency == 'INR') {
      if (period == 'monthly' || period == 'stipend') {
        return [
          {'label': '₹15k+', 'amount': 15000},
          {'label': '₹25k+', 'amount': 25000},
          {'label': '₹50k+', 'amount': 50000},
          {'label': '₹1L+', 'amount': 100000},
        ];
      }
      if (period == 'hourly') {
        return [
          {'label': '₹500+', 'amount': 500},
          {'label': '₹1k+', 'amount': 1000},
          {'label': '₹2k+', 'amount': 2000},
        ];
      }
      if (period == 'weekly' || period == 'daily') {
        return [
          {'label': '₹5k+', 'amount': 5000},
          {'label': '₹15k+', 'amount': 15000},
          {'label': '₹30k+', 'amount': 30000},
        ];
      }
      return [
        {'label': '₹5 LPA', 'amount': 500000},
        {'label': '₹10 LPA', 'amount': 1000000},
        {'label': '₹15 LPA', 'amount': 1500000},
        {'label': '₹25 LPA', 'amount': 2500000},
        {'label': '₹40 LPA', 'amount': 4000000},
      ];
    }

    if (period == 'hourly') {
      return [
        {'label': '25+/hr', 'amount': 25},
        {'label': '50+/hr', 'amount': 50},
        {'label': '75+/hr', 'amount': 75},
        {'label': '100+/hr', 'amount': 100},
      ];
    }
    if (period == 'monthly' || period == 'stipend') {
      return [
        {'label': '2k+/mo', 'amount': 2000},
        {'label': '5k+/mo', 'amount': 5000},
        {'label': '8k+/mo', 'amount': 8000},
        {'label': '12k+/mo', 'amount': 12000},
      ];
    }
    return [
      {'label': '40k+', 'amount': 40000},
      {'label': '80k+', 'amount': 80000},
      {'label': '120k+', 'amount': 120000},
      {'label': '160k+', 'amount': 160000},
      {'label': '200k+', 'amount': 200000},
    ];
  }

  Widget _buildCompensationFilterSelector() {
    final currencies = CurrencyConverter.availableCurrencies(_fxRates);
    final selectedCur = currencies.contains(_salaryCurrency) ? _salaryCurrency : currencies.first;
    final currentAmount = int.tryParse(_salaryMinController.text.replaceAll(',', '').trim()) ?? 0;
    final eqUSD = currentAmount > 0
        ? CurrencyConverter.convertToAnnualUSD(
            amount: currentAmount.toDouble(),
            currency: selectedCur,
            period: _salaryPeriod,
            rates: _fxRates,
          ).round()
        : 0;
    final eqINR = currentAmount > 0
        ? CurrencyConverter.convertAmount(
            amount: CurrencyConverter.annualizeAmount(currentAmount.toDouble(), _salaryPeriod),
            fromCurrency: selectedCur,
            toCurrency: 'INR',
            rates: _fxRates,
          ).round()
        : 0;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          dense: true,
          title: const Text('Disclosed Salary Only', style: TextStyle(fontSize: 13)),
          value: _salaryDisclosedOnly,
          onChanged: (val) => setState(() => _salaryDisclosedOnly = val),
        ),
        const SizedBox(height: 6),
        Row(
          children: [
            Expanded(
              child: LayoutBuilder(
                builder: (ctx, boxConstraints) => DropdownMenu<String>(
                  width: boxConstraints.maxWidth,
                  menuHeight: 260,
                  controller: _currencySearchController,
                  initialSelection: selectedCur,
                  enableFilter: true,
                  enableSearch: true,
                  requestFocusOnTap: true,
                  label: const Text('Filter Currency'),
                  inputDecorationTheme: const InputDecorationTheme(
                    isDense: true,
                    border: OutlineInputBorder(),
                    contentPadding: EdgeInsets.symmetric(horizontal: 12, vertical: 12),
                  ),
                  menuStyle: const MenuStyle(
                    backgroundColor: WidgetStatePropertyAll(AppColors.surfaceContainerLowest),
                    surfaceTintColor: WidgetStatePropertyAll(Colors.transparent),
                  ),
                  dropdownMenuEntries: currencies.map((code) {
                    final sym = CurrencyConverter.currencySymbol(code).trim();
                    return DropdownMenuEntry<String>(
                      value: code,
                      label: code,
                      trailingIcon: sym != code
                          ? Text(
                              sym,
                              style: const TextStyle(
                                fontSize: 12,
                                fontWeight: FontWeight.w600,
                                color: AppColors.onSurfaceVariant,
                              ),
                            )
                          : null,
                    );
                  }).toList(),
                  onSelected: (newCur) {
                    if (newCur == null || newCur == _salaryCurrency) return;
                    final prevAmount = double.tryParse(_salaryMinController.text.replaceAll(',', '').trim()) ?? 0;
                    setState(() {
                      if (prevAmount > 0) {
                        final converted = CurrencyConverter.convertAmount(
                          amount: prevAmount,
                          fromCurrency: _salaryCurrency,
                          toCurrency: newCur,
                          rates: _fxRates,
                        ).round();
                        _salaryMinController.text = converted > 0 ? converted.toString() : '';
                      }
                      _salaryCurrency = newCur;
                    });
                  },
                ),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: DropdownButtonFormField<String>(
                initialValue: _salaryPeriod,
                decoration: const InputDecoration(
                  labelText: 'Period',
                  border: OutlineInputBorder(),
                  isDense: true,
                  contentPadding: EdgeInsets.symmetric(horizontal: 12, vertical: 12),
                ),
                items: CurrencyConverter.supportedPeriods
                    .map((p) => DropdownMenuItem(value: p, child: Text(CurrencyConverter.periodLabel(p))))
                    .toList(),
                onChanged: (newPeriod) {
                  if (newPeriod == null || newPeriod == _salaryPeriod) return;
                  final prevAmount = double.tryParse(_salaryMinController.text.replaceAll(',', '').trim()) ?? 0;
                  setState(() {
                    if (prevAmount > 0) {
                      final annual = CurrencyConverter.annualizeAmount(prevAmount, _salaryPeriod);
                      final rescaled = CurrencyConverter.deannualizeAmount(annual, newPeriod).round();
                      _salaryMinController.text = rescaled > 0 ? rescaled.toString() : '';
                    }
                    _salaryPeriod = newPeriod;
                  });
                },
              ),
            ),
          ],
        ),
        const SizedBox(height: 10),
        TextField(
          controller: _salaryMinController,
          keyboardType: TextInputType.number,
          decoration: InputDecoration(
            labelText: 'Minimum Amount ($selectedCur / ${CurrencyConverter.periodLabel(_salaryPeriod)})',
            hintText: selectedCur == 'INR' && _salaryPeriod == 'yearly' ? 'e.g. 1200000 (12 LPA)' : 'e.g. 80000 (leave blank for Any)',
            border: const OutlineInputBorder(),
            isDense: true,
            suffixIcon: _salaryMinController.text.isNotEmpty
                ? IconButton(
                    icon: const Icon(Icons.clear, size: 16),
                    onPressed: () => setState(() => _salaryMinController.clear()),
                  )
                : null,
          ),
          onChanged: (_) => setState(() {}),
        ),
        const SizedBox(height: 8),
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: _quickSalaryPresets().map((preset) {
            final presetAmt = preset['amount'] as int;
            final isSelected = currentAmount == presetAmt;
            return ChoiceChip(
              label: Text(preset['label'] as String, style: const TextStyle(fontSize: 11.5)),
              selected: isSelected,
              onSelected: (selected) {
                setState(() {
                  if (selected) {
                    _salaryMinController.text = presetAmt.toString();
                  } else {
                    _salaryMinController.clear();
                  }
                });
              },
            );
          }).toList(),
        ),
        if (currentAmount > 0) ...[
          const SizedBox(height: 8),
          Text(
            selectedCur == 'INR'
                ? 'Live FX Filter: ${CurrencyConverter.formatCompensation(minAmount: currentAmount, maxAmount: currentAmount, currency: selectedCur, period: _salaryPeriod)} (≈ \$${(eqUSD / 1000).toStringAsFixed(1)}k USD/yr)'
                : 'Live FX Filter: ${CurrencyConverter.formatCompensation(minAmount: currentAmount, maxAmount: currentAmount, currency: selectedCur, period: _salaryPeriod)} (≈ \$${(eqUSD / 1000).toStringAsFixed(1)}k USD/yr · ${CurrencyConverter.formatCompensation(minAmount: eqINR, maxAmount: eqINR, currency: 'INR', period: 'yearly')})',
            style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600, color: AppColors.primary),
          ),
        ],
      ],
    );
  }

  Widget _buildAtsQuickToggles() {
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        FilterChip(
          label: const Text('Easy Apply Only', style: TextStyle(fontSize: 12)),
          selected: _easyApplyOnly,
          onSelected: (val) => setState(() => _easyApplyOnly = val),
        ),
        FilterChip(
          label: const Text('Tailored Docs Ready', style: TextStyle(fontSize: 12)),
          selected: _tailoredOnly,
          onSelected: (val) => setState(() => _tailoredOnly = val),
        ),
        FilterChip(
          label: const Text('Alert Criteria Met', style: TextStyle(fontSize: 12)),
          selected: _criteriaMetOnly,
          onSelected: (val) => setState(() => _criteriaMetOnly = val),
        ),
      ],
    );
  }

  Widget _buildFooterActions() {

    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 12),
      child: SizedBox(
        width: double.infinity,
        child: Wrap(
          alignment: WrapAlignment.spaceBetween,
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: 8,
          runSpacing: 8,
          children: [
            TextButton.icon(
              onPressed: _handleReset,
              icon: const Icon(Icons.refresh, size: 16),
              label: const Text('Reset All Defaults'),
              style: TextButton.styleFrom(
                foregroundColor: AppColors.onSurfaceVariant,
              ),
            ),
            ElevatedButton(
              onPressed: _handleApply,
              style: ElevatedButton.styleFrom(
                backgroundColor: AppColors.primary,
                foregroundColor: Colors.white,
                padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 12),
                shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
              ),
              child: const Text('Apply Filters', style: TextStyle(fontWeight: FontWeight.w700)),
            ),
          ],
        ),
      ),
    );
  }
}
