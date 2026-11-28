/// Copying formulas to other cells, with relative references moving along.
library;

import 'address.dart';
import 'lexer.dart';
import 'sheet.dart';

final _cellParts = RegExp(r'^(\$?)([A-Z]{1,2})(\$?)([0-9]+)$');

/// Moves every relative reference in [formula] (the text after `=`) by
/// [rows] and [columns]. Parts anchored with `$` stay put. A reference
/// pushed off the sheet becomes `#REF!`. Text that does not tokenize is
/// returned unchanged.
String shiftFormula(String formula, int rows, int columns) {
  final List<Token> tokens;
  try {
    tokens = tokenize(formula);
  } on FormulaSyntaxError {
    return formula;
  }
  final out = StringBuffer();
  var copied = 0;
  for (final token in tokens) {
    if (token.kind != TokenKind.cell) continue;
    out.write(formula.substring(copied, token.offset));
    out.write(_shiftCell(token.lexeme, rows, columns));
    copied = token.offset + token.sourceLength;
  }
  out.write(formula.substring(copied));
  return out.toString();
}

String _shiftCell(String lexeme, int rows, int columns) {
  final match = _cellParts.firstMatch(lexeme)!;
  final columnFixed = match.group(1)!.isNotEmpty;
  final rowFixed = match.group(3)!.isNotEmpty;
  final cell = CellAddress.parse(lexeme);
  final moved = cell.offset(rowFixed ? 0 : rows, columnFixed ? 0 : columns);
  if (!moved.isOnSheet) return '#REF!';
  return '${columnFixed ? r'$' : ''}${moved.columnName}'
      '${rowFixed ? r'$' : ''}${moved.row}';
}

extension Filling on Sheet {
  /// Copies what was typed in [from] to every cell of [to] (a cell or a
  /// range), moving relative references the way a copy and paste does.
  /// One undo step.
  void copyCell(String from, String to) {
    final source = CellAddress.parse(from);
    final input = this.input(from);
    batch(() {
      for (final target in CellRange.parse(to).cells) {
        setCell(target, _moved(input, target.row - source.row,
            target.column - source.column));
      }
    });
  }

  /// Copies the top row of [range] down into the rest of it.
  void fillDown(String range) {
    final area = CellRange.parse(range);
    batch(() {
      for (var column = area.start.column; column <= area.end.column; column++) {
        final source = CellAddress(area.start.row, column);
        final input = this.input('$source');
        for (var row = area.start.row + 1; row <= area.end.row; row++) {
          setCell(CellAddress(row, column),
              _moved(input, row - source.row, 0));
        }
      }
    });
  }

  /// Copies the left column of [range] right into the rest of it.
  void fillRight(String range) {
    final area = CellRange.parse(range);
    batch(() {
      for (var row = area.start.row; row <= area.end.row; row++) {
        final source = CellAddress(row, area.start.column);
        final input = this.input('$source');
        for (var column = area.start.column + 1;
            column <= area.end.column;
            column++) {
          setCell(CellAddress(row, column),
              _moved(input, 0, column - source.column));
        }
      }
    });
  }
}

String _moved(String input, int rows, int columns) {
  if (!input.startsWith('=') || input.length == 1) return input;
  return '=${shiftFormula(input.substring(1), rows, columns)}';
}
