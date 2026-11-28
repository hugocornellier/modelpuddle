/// Saving sheets as CSV and opening them again.
library;

import 'address.dart';
import 'functions.dart';
import 'sheet.dart';

/// Splits CSV text into rows of fields. Fields may be quoted with `"`,
/// with `""` for a quote inside; quoted fields may span lines. Accepts
/// `\n` and `\r\n` line ends and an optional final line end.
List<List<String>> parseCsv(String text) {
  final rows = <List<String>>[];
  var row = <String>[];
  final field = StringBuffer();
  var quoted = false;
  var i = 0;
  var fieldStarted = false;

  void endField() {
    row.add(field.toString());
    field.clear();
    fieldStarted = false;
  }

  void endRow() {
    endField();
    rows.add(row);
    row = <String>[];
  }

  while (i < text.length) {
    final char = text[i];
    if (quoted) {
      if (char == '"') {
        if (i + 1 < text.length && text[i + 1] == '"') {
          field.write('"');
          i += 2;
          continue;
        }
        quoted = false;
      } else {
        field.write(char);
      }
      i++;
      continue;
    }
    switch (char) {
      case '"' when !fieldStarted:
        quoted = true;
        fieldStarted = true;
      case ',':
        endField();
      case '\r' when i + 1 < text.length && text[i + 1] == '\n':
        endRow();
        i++;
      case '\n':
        endRow();
      default:
        field.write(char);
        fieldStarted = true;
    }
    i++;
  }
  if (quoted) throw const FormatException('Unterminated quoted field');
  if (fieldStarted || field.isNotEmpty || row.isNotEmpty) endRow();
  return rows;
}

/// Joins rows into CSV text with `\n` line ends, quoting fields that need
/// it.
String writeCsv(Iterable<List<String>> rows) {
  final buffer = StringBuffer();
  for (final row in rows) {
    buffer.writeln(row.map(_quote).join(','));
  }
  return buffer.toString();
}

String _quote(String field) {
  final needsQuotes = field.contains(RegExp(r'[",\r\n]')) ||
      field != field.trim();
  return needsQuotes ? '"${field.replaceAll('"', '""')}"' : field;
}

/// Saves [sheet] as CSV, from A1 to the last filled row and column.
/// With [formulas] the cells hold what was typed, so the file opens again
/// as the same sheet; without it they hold what the cells display.
String sheetToCsv(Sheet sheet, {bool formulas = true}) {
  final used = sheet.usedRange;
  if (used == null) return '';
  final rows = <List<String>>[];
  for (var row = 1; row <= used.end.row; row++) {
    rows.add([
      for (var column = 1; column <= used.end.column; column++)
        formulas
            ? sheet.input('${CellAddress(row, column)}')
            : sheet.display('${CellAddress(row, column)}'),
    ]);
  }
  return writeCsv(rows);
}

/// Opens CSV saved by [sheetToCsv] with formulas.
Sheet sheetFromCsv(String text, {FunctionRegistry? functions}) {
  final inputs = <String, String>{};
  final rows = parseCsv(text);
  for (var r = 0; r < rows.length; r++) {
    for (var c = 0; c < rows[r].length; c++) {
      final input = rows[r][c];
      if (input.isNotEmpty) inputs['${CellAddress(r + 1, c + 1)}'] = input;
    }
  }
  return Sheet.load(inputs, functions: functions);
}
