import 'package:flutter/material.dart';
import 'package:flutter_dotenv/flutter_dotenv.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/profile.dart';
import 'package:flutter_app/preferences.dart';

void main() {
  setUpAll(() {
    dotenv.loadFromString(envString: 'API_BASE_URL=http://localhost:8080');
  });

  group('Version details rendering tests', () {
    testWidgets('ProfilePage renders app information section', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: ProfilePage(),
        ),
      );

      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      expect(find.text('APP INFORMATION'), findsOneWidget);
      expect(find.text('Application Version'), findsOneWidget);
      expect(find.text('Platform & Environment'), findsOneWidget);
    });

    testWidgets('SetPreferencesScreen renders app version section', (tester) async {
      tester.view.physicalSize = const Size(1200, 2400);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: SetPreferencesScreen(),
        ),
      );

      await tester.pump();
      await tester.ensureVisible(find.text('Overleaf & App'));
      await tester.tap(find.text('Overleaf & App'));
      await tester.pumpAndSettle();

      expect(find.text('App Version & Environment'), findsOneWidget);
      expect(find.text('Platform'), findsOneWidget);
    });

    testWidgets('ProfilePage renders documents section matching full alignment width', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: ProfilePage(
            initialProfileData: {
              'full_name': 'Dhruv Dev',
              'primary_email': 'dhruv@example.com',
            },
            initialPreferencesData: {
              'target_roles': ['Backend Engineer'],
            },
          ),
        ),
      );

      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      final matchingSetupFinder = find.ancestor(
        of: find.text('Matching Setup'),
        matching: find.byType(Container),
      ).first;
      final documentsContainerFinder = find.ancestor(
        of: find.byType(CircularProgressIndicator),
        matching: find.byType(Container),
      ).first;

      final matchingSetupWidth = tester.getSize(matchingSetupFinder).width;
      final documentsContainerWidth = tester.getSize(documentsContainerFinder).width;
      expect(documentsContainerWidth, equals(matchingSetupWidth));
    });

    testWidgets('ProfilePage hides full custom prompt body and shows configured summary', (tester) async {
      tester.view.physicalSize = const Size(1200, 1800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: ProfilePage(
            initialProfileData: {
              'full_name': 'Dhruv Dev',
              'primary_email': 'dhruv@example.com',
            },
            initialPreferencesData: {
              'custom_matching_prompt': '1. TECH & SKILL FILTER (STRICT)\nSECRET LONG PROMPT BODY',
            },
          ),
        ),
      );

      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      expect(find.text('Configured (edit in Preferences)'), findsOneWidget);
      expect(find.textContaining('SECRET LONG PROMPT BODY'), findsNothing);
    });

    testWidgets('SetPreferencesScreen renders multi-currency selector and period when salary minimum is enabled', (tester) async {
      tester.view.physicalSize = const Size(1200, 3200);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: SetPreferencesScreen(),
        ),
      );

      await tester.pump();
      await tester.ensureVisible(find.text('Comp & Alerts'));
      await tester.tap(find.text('Comp & Alerts'));
      await tester.pumpAndSettle();

      final salarySwitchFinder = find.descendant(
        of: find.ancestor(
          of: find.text('ANY SALARY / NO MINIMUM'),
          matching: find.byType(Row),
        ),
        matching: find.byType(Switch),
      );
      expect(salarySwitchFinder, findsOneWidget);

      await tester.ensureVisible(salarySwitchFinder);
      await tester.tap(salarySwitchFinder);
      await tester.pumpAndSettle();

      expect(find.text('Currency'), findsOneWidget);
      expect(find.text('Pay Period'), findsOneWidget);
      expect(find.textContaining('USD'), findsWidgets);
    });

    testWidgets('SetPreferencesScreen renders Custom AI Matching Prompt and Dealbreakers on initial tab', (tester) async {
      tester.view.physicalSize = const Size(1200, 3200);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: SetPreferencesScreen(),
        ),
      );

      await tester.pumpAndSettle();

      expect(find.text('Custom AI Matching Prompt'), findsOneWidget);
      expect(find.text('Strictness & AI Feedback Calibration'), findsOneWidget);
      expect(find.text('Dealbreakers (Hard Exclusions)'), findsOneWidget);
    });

    testWidgets('SetPreferencesScreen renders Notification Evaluation Mode chips when match notifications enabled', (tester) async {
      tester.view.physicalSize = const Size(1200, 3600);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() => tester.view.resetPhysicalSize());

      await tester.pumpWidget(
        const MaterialApp(
          home: SetPreferencesScreen(),
        ),
      );

      await tester.pump();
      await tester.ensureVisible(find.text('Comp & Alerts'));
      await tester.tap(find.text('Comp & Alerts'));
      await tester.pumpAndSettle();

      final notifSwitchFinder = find.descendant(
        of: find.ancestor(
          of: find.text('NOTIFY ON HIGH MATCHES'),
          matching: find.byType(Row),
        ),
        matching: find.byType(Switch),
      );
      expect(notifSwitchFinder, findsOneWidget);

      await tester.ensureVisible(notifSwitchFinder);
      await tester.tap(notifSwitchFinder);
      await tester.pumpAndSettle();

      expect(find.text('NOTIFICATION EVALUATION MODE'), findsOneWidget);
      expect(find.text('Both (Score & Prompt)'), findsOneWidget);
      expect(find.text('Match Score Only'), findsOneWidget);
      expect(find.text('Custom Prompt Only'), findsOneWidget);
      expect(find.text('Either (Score or Prompt)'), findsOneWidget);

      await tester.ensureVisible(find.text('Custom Prompt Only'));
      await tester.tap(find.text('Custom Prompt Only'));
      await tester.pumpAndSettle();

      expect(
        find.text('Alerts when custom prompt criteria is satisfied, ignoring numeric score threshold.'),
        findsOneWidget,
      );
    });
  });
}
