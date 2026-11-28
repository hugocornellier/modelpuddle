import 'package:flutter_test/flutter_test.dart';
import 'package:tallysheet/tallysheet.dart';

const spending = [310, 275, 420, 380, 290, 515, 600, 330, 410, 365, 290, 700];
const months = 'B2 B3 B4 B5 B6 B7 B8 B9 B10 B11 B12 B13';

/// The budget from the ticket: income in B1, one month per row in B2:B13,
/// the total in B14, what is left in B15 and the savings rate in B17.
Sheet budget({bool rateTypedFirst = false}) {
  final sheet = Sheet()..set('B1', '52000');
  for (var i = 0; i < 12; i++) {
    sheet.set('B${i + 2}', '${spending[i]}');
  }
  sheet.set('B14', '=SUM(B2:B13)');
  if (rateTypedFirst) {
    sheet
      ..set('B17', '=B15/B1')
      ..set('B15', '=B1-B14');
  } else {
    sheet
      ..set('B15', '=B1-B14')
      ..set('B17', '=B15/B1');
  }
  return sheet;
}

double total(Sheet sheet) => [
      for (final cell in months.split(' ')) sheet.number(cell) ?? 0,
    ].fold(0.0, (a, b) => a + b);

void expectReopenedMatches(Sheet sheet, String area) {
  final reopened = sheetFromCsv(sheetToCsv(sheet));
  for (final cell in CellRange.parse(area).cells) {
    expect(sheet.display('$cell'), reopened.display('$cell'),
        reason: 'cell $cell');
  }
}

void main() {
  test('formulas show their result when typed', () {
    final sheet = budget();
    expect(sheet.number('B14'), 4885);
    expect(sheet.number('B15'), 47115);
    expect(sheet.number('B17'), closeTo(47115 / 52000, 1e-12));
  });

  test('changing January or December updates the total', () {
    final sheet = budget();
    sheet.set('B2', '1310');
    expect(sheet.number('B14'), 5885);
    sheet.set('B13', '0');
    expect(sheet.number('B14'), 5185);
  });

  test('changing March updates the total', () {
    final sheet = budget();
    sheet.set('B4', '1420');
    expect(sheet.number('B14'), 5885);
    expect(sheet.number('B15'), 46115);
  });

  test('changing any month in between updates the total', () {
    final sheet = budget();
    for (var row = 3; row <= 12; row++) {
      sheet.set('B$row', '${row * 100}');
      expect(sheet.number('B14'), total(sheet), reason: 'after B$row');
    }
    expect(sheet.number('B14'), 310 + 700 + 7500);
  });

  test('clearing a month updates the total', () {
    final sheet = budget();
    sheet.clear('B7');
    expect(sheet.number('B14'), 4885 - 515);
    sheet.clear('B10');
    expect(sheet.number('B14'), 4885 - 515 - 410);
    expect(sheet.number('B15'), 52000 - 3960);
  });

  test('row sums follow every cell in the row', () {
    final sheet = Sheet();
    for (var i = 0; i < 12; i++) {
      sheet.set('${columnLetters(i + 3)}2', '${spending[i]}');
    }
    sheet.set('O2', '=SUM(C2:N2)');
    expect(sheet.number('O2'), 4885);
    sheet.set('F2', '1000');
    expect(sheet.number('O2'), 4885 - 380 + 1000);
    sheet.clear('J2');
    expect(sheet.number('O2'), 4885 - 380 + 1000 - 330);
  });

  test('block sums follow every cell in the block', () {
    final sheet = Sheet();
    for (var row = 2; row <= 13; row++) {
      for (final column in ['B', 'C', 'D']) {
        sheet.set('$column$row', '10');
      }
    }
    sheet.set('F1', '=SUM(B2:D13)');
    expect(sheet.number('F1'), 360);
    sheet.set('C7', '110');
    expect(sheet.number('F1'), 460);
    sheet.set('D2', '30');
    expect(sheet.number('F1'), 480);
    sheet.set('B13', '0');
    expect(sheet.number('F1'), 470);
    sheet.clear('C12');
    expect(sheet.number('F1'), 460);
  });

  test('the savings rate uses the new amount left over', () {
    for (final rateTypedFirst in [false, true]) {
      final sheet = budget(rateTypedFirst: rateTypedFirst);
      sheet.set('B1', '60000');
      expect(sheet.number('B15'), 55115);
      expect(sheet.number('B17'), closeTo(55115 / 60000, 1e-12),
          reason: 'rate typed first: $rateTypedFirst');
    }
  });

  test('formulas reached through a longer chain of formulas', () {
    for (final sumTypedFirst in [false, true]) {
      final sheet = Sheet()..set('A1', '10');
      if (sumTypedFirst) sheet.set('D1', '=A1+C1');
      sheet
        ..set('B1', '=A1*2')
        ..set('C1', '=B1+1');
      if (!sumTypedFirst) sheet.set('D1', '=A1+C1');
      expect(sheet.number('D1'), 31);
      sheet.set('A1', '20');
      expect(sheet.number('C1'), 41);
      expect(sheet.number('D1'), 61, reason: 'sum typed first: $sumTypedFirst');
    }
  });

  test('formulas above, left of or between the cells they use', () {
    final sheet = Sheet()
      ..set('A1', '=A2*2')
      ..set('A2', '=A3+A4')
      ..set('A3', '=A4*10')
      ..set('A4', '1');
    expect(sheet.number('A1'), 22);
    sheet.set('A4', '2');
    expect(sheet.number('A3'), 20);
    expect(sheet.number('A2'), 22);
    expect(sheet.number('A1'), 44);

    sheet
      ..set('E5', '=SUM(F5:H5)')
      ..set('F5', '4')
      ..set('H5', '=F5*3');
    expect(sheet.number('E5'), 16);
    sheet.set('F5', '5');
    expect(sheet.number('H5'), 15);
    expect(sheet.number('E5'), 20);

    sheet
      ..set('B8', '7')
      ..set('D8', '5')
      ..set('C8', '=B8+D8')
      ..set('C7', '=C9*2')
      ..set('C9', '4');
    expect(sheet.number('C8'), 12);
    expect(sheet.number('C7'), 8);
    sheet.set('D8', '6');
    expect(sheet.number('C8'), 13);
  });

  test('sums over months that are formulas themselves', () {
    final sheet = budget()..set('B8', '=B7*2');
    expect(sheet.number('B14'), 4885 - 600 + 1030);
    sheet.set('B7', '100');
    expect(sheet.number('B8'), 200);
    expect(sheet.number('B14'), 4885 - 515 - 600 + 100 + 200);
    expect(sheet.number('B15'), 52000 - 4070);
    expect(sheet.number('B17'), closeTo((52000 - 4070) / 52000, 1e-12));
  });

  test('undo and redo keep the total current', () {
    final sheet = budget();
    sheet.set('B4', '1420');
    expect(sheet.undo(), isTrue);
    expect(sheet.number('B14'), 4885);
    expect(sheet.number('B15'), 47115);
    expect(sheet.redo(), isTrue);
    expect(sheet.number('B14'), 5885);
    sheet.clear('B9');
    expect(sheet.number('B14'), 5555);
    expect(sheet.undo(), isTrue);
    expect(sheet.number('B14'), 5885);
  });

  test('undo and redo keep the savings rate current', () {
    for (final rateTypedFirst in [false, true]) {
      final sheet = budget(rateTypedFirst: rateTypedFirst)..set('B1', '60000');
      final reason = 'rate typed first: $rateTypedFirst';
      expect(sheet.undo(), isTrue);
      expect(sheet.number('B15'), 47115);
      expect(sheet.number('B17'), closeTo(47115 / 52000, 1e-12),
          reason: reason);
      expect(sheet.redo(), isTrue);
      expect(sheet.number('B17'), closeTo(55115 / 60000, 1e-12),
          reason: reason);
    }
  });

  test('circular references show #CYCLE! and so do formulas that use them',
      () {
    final sheet = Sheet()
      ..set('D1', '=A1*2')
      ..set('A1', '=B1+1')
      ..set('B1', '=C1+1')
      ..set('E1', '=D1+1')
      ..set('C1', '=A1+1');
    for (final cell in ['A1', 'B1', 'C1', 'D1', 'E1']) {
      expect(sheet.display(cell), '#CYCLE!', reason: cell);
    }
    sheet.set('C1', '5');
    expect(sheet.number('B1'), 6);
    expect(sheet.number('A1'), 7);
    expect(sheet.number('D1'), 14);
    expect(sheet.number('E1'), 15);
  });

  test('a sum that includes itself through a cell in its range is circular',
      () {
    final sheet = Sheet()
      ..set('E2', '1')
      ..set('E4', '3')
      ..set('E1', '=SUM(E2:E4)')
      ..set('F1', '=E1+1')
      ..set('E3', '=E1/2');
    for (final cell in ['E1', 'E3', 'F1']) {
      expect(sheet.display(cell), '#CYCLE!', reason: cell);
    }
    sheet.set('E3', '2');
    expect(sheet.number('E1'), 6);
    expect(sheet.number('F1'), 7);
  });

  test('every edit, undo and redo matches the sheet saved and opened again',
      () {
    final sheet = budget(rateTypedFirst: true);
    final steps = <void Function()>[
      () => sheet.set('C2', '=B2*12'),
      () => sheet.set('C14', '=SUM(C2:C13)'),
      () => sheet.set('C3', '=B3+C2'),
      () => sheet.set('A20', '=C14-B14'),
      () => sheet.set('B6', '=B5+B4'),
      () => sheet.set('B4', '77'),
      () => sheet.set('D1', '=SUM(B2:C13)/2'),
      () => sheet.clear('B5'),
      () => sheet.set('B1', '41000'),
      () => sheet.undo(),
      () => sheet.set('B12', '=A20/100'),
      () => sheet.set('C2', '5'),
      () => sheet.undo(),
      () => sheet.undo(),
      () => sheet.redo(),
      () => sheet.set('B2', '=B13+1'),
      () => sheet.set('B13', '9'),
    ];
    for (var i = 0; i < steps.length; i++) {
      steps[i]();
      expectReopenedMatches(sheet, 'A1:D20');
    }
    expect(sheet.number('B2'), 10);
  });
}
