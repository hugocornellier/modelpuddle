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
}
