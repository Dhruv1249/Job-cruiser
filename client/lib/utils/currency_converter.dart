import '../models/job.dart';

/// Formatted compensation output with conversion state metadata.
class CurrencyDisplayResult {
  const CurrencyDisplayResult({
    required this.text,
    required this.originalText,
    required this.effectiveCurrency,
    required this.isConverted,
  });

  final String text;
  final String originalText;
  final String effectiveCurrency;
  final bool isConverted;
}

/// Converts and formats compensation amounts across currencies and pay periods on the client.
class CurrencyConverter {
  static const List<String> popularCurrencies = [
    'USD',
    'INR',
    'EUR',
    'GBP',
    'CAD',
    'SGD',
    'AUD',
    'JPY',
    'AED',
    'CHF',
  ];

  static const List<String> supportedPeriods = [
    'yearly',
    'monthly',
    'stipend',
    'hourly',
    'weekly',
    'daily',
  ];

  static const Map<String, double> defaultFallbackRates = {
    'USD': 1.0,
    'INR': 85.0,
    'EUR': 0.92,
    'GBP': 0.79,
    'CAD': 1.38,
    'SGD': 1.34,
    'AUD': 1.53,
    'JPY': 152.0,
    'AED': 3.67,
    'CHF': 0.88,
    'SEK': 10.6,
    'PLN': 4.0,
  };

  /// Returns ordered currency codes starting with popular choices followed by sorted remaining FX keys.
  static List<String> availableCurrencies(Map<String, double> rates) {
    final normalizedKeys = <String>{
      ...popularCurrencies,
      ...rates.keys.map((k) => k.toUpperCase().trim()).where((k) => k.isNotEmpty),
    };
    final ordered = <String>[];
    for (final code in popularCurrencies) {
      if (normalizedKeys.contains(code)) {
        ordered.add(code);
      }
    }
    final remaining = normalizedKeys.where((c) => !popularCurrencies.contains(c)).toList()..sort();
    ordered.addAll(remaining);
    return ordered;
  }

  /// Resolves the currency symbol prefix for compact UI display.
  static String currencySymbol(String currencyCode) {
    final clean = currencyCode.toUpperCase().trim();
    switch (clean) {
      case 'INR':
        return '₹';
      case 'USD':
      case '':
        return '\$';
      case 'EUR':
        return '€';
      case 'GBP':
        return '£';
      case 'CAD':
        return 'CA\$';
      case 'AUD':
        return 'A\$';
      case 'SGD':
        return 'S\$';
      default:
        return '$clean ';
    }
  }

  /// Returns the annualized multiplier for a given pay period label.
  static double annualMultiplier(String? period) {
    final clean = (period ?? 'yearly').toLowerCase().trim();
    switch (clean) {
      case 'hourly':
      case 'hour':
      case 'hr':
        return 2080.0;
      case 'daily':
      case 'day':
      case 'per_day':
      case 'per day':
        return 260.0;
      case 'weekly':
      case 'week':
      case 'wk':
        return 52.0;
      case 'monthly':
      case 'month':
      case 'mo':
      case 'stipend':
        return 12.0;
      default:
        return 1.0;
    }
  }

  /// Annualizes an amount expressed in the provided pay period.
  static double annualizeAmount(double amount, String? period) {
    if (amount <= 0) return 0;
    return amount * annualMultiplier(period);
  }

  /// Converts an annualized figure into the equivalent amount per target pay period.
  static double deannualizeAmount(double annualAmount, String? period) {
    if (annualAmount <= 0) return 0;
    return annualAmount / annualMultiplier(period);
  }

  /// Converts a monetary amount between two ISO currencies using USD-pivoted FX rates.
  static double convertAmount({
    required double amount,
    required String fromCurrency,
    required String toCurrency,
    required Map<String, double> rates,
  }) {
    if (amount <= 0) return 0;
    final src = fromCurrency.toUpperCase().trim().isEmpty ? 'USD' : fromCurrency.toUpperCase().trim();
    final dst = toCurrency.toUpperCase().trim().isEmpty ? 'USD' : toCurrency.toUpperCase().trim();
    if (src == dst) return amount;

    final effectiveRates = rates.isNotEmpty ? rates : defaultFallbackRates;
    final srcRate = effectiveRates[src] ?? defaultFallbackRates[src] ?? 1.0;
    final dstRate = effectiveRates[dst] ?? defaultFallbackRates[dst] ?? 1.0;
    if (srcRate <= 0 || dstRate <= 0) return amount;

    final usdAmount = amount / srcRate;
    return usdAmount * dstRate;
  }

  /// Converts compensation with currency and period directly into annualized USD.
  static double convertToAnnualUSD({
    required double amount,
    required String currency,
    String? period,
    required Map<String, double> rates,
  }) {
    if (amount <= 0) return 0;
    final annualLocal = annualizeAmount(amount, period);
    return convertAmount(
      amount: annualLocal,
      fromCurrency: currency,
      toCurrency: 'USD',
      rates: rates,
    );
  }

  /// Human-friendly display label for a pay period value.
  static String periodLabel(String? period) {
    switch ((period ?? 'yearly').toLowerCase().trim()) {
      case 'monthly':
      case 'month':
      case 'mo':
        return 'Monthly';
      case 'stipend':
        return 'Stipend (Mo)';
      case 'hourly':
      case 'hour':
      case 'hr':
        return 'Hourly';
      case 'weekly':
      case 'week':
      case 'wk':
        return 'Weekly';
      case 'daily':
      case 'day':
      case 'per_day':
      case 'per day':
        return 'Daily';
      default:
        return 'Yearly';
    }
  }

  /// Formats a numeric value showing up to 2 decimal places when non-integer while omitting '.00'.
  static String formatCleanNumber(double amount) {
    final rounded = (amount * 100).round() / 100.0;
    if ((rounded - rounded.roundToDouble()).abs() < 0.005) {
      return rounded.round().toString();
    }
    return rounded.toStringAsFixed(2).replaceFirst(RegExp(r'0$'), '');
  }

  /// Resolves a normalized pay period, inferring hourly/monthly/yearly from magnitude when missing.
  static String resolveEffectivePeriod({
    num? minAmount,
    num? maxAmount,
    required String currency,
    String? period,
  }) {
    final cleanPeriod = (period ?? '').toLowerCase().trim();
    if (cleanPeriod == 'hourly' || cleanPeriod == 'hour' || cleanPeriod == 'hr') {
      return 'hourly';
    }
    if (cleanPeriod == 'daily' || cleanPeriod == 'day' || cleanPeriod == 'per_day' || cleanPeriod == 'per day') {
      return 'daily';
    }
    if (cleanPeriod == 'weekly' || cleanPeriod == 'week' || cleanPeriod == 'wk') {
      return 'weekly';
    }
    if (cleanPeriod == 'stipend') {
      return 'stipend';
    }
    if (cleanPeriod == 'monthly' || cleanPeriod == 'month' || cleanPeriod == 'mo') {
      return 'monthly';
    }
    if (cleanPeriod == 'yearly' || cleanPeriod == 'annual' || cleanPeriod == 'annum' || cleanPeriod == 'yr') {
      return 'yearly';
    }

    final cleanCurrency = currency.toUpperCase().trim();
    final refVal = (maxAmount != null && maxAmount > 0) ? maxAmount : (minAmount ?? 0);
    if (refVal <= 0) {
      return 'yearly';
    }
    if (cleanCurrency == 'INR') {
      if (refVal <= 2500) return 'hourly';
      if (refVal < 200000) return 'monthly';
      return 'yearly';
    }
    if (const {'USD', 'EUR', 'GBP', 'CAD', 'AUD', 'SGD', 'CHF'}.contains(cleanCurrency)) {
      if (refVal <= 300) return 'hourly';
      if (refVal <= 15000) return 'monthly';
      return 'yearly';
    }
    return 'yearly';
  }

  /// Formats a single amount or min-max salary range in a specific currency and pay period.
  static String formatCompensation({
    num? minAmount,
    num? maxAmount,
    required String currency,
    String? period,
  }) {
    final minVal = minAmount?.toDouble();
    final maxVal = maxAmount?.toDouble();
    if ((minVal == null || minVal <= 0) && (maxVal == null || maxVal <= 0)) {
      return '';
    }

    final cleanCurrency = currency.toUpperCase().trim().isEmpty ? 'USD' : currency.toUpperCase().trim();
    final symbol = currencySymbol(cleanCurrency);
    final effectivePeriod = resolveEffectivePeriod(
      minAmount: minVal,
      maxAmount: maxVal,
      currency: cleanCurrency,
      period: period,
    );
    final isStipend = effectivePeriod == 'stipend';
    final isMonthly = effectivePeriod == 'monthly';
    final isHourly = effectivePeriod == 'hourly';
    final isWeekly = effectivePeriod == 'weekly';
    final isDaily = effectivePeriod == 'daily';
    final isSubAnnual = isStipend || isMonthly || isHourly || isWeekly || isDaily;

    String formatSingle(double amount) {
      if (cleanCurrency == 'INR') {
        if (!isSubAnnual && amount >= 10000000) {
          final cr = amount / 10000000;
          return '$symbol${formatCleanNumber(cr)} Cr';
        }
        if (!isSubAnnual && amount >= 100000) {
          final lpa = amount / 100000;
          final str = lpa % 1 == 0 ? lpa.toInt().toString() : lpa.toStringAsFixed(1);
          return '$symbol$str LPA';
        }
        if (amount >= 1000) {
          final kVal = amount / 1000;
          final str = kVal % 1 == 0 ? kVal.toInt().toString() : kVal.toStringAsFixed(1);
          return '$symbol${str}k';
        }
        return '$symbol${formatCleanNumber(amount)}';
      }

      if (isHourly || isDaily) {
        return '$symbol${formatCleanNumber(amount)}';
      }

      if (amount >= 1000000) {
        final mVal = amount / 1000000;
        return '$symbol${formatCleanNumber(mVal)}M';
      }
      if (amount >= 1000) {
        final kVal = amount / 1000;
        final str = kVal % 1 == 0 ? kVal.toInt().toString() : kVal.toStringAsFixed(1);
        return '$symbol${str}k';
      }
      return '$symbol${formatCleanNumber(amount)}';
    }

    String periodSuffix = '/yr';
    if (isHourly) {
      periodSuffix = '/hr';
    } else if (isDaily) {
      periodSuffix = '/day';
    } else if (isWeekly) {
      periodSuffix = '/wk';
    } else if (isStipend) {
      periodSuffix = '/stipend';
    } else if (isMonthly) {
      periodSuffix = '/mo';
    }

    if (minVal != null && minVal > 0 && maxVal != null && maxVal > 0) {
      if ((minVal - maxVal).abs() < 0.005) {
        final formatted = formatSingle(minVal);
        if (formatted.endsWith('LPA') || formatted.endsWith('Cr') || periodSuffix.isEmpty) {
          return formatted;
        }
        return '$formatted$periodSuffix';
      }

      final formattedMin = formatSingle(minVal);
      final formattedMax = formatSingle(maxVal);
      if (fMinEndsLpa(formattedMin, formattedMax)) {
        final minNum = formattedMin.replaceAll(' LPA', '');
        return '$minNum - $formattedMax';
      }
      if (formattedMin.endsWith('Cr') || formattedMax.endsWith('Cr')) {
        return '$formattedMin - $formattedMax';
      }
      return '$formattedMin - $formattedMax$periodSuffix';
    }

    if (minVal != null && minVal > 0) {
      final formatted = formatSingle(minVal);
      if (formatted.endsWith('LPA') || formatted.endsWith('Cr') || periodSuffix.isEmpty) {
        return '$formatted+';
      }
      return '$formatted+$periodSuffix';
    }

    if (maxVal != null && maxVal > 0) {
      final formatted = formatSingle(maxVal);
      if (formatted.endsWith('LPA') || formatted.endsWith('Cr') || periodSuffix.isEmpty) {
        return 'Up to $formatted';
      }
      return 'Up to $formatted$periodSuffix';
    }

    return '';
  }

  static bool fMinEndsLpa(String minStr, String maxStr) => minStr.endsWith('LPA') && maxStr.endsWith('LPA');

  /// Formats a job salary in either its original currency or converted on the fly into [targetCurrency].
  static CurrencyDisplayResult formatJobSalary({
    required num? salaryMin,
    required num? salaryMax,
    required String originalCurrency,
    String? salaryPeriod,
    String? targetCurrency,
    required Map<String, double> rates,
  }) {
    final origCode = originalCurrency.toUpperCase().trim().isEmpty ? 'USD' : originalCurrency.toUpperCase().trim();
    final origText = formatCompensation(
      minAmount: salaryMin,
      maxAmount: salaryMax,
      currency: origCode,
      period: salaryPeriod,
    );
    if (origText.isEmpty) {
      return CurrencyDisplayResult(
        text: '',
        originalText: '',
        effectiveCurrency: origCode,
        isConverted: false,
      );
    }

    final cleanTarget = (targetCurrency ?? 'ORIGINAL').toUpperCase().trim();
    if (cleanTarget.isEmpty || cleanTarget == 'ORIGINAL' || cleanTarget == origCode) {
      return CurrencyDisplayResult(
        text: origText,
        originalText: origText,
        effectiveCurrency: origCode,
        isConverted: false,
      );
    }

    final effectivePeriod = resolveEffectivePeriod(
      minAmount: salaryMin,
      maxAmount: salaryMax,
      currency: origCode,
      period: salaryPeriod,
    );

    double? convertPreservingPrecision(num? amount) {
      if (amount == null || amount <= 0) return null;
      final converted = convertAmount(
        amount: amount.toDouble(),
        fromCurrency: origCode,
        toCurrency: cleanTarget,
        rates: rates,
      );
      if (effectivePeriod == 'hourly' || effectivePeriod == 'daily') {
        return (converted * 100).round() / 100.0;
      }
      return converted.roundToDouble();
    }

    final convertedMin = convertPreservingPrecision(salaryMin);
    final convertedMax = convertPreservingPrecision(salaryMax);

    final convertedText = formatCompensation(
      minAmount: convertedMin,
      maxAmount: convertedMax,
      currency: cleanTarget,
      period: effectivePeriod,
    );

    return CurrencyDisplayResult(
      text: convertedText.isEmpty ? origText : '≈ $convertedText',
      originalText: origText,
      effectiveCurrency: cleanTarget,
      isConverted: true,
    );
  }

  /// Cycles a job's currency display with one click across Original, INR, and USD.
  static String nextQuickToggleCurrency({
    required String currentDisplayCurrency,
    required String jobOriginalCurrency,
  }) {
    final orig = jobOriginalCurrency.toUpperCase().trim().isEmpty ? 'USD' : jobOriginalCurrency.toUpperCase().trim();
    final current = currentDisplayCurrency.toUpperCase().trim();
    final sequence = <String>['ORIGINAL'];
    if (orig != 'INR') sequence.add('INR');
    if (orig != 'USD') sequence.add('USD');
    if (sequence.length == 1) {
      return 'ORIGINAL';
    }
    final idx = sequence.indexOf(current);
    if (idx == -1) {
      return sequence[1];
    }
    return sequence[(idx + 1) % sequence.length];
  }

  /// Computes effective annualized USD filter minimum from a [JobFilterState] or explicit inputs.
  static int effectiveAnnualUSDFromJob(MatchedJob job, Map<String, double> rates) {
    if (job.salaryMaxUSD != null && job.salaryMaxUSD! > 0) {
      return job.salaryMaxUSD!;
    }
    if (job.salaryMinUSD != null && job.salaryMinUSD! > 0) {
      return job.salaryMinUSD!;
    }
    final rawVal = (job.salaryMax != null && job.salaryMax! > 0) ? job.salaryMax : job.salaryMin;
    if (rawVal == null || rawVal <= 0) {
      return 0;
    }
    final effectivePeriod = resolveEffectivePeriod(
      minAmount: job.salaryMin,
      maxAmount: job.salaryMax,
      currency: job.currency,
      period: job.salaryPeriod,
    );
    return convertToAnnualUSD(
      amount: rawVal.toDouble(),
      currency: job.currency,
      period: effectivePeriod,
      rates: rates,
    ).round();
  }
}
