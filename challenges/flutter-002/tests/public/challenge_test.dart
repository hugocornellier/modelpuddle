import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shopping_list/main.dart';

// A tall window so every row is built and on screen.
Future<void> start(WidgetTester tester) async {
  tester.view.physicalSize = const Size(800, 1400);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(const BasketApp());
}

Future<void> add(WidgetTester tester, String name) async {
  await tester.enterText(find.widgetWithText(TextField, 'Add an item'), name);
  await tester.tap(find.text('Add'));
  await tester.pumpAndSettle();
}

Future<void> tapText(WidgetTester tester, String text) async {
  await tester.tap(find.text(text));
  await tester.pumpAndSettle();
}

/// The [nth] row (top to bottom) whose item is called [name].
Finder row(String name, [int nth = 0]) =>
    find.ancestor(of: find.text(name), matching: find.byType(ListTile)).at(nth);

Finder inRow(Finder row, Finder what) =>
    find.descendant(of: row, matching: what);

Future<void> tick(WidgetTester tester, Finder row) async {
  await tester.tap(inRow(row, find.byType(Checkbox)));
  await tester.pumpAndSettle();
}

Future<void> press(WidgetTester tester, Finder row, String tooltip) async {
  await tester.tap(inRow(row, find.byTooltip(tooltip)));
  await tester.pumpAndSettle();
}

Future<void> writeNote(WidgetTester tester, Finder row, String note) async {
  await tester.enterText(inRow(row, find.byType(TextField)), note);
  await tester.pumpAndSettle();
}

bool isTicked(WidgetTester tester, Finder row) =>
    tester.widget<Checkbox>(inRow(row, find.byType(Checkbox))).value!;

String noteOf(WidgetTester tester, Finder row) =>
    tester.widget<EditableText>(inRow(row, find.byType(EditableText))).controller.text;

void expectQuantity(Finder row, int quantity) =>
    expect(inRow(row, find.text('$quantity')), findsOneWidget);

Future<void> addWithNotes(WidgetTester tester, Map<String, String> notes) async {
  for (final name in notes.keys) {
    await add(tester, name);
  }
  for (final entry in notes.entries) {
    await writeNote(tester, row(entry.key), entry.value);
  }
}

void expectNotes(WidgetTester tester, Map<String, String> notes) {
  for (final entry in notes.entries) {
    expect(row(entry.key), findsOneWidget, reason: entry.key);
    expect(noteOf(tester, row(entry.key)), entry.value, reason: entry.key);
  }
}

void main() {
  testWidgets('with Hide ticked on, the bin removes the item on its row', (tester) async {
    await start(tester);
    for (final name in ['Milk', 'Bread', 'Eggs']) {
      await add(tester, name);
    }
    await tick(tester, row('Milk'));
    await tapText(tester, 'Hide ticked');
    await press(tester, row('Eggs'), 'Remove');

    expect(find.text('Eggs'), findsNothing);
    expect(row('Bread'), findsOneWidget);
    await tapText(tester, 'Hide ticked');
    expect(row('Milk'), findsOneWidget);
    expect(row('Bread'), findsOneWidget);
    expect(find.text('Eggs'), findsNothing);
  });

  testWidgets('a note stays with its item when a row above it is removed', (tester) async {
    await start(tester);
    await addWithNotes(tester, {'Milk': '2 litres', 'Bread': 'sliced', 'Eggs': 'free range'});
    await press(tester, row('Bread'), 'Remove');

    expect(find.text('Bread'), findsNothing);
    expectNotes(tester, {'Milk': '2 litres', 'Eggs': 'free range'});
  });
}
