import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shopping_list/main.dart';

Future<void> add(WidgetTester tester, String text) async {
  await tester.enterText(find.byType(TextField), text);
  await tester.tap(find.text('Add'));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('added item appears in the list', (tester) async {
    await tester.pumpWidget(const ShoppingApp());
    await add(tester, 'milk');
    expect(find.widgetWithText(ListTile, 'milk'), findsOneWidget);
  });

  testWidgets('count updates after an add', (tester) async {
    await tester.pumpWidget(const ShoppingApp());
    expect(find.text('0 items'), findsOneWidget);
    await add(tester, 'bread');
    expect(find.text('1 item'), findsOneWidget);
  });

  testWidgets('several adds stay in order after later rebuilds', (tester) async {
    await tester.pumpWidget(const ShoppingApp());
    for (final item in ['milk', 'bread', 'eggs']) {
      await add(tester, item);
    }
    final labels = tester.widgetList<ListTile>(find.byType(ListTile))
        .map((tile) => (tile.title as Text).data).toList();
    expect(labels, ['milk', 'bread', 'eggs']);
    expect(find.text('3 items'), findsOneWidget);
  });

  testWidgets('field clears after every add', (tester) async {
    await tester.pumpWidget(const ShoppingApp());
    for (final item in ['milk', 'eggs']) {
      await add(tester, item);
      expect(tester.widget<TextField>(find.byType(TextField)).controller!.text, '');
    }
  });

  testWidgets('blank entries are ignored', (tester) async {
    await tester.pumpWidget(const ShoppingApp());
    await add(tester, '');
    await add(tester, '   ');
    expect(find.byType(ListTile), findsNothing);
    expect(find.text('0 items'), findsOneWidget);
  });

  testWidgets('trimmed items and plural counts survive another add', (tester) async {
    await tester.pumpWidget(const ShoppingApp());
    await add(tester, '  milk  ');
    expect(find.text('1 item'), findsOneWidget);
    await add(tester, 'bread');
    expect(find.widgetWithText(ListTile, 'milk'), findsOneWidget);
    expect(find.text('2 items'), findsOneWidget);
  });
}
