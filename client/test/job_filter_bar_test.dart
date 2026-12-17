import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/models/job_filter_state.dart';
import 'package:flutter_app/widgets/job_filter_bar.dart';
import 'package:flutter_app/widgets/job_filter_dialog.dart';

void main() {
  group('JobFilterBar widget tests', () {
    testWidgets('renders all primary filter chips', (tester) async {
      const defaultState = JobFilterState();
      var dialogOpened = false;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobFilterBar(
              filterState: defaultState,
              onFilterChanged: (_) {},
              onOpenFilterDialog: () => dialogOpened = true,
            ),
          ),
        ),
      );

      expect(find.text('All Filters'), findsOneWidget);
      expect(find.text('All Sources'), findsOneWidget);
      expect(find.text('Sort: Score ↓'), findsOneWidget);
      expect(find.text('All Jobs'), findsOneWidget);
      expect(find.text('All Scores'), findsOneWidget);

      await tester.tap(find.text('All Filters'));
      await tester.pump();
      expect(dialogOpened, isTrue);
    });

    testWidgets('allows selecting a source directly from the starting bar without opening filter dialog', (tester) async {
      const defaultState = JobFilterState();
      JobFilterState? updatedState;
      var dialogOpened = false;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobFilterBar(
              filterState: defaultState,
              onFilterChanged: (state) => updatedState = state,
              onOpenFilterDialog: () => dialogOpened = true,
            ),
          ),
        ),
      );

      expect(find.text('All Sources'), findsOneWidget);
      await tester.tap(find.text('All Sources'));
      await tester.pumpAndSettle();

      expect(find.text('LinkedIn'), findsOneWidget);
      expect(find.text('Indeed'), findsOneWidget);
      expect(find.text('Google Careers'), findsOneWidget);

      await tester.tap(find.text('LinkedIn'));
      await tester.pumpAndSettle();

      expect(updatedState, isNotNull);
      expect(updatedState!.source, equals('linkedin'));
      expect(dialogOpened, isFalse);
    });

    testWidgets('renders active count and reset chip when filter is modified', (tester) async {
      final modifiedState = const JobFilterState().copyWith(
        matchScope: 'matched_only',
        minScore: 80,
      );
      JobFilterState? updatedState;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobFilterBar(
              filterState: modifiedState,
              onFilterChanged: (state) => updatedState = state,
              onOpenFilterDialog: () {},
            ),
          ),
        ),
      );

      expect(find.text('Filters (2)'), findsOneWidget);
      expect(find.text('Reset'), findsOneWidget);

      await tester.ensureVisible(find.text('Reset'));
      await tester.pumpAndSettle();

      await tester.tap(find.text('Reset'));
      await tester.pump();
      expect(updatedState, isNotNull);
      expect(updatedState!.isDefault, isTrue);
    });

    testWidgets('renders right scroll chevron when content overflows horizontally', (tester) async {
      const defaultState = JobFilterState();

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SizedBox(
              width: 320,
              child: JobFilterBar(
                filterState: defaultState,
                onFilterChanged: (_) {},
                onOpenFilterDialog: () {},
              ),
            ),
          ),
        ),
      );

      await tester.pumpAndSettle();

      expect(find.byIcon(Icons.chevron_right), findsOneWidget);
      final chipCenterY = tester.getRect(find.text('All Filters')).center.dy;
      final rightArrowCenterY = tester.getRect(find.byIcon(Icons.chevron_right)).center.dy;
      expect((rightArrowCenterY - chipCenterY).abs(), lessThanOrEqualTo(2.0));

      await tester.tap(find.byIcon(Icons.chevron_right));
      await tester.pumpAndSettle();

      expect(find.byIcon(Icons.chevron_left), findsOneWidget);
      final leftArrowCenterY = tester.getRect(find.byIcon(Icons.chevron_left)).center.dy;
      expect((leftArrowCenterY - chipCenterY).abs(), lessThanOrEqualTo(2.0));
    });

    testWidgets('opens filter dropdown below chip bar without hiding chips and supports currency toggle', (tester) async {
      const defaultState = JobFilterState();
      String? selectedDisplayCur;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: JobFilterBar(
              filterState: defaultState,
              onFilterChanged: (_) {},
              onOpenFilterDialog: () {},
              displayCurrency: 'ORIGINAL',
              onDisplayCurrencyChanged: (cur) => selectedDisplayCur = cur,
            ),
          ),
        ),
      );

      final chipRect = tester.getRect(find.text('All Sources'));
      await tester.tap(find.text('All Sources'));
      await tester.pumpAndSettle();

      final menuItemRect = tester.getRect(find.text('LinkedIn'));
      expect(menuItemRect.top, greaterThanOrEqualTo(chipRect.bottom));

      await tester.tap(find.text('LinkedIn'));
      await tester.pumpAndSettle();

      await tester.ensureVisible(find.text('Currency: Original'));
      await tester.tap(find.text('Currency: Original'));
      await tester.pumpAndSettle();

      await tester.tap(find.text('INR (₹)'));
      await tester.pumpAndSettle();

      expect(selectedDisplayCur, equals('INR'));
    });

    testWidgets('JobFilterDialog allows typing a currency code in Filter Currency', (tester) async {
      JobFilterState? applied;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SizedBox(
              height: 700,
              width: 560,
              child: JobFilterDialog(
                initialFilterState: const JobFilterState(),
                fxRates: const {'USD': 1.0, 'INR': 85.0, 'EUR': 0.92},
                onApply: (s) => applied = s,
              ),
            ),
          ),
        ),
      );

      final currencyField = find.descendant(
        of: find.byType(DropdownMenu<String>),
        matching: find.byType(TextField),
      );
      await tester.ensureVisible(currencyField);
      await tester.enterText(currencyField, 'INR');
      await tester.pumpAndSettle();

      await tester.tap(find.text('Apply Filters'));
      await tester.pumpAndSettle();

      expect(applied, isNotNull);
      expect(applied!.salaryCurrency, equals('INR'));
    });
  });
}
