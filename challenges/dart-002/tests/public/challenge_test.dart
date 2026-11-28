import 'package:flutter_test/flutter_test.dart';
import 'package:tallysheet/tallysheet.dart';

const spending = [310, 275, 420, 380, 290, 515, 600, 330, 410, 365, 290, 700];

Sheet budget() {
  final sheet = Sheet()..set('B1', '52000');
  for (var i = 0; i < 12; i++) {
    sheet.set('B${i + 2}', '${spending[i]}');
  }
  return sheet
    ..set('B14', '=SUM(B2:B13)')
    ..set('B15', '=B1-B14')
    ..set('B17', '=B15/B1');
}

void main() {
  test('the budget shows its totals', () {
    final sheet = budget()
      ..setFormat('B1:B15', NumberFormat.pattern(r'$#,##0.00'))
      ..setFormat('B17', NumberFormat.pattern('0.0%'));
    expect(sheet.display('B14'), r'$4,885.00');
    expect(sheet.display('B15'), r'$47,115.00');
    expect(sheet.display('B17'), '90.6%');
  });

  test('changing income updates what is left', () {
    final sheet = budget()..set('B1', '60000');
    expect(sheet.number('B15'), 55115);
  });

  test('a saved budget opens with the same numbers', () {
    final reopened = sheetFromCsv(sheetToCsv(budget()));
    expect(reopened.input('B14'), '=SUM(B2:B13)');
    expect(reopened.number('B14'), 4885);
    expect(reopened.number('B15'), 47115);
  });

  test('changing March updates the total', () {
    final sheet = budget()..set('B4', '1420');
    expect(sheet.number('B14'), 5885);
  });
}
