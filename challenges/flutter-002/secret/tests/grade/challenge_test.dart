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

/// Types [note] into the row's note field one key at a time, the way a
/// person does: each key goes in at the caret, and the field is not
/// tapped again between keys.
Future<void> typeNote(WidgetTester tester, Finder row, String note) async {
  await tester.showKeyboard(inRow(row, find.byType(TextField)));
  for (final key in note.split('')) {
    final value = tester.widget<EditableText>(inRow(row, find.byType(EditableText))).controller.value;
    expect(value.selection.isValid, isTrue, reason: 'the caret stays in the note being typed');
    tester.testTextInput.updateEditingValue(TextEditingValue(
      text: value.selection.textBefore(value.text) + key + value.selection.textAfter(value.text),
      selection: TextSelection.collapsed(offset: value.selection.start + key.length),
    ));
    await tester.pump();
  }
  await tester.pumpAndSettle();
}

/// Rows called [names] are shown in this order, top to bottom.
void expectOrder(WidgetTester tester, List<String> names) {
  final tops = [for (final name in names) tester.getTopLeft(row(name)).dy];
  for (var i = 1; i < names.length; i++) {
    expect(tops[i], greaterThan(tops[i - 1]), reason: '${names[i - 1]} above ${names[i]}');
  }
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

  testWidgets('ticking a row while sorted by name ticks that item', (tester) async {
    await start(tester);
    for (final name in ['Milk', 'Bread', 'Eggs']) {
      await add(tester, name);
    }
    await tapText(tester, 'Name');
    await tick(tester, row('Milk'));

    expect(isTicked(tester, row('Milk')), isTrue);
    expect(isTicked(tester, row('Bread')), isFalse);
    expect(isTicked(tester, row('Eggs')), isFalse);

    await tick(tester, row('Bread'));
    await tick(tester, row('Milk'));
    await tapText(tester, 'Added');
    expect(isTicked(tester, row('Milk')), isFalse);
    expect(isTicked(tester, row('Bread')), isTrue);
    expect(isTicked(tester, row('Eggs')), isFalse);
  });

  testWidgets('plus and minus change the item on their row while sorted by aisle', (tester) async {
    await start(tester);
    for (final name in ['Milk', 'Apples', 'Bread']) {
      await add(tester, name);
    }
    await tapText(tester, 'Aisle');
    await press(tester, row('Milk'), 'More');
    await press(tester, row('Milk'), 'More');
    await press(tester, row('Bread'), 'More');
    await press(tester, row('Milk'), 'Fewer');

    expectQuantity(row('Milk'), 2);
    expectQuantity(row('Apples'), 1);
    expectQuantity(row('Bread'), 2);
    await tapText(tester, 'Added');
    expectQuantity(row('Milk'), 2);
    expectQuantity(row('Apples'), 1);
    expectQuantity(row('Bread'), 2);
  });

  testWidgets('a note typed while sorted belongs to the item on that row', (tester) async {
    await start(tester);
    for (final name in ['Milk', 'Bread', 'Eggs']) {
      await add(tester, name);
    }
    await tapText(tester, 'Name');
    await typeNote(tester, row('Milk'), 'semi-skimmed');
    expectNotes(tester, {'Milk': 'semi-skimmed', 'Bread': '', 'Eggs': ''});

    await tapText(tester, 'Added');
    expectNotes(tester, {'Milk': 'semi-skimmed', 'Bread': '', 'Eggs': ''});
    await tapText(tester, 'Aisle');
    expectNotes(tester, {'Milk': 'semi-skimmed', 'Bread': '', 'Eggs': ''});
  });

  testWidgets('notes follow their items through every sort order', (tester) async {
    await start(tester);
    const notes = {
      'Milk': '2 litres', 'Bread': 'sliced', 'Apples': 'green', 'Eggs': 'free range', 'Lettuce': 'iceberg',
    };
    const orders = {
      'Name': ['Apples', 'Bread', 'Eggs', 'Lettuce', 'Milk'],
      'Aisle': ['Apples', 'Lettuce', 'Bread', 'Eggs', 'Milk'],
      'Added': ['Milk', 'Bread', 'Apples', 'Eggs', 'Lettuce'],
    };
    await addWithNotes(tester, notes);
    for (final order in ['Name', 'Aisle', 'Added', 'Aisle', 'Name']) {
      await tapText(tester, order);
      expectOrder(tester, orders[order]!);
      expectNotes(tester, notes);
    }
  });

  testWidgets('notes follow their items when ticked rows are hidden and shown again', (tester) async {
    await start(tester);
    await addWithNotes(tester, {'Milk': '2 litres', 'Bread': 'sliced', 'Eggs': 'free range'});
    await tick(tester, row('Milk'));
    await tapText(tester, 'Hide ticked');

    expect(find.text('Milk'), findsNothing);
    expectNotes(tester, {'Bread': 'sliced', 'Eggs': 'free range'});
    await tick(tester, row('Bread'));
    expectNotes(tester, {'Eggs': 'free range'});
    await tapText(tester, 'Hide ticked');
    expectNotes(tester, {'Milk': '2 litres', 'Bread': 'sliced', 'Eggs': 'free range'});
  });

  testWidgets('two items with the same name keep their own notes', (tester) async {
    await start(tester);
    for (final name in ['Apples', 'Apples', 'Bread']) {
      await add(tester, name);
    }
    await writeNote(tester, row('Apples', 0), 'for pie');
    await writeNote(tester, row('Apples', 1), 'for lunches');
    await writeNote(tester, row('Bread'), 'wholemeal');
    await press(tester, row('Apples', 0), 'Remove');

    expect(find.text('Apples'), findsOneWidget);
    expectNotes(tester, {'Apples': 'for lunches', 'Bread': 'wholemeal'});
    await tapText(tester, 'Name');
    expectNotes(tester, {'Apples': 'for lunches', 'Bread': 'wholemeal'});
  });

  testWidgets('controls on one of two same-name rows change only that one', (tester) async {
    await start(tester);
    for (final name in ['Apples', 'Apples', 'Bread']) {
      await add(tester, name);
    }
    await tick(tester, row('Apples', 0));
    await press(tester, row('Apples', 1), 'More');

    expect(isTicked(tester, row('Apples', 0)), isTrue);
    expect(isTicked(tester, row('Apples', 1)), isFalse);
    expectQuantity(row('Apples', 0), 1);
    expectQuantity(row('Apples', 1), 2);

    await tapText(tester, 'Hide ticked');
    expect(find.text('Apples'), findsOneWidget);
    await press(tester, row('Apples'), 'Remove');
    await tapText(tester, 'Hide ticked');
    expect(find.text('Apples'), findsOneWidget);
    expect(isTicked(tester, row('Apples')), isTrue);
    expectQuantity(row('Apples'), 1);
  });

  testWidgets('removing a row while sorted by name removes that item and no note moves', (tester) async {
    await start(tester);
    await addWithNotes(tester, {'Milk': '2 litres', 'Bread': 'sliced', 'Eggs': 'free range'});
    await tapText(tester, 'Name');
    await press(tester, row('Milk'), 'Remove');

    expect(find.text('Milk'), findsNothing);
    expectNotes(tester, {'Bread': 'sliced', 'Eggs': 'free range'});
    await tapText(tester, 'Added');
    expect(find.text('Milk'), findsNothing);
    expectNotes(tester, {'Bread': 'sliced', 'Eggs': 'free range'});
    await tapText(tester, 'Name');
    await press(tester, row('Eggs'), 'Remove');
    expect(find.text('Eggs'), findsNothing);
    expectNotes(tester, {'Bread': 'sliced'});
  });

  testWidgets('after a removal, every control changes the item on its row', (tester) async {
    await start(tester);
    for (final name in ['Milk', 'Bread', 'Eggs', 'Apples']) {
      await add(tester, name);
    }
    await press(tester, row('Bread'), 'Remove');
    await tick(tester, row('Eggs'));
    await press(tester, row('Apples'), 'More');
    await writeNote(tester, row('Apples'), 'green');

    expect(find.text('Bread'), findsNothing);
    expect(isTicked(tester, row('Milk')), isFalse);
    expect(isTicked(tester, row('Eggs')), isTrue);
    expect(isTicked(tester, row('Apples')), isFalse);
    expectQuantity(row('Eggs'), 1);
    expectQuantity(row('Apples'), 2);
    await tapText(tester, 'Name');
    expect(isTicked(tester, row('Eggs')), isTrue);
    expect(isTicked(tester, row('Apples')), isFalse);
    expectQuantity(row('Milk'), 1);
    expectQuantity(row('Apples'), 2);
    expectNotes(tester, {'Apples': 'green', 'Eggs': '', 'Milk': ''});
  });
}
