import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_app/widgets/app_popup_menu_button.dart';

void main() {
  group('AppPopupMenuButton Unified Animation Tests', () {
    testWidgets('animates menu card and items together in a single synchronized opacity layer', (tester) async {
      String? selectedValue;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Align(
              alignment: Alignment.topLeft,
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: AppPopupMenuButton<String>(
                  position: PopupMenuPosition.under,
                  offset: const Offset(0, 6),
                  onSelected: (val) => selectedValue = val,
                  itemBuilder: (context) => const [
                    PopupMenuItem(value: 'first', child: Text('First Option')),
                    PopupMenuItem(value: 'second', child: Text('Second Option')),
                    PopupMenuItem(value: 'third', child: Text('Third Option')),
                  ],
                  child: const Padding(
                    padding: EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                    child: Text('Open Menu'),
                  ),
                ),
              ),
            ),
          ),
        ),
      );

      final triggerRect = tester.getRect(find.text('Open Menu'));
      await tester.tap(find.text('Open Menu'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));

      final menuCardFinder = find.ancestor(
        of: find.text('First Option'),
        matching: find.byType(Material),
      ).first;
      final cardOpacity = tester.widget<Opacity>(
        find.ancestor(
          of: menuCardFinder,
          matching: find.byType(Opacity),
        ).first,
      );
      expect(cardOpacity.opacity, greaterThan(0.0));
      expect(cardOpacity.opacity, lessThan(1.0));

      final itemOpacities = find.ancestor(
        of: find.text('First Option'),
        matching: find.byType(Opacity),
      );
      expect(tester.widgetList<Opacity>(itemOpacities).length, equals(1));

      await tester.pumpAndSettle();

      final firstItemRect = tester.getRect(find.text('First Option'));
      expect(firstItemRect.top, greaterThanOrEqualTo(triggerRect.bottom));

      await tester.tap(find.text('Second Option'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 40));

      final closingOpacity = tester.widget<Opacity>(
        find.ancestor(
          of: find.text('Second Option'),
          matching: find.byType(Opacity),
        ).first,
      );
      expect(closingOpacity.opacity, lessThan(1.0));

      await tester.pumpAndSettle();
      expect(selectedValue, equals('second'));
      expect(find.text('First Option'), findsNothing);
    });

    testWidgets('does not open menu when disabled', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AppPopupMenuButton<String>(
              enabled: false,
              itemBuilder: (context) => const [
                PopupMenuItem(value: 'a', child: Text('Disabled Option')),
              ],
              child: const Text('Disabled Trigger'),
            ),
          ),
        ),
      );

      await tester.tap(find.text('Disabled Trigger'));
      await tester.pumpAndSettle();

      expect(find.text('Disabled Option'), findsNothing);
    });
  });
}
