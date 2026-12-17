import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/models/job.dart';
import 'package:flutter_app/utils/currency_converter.dart';

void main() {
  const sampleRates = <String, double>{
    'USD': 1.0,
    'INR': 85.0,
    'EUR': 0.92,
    'GBP': 0.79,
  };

  group('CurrencyConverter', () {
    test('formats original currencies and periods accurately', () {
      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 1200000,
          maxAmount: 1800000,
          currency: 'INR',
          period: 'yearly',
        ),
        equals('₹12 - ₹18 LPA'),
      );

      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 25000,
          maxAmount: 25000,
          currency: 'INR',
          period: 'stipend',
        ),
        equals('₹25k/stipend'),
      );

      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 50,
          maxAmount: 70,
          currency: 'USD',
          period: 'hourly',
        ),
        equals('\$50 - \$70/hr'),
      );

      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 400,
          maxAmount: 400,
          currency: 'USD',
          period: 'daily',
        ),
        equals('\$400/day'),
      );
    });

    test('converts job salary on the fly preserving pay period', () {
      final resToINR = CurrencyConverter.formatJobSalary(
        salaryMin: 100000,
        salaryMax: 100000,
        originalCurrency: 'USD',
        salaryPeriod: 'yearly',
        targetCurrency: 'INR',
        rates: sampleRates,
      );
      expect(resToINR.isConverted, isTrue);
      expect(resToINR.effectiveCurrency, equals('INR'));
      expect(resToINR.originalText, equals('\$100k/yr'));
      expect(resToINR.text, contains('₹85'));

      final resHourlyInferred = CurrencyConverter.formatJobSalary(
        salaryMin: 50,
        salaryMax: 55,
        originalCurrency: 'USD',
        salaryPeriod: null,
        targetCurrency: 'INR',
        rates: sampleRates,
      );
      expect(resHourlyInferred.originalText, equals('\$50 - \$55/hr'));
      expect(resHourlyInferred.text, startsWith('≈ ₹'));
      expect(resHourlyInferred.text, endsWith('/hr'));

      final resStipendToUSD = CurrencyConverter.formatJobSalary(
        salaryMin: 42500,
        salaryMax: 42500,
        originalCurrency: 'INR',
        salaryPeriod: 'stipend',
        targetCurrency: 'USD',
        rates: sampleRates,
      );
      expect(resStipendToUSD.isConverted, isTrue);
      expect(resStipendToUSD.text, equals('≈ \$500/stipend'));
      expect(resStipendToUSD.originalText, equals('₹42.5k/stipend'));
    });

    test('cycles quick currency toggle cleanly across Original, INR, and USD', () {
      expect(
        CurrencyConverter.nextQuickToggleCurrency(
          currentDisplayCurrency: 'ORIGINAL',
          jobOriginalCurrency: 'USD',
        ),
        equals('INR'),
      );
      expect(
        CurrencyConverter.nextQuickToggleCurrency(
          currentDisplayCurrency: 'INR',
          jobOriginalCurrency: 'USD',
        ),
        equals('ORIGINAL'),
      );
      expect(
        CurrencyConverter.nextQuickToggleCurrency(
          currentDisplayCurrency: 'ORIGINAL',
          jobOriginalCurrency: 'EUR',
        ),
        equals('INR'),
      );
      expect(
        CurrencyConverter.nextQuickToggleCurrency(
          currentDisplayCurrency: 'INR',
          jobOriginalCurrency: 'EUR',
        ),
        equals('USD'),
      );
    });

    test('effectiveAnnualUSDFromJob computes fallback USD when precomputed columns absent', () {
      final legacyInrJob = MatchedJob(
        jobId: '1',
        title: 'Backend Engineer',
        company: 'Acme',
        location: 'Bengaluru, India',
        isRemote: false,
        source: 'linkedin',
        url: 'https://example.com',
        postedDate: '',
        scrapedAt: '',
        seniority: 'Mid',
        summary: '',
        rawDescription: '',
        matchScore: 85,
        matchReasoning: '',
        techStack: const [],
        isMatched: true,
        salaryMin: 1700000,
        salaryMax: 1700000,
        currency: 'INR',
        salaryPeriod: 'yearly',
      );

      expect(CurrencyConverter.effectiveAnnualUSDFromJob(legacyInrJob, sampleRates), equals(20000));
    });

    test('formats decimal compensation only when fractional part is non-zero (.00 omitted)', () {
      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 30.21,
          maxAmount: 41.62,
          currency: 'USD',
          period: 'hourly',
        ),
        equals('\$30.21 - \$41.62/hr'),
      );
      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 50.00,
          maxAmount: 50.00,
          currency: 'USD',
          period: 'hourly',
        ),
        equals('\$50/hr'),
      );
      expect(
        CurrencyConverter.formatCompensation(
          minAmount: 41.50,
          maxAmount: 45.00,
          currency: 'USD',
          period: 'hourly',
        ),
        equals('\$41.5 - \$45/hr'),
      );
    });
  });
}
