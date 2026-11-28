/// Cell addresses such as `B12` and rectangular ranges such as `B2:D13`.
library;

/// The last column a sheet can use (`ZZ`).
const int maxColumn = 702;

/// The last row a sheet can use.
const int maxRow = 9999;

/// Converts a 1-based column number to its letters: 1 is `A`, 27 is `AA`.
String columnLetters(int column) {
  if (column < 1 || column > maxColumn) {
    throw RangeError.range(column, 1, maxColumn, 'column');
  }
  final buffer = StringBuffer();
  var rest = column;
  final letters = <int>[];
  while (rest > 0) {
    final digit = (rest - 1) % 26;
    letters.add(0x41 + digit);
    rest = (rest - 1) ~/ 26;
  }
  for (final code in letters.reversed) {
    buffer.writeCharCode(code);
  }
  return buffer.toString();
}

/// Converts column letters (`A`, `AB`) to a 1-based column number.
///
/// Returns null when [letters] is not one or two letters A to Z.
int? columnNumber(String letters) {
  if (letters.isEmpty || letters.length > 2) return null;
  var value = 0;
  for (final code in letters.toUpperCase().codeUnits) {
    if (code < 0x41 || code > 0x5A) return null;
    value = value * 26 + (code - 0x40);
  }
  return value;
}

/// One cell on a sheet. Rows and columns both start at 1.
class CellAddress implements Comparable<CellAddress> {
  const CellAddress(this.row, this.column);

  /// Parses `B12`, `b12` or `$B$12`. The dollar signs only matter when a
  /// formula is copied, so they are dropped here.
  factory CellAddress.parse(String text) {
    final address = tryParse(text);
    if (address == null) {
      throw FormatException('Not a cell address', text);
    }
    return address;
  }

  final int row;
  final int column;

  static final _pattern = RegExp(r'^\$?([A-Za-z]{1,2})\$?([1-9][0-9]{0,3})$');

  static CellAddress? tryParse(String text) {
    final match = _pattern.firstMatch(text.trim());
    if (match == null) return null;
    final column = columnNumber(match.group(1)!);
    final row = int.parse(match.group(2)!);
    if (column == null || column > maxColumn || row > maxRow) return null;
    return CellAddress(row, column);
  }

  String get columnName => columnLetters(column);

  bool get isOnSheet =>
      row >= 1 && row <= maxRow && column >= 1 && column <= maxColumn;

  /// The address [rows] down and [columns] right of this one. The result
  /// may be off the sheet; check [isOnSheet].
  CellAddress offset(int rows, int columns) =>
      CellAddress(row + rows, column + columns);

  @override
  int compareTo(CellAddress other) =>
      row != other.row ? row - other.row : column - other.column;

  @override
  bool operator ==(Object other) =>
      other is CellAddress && other.row == row && other.column == column;

  @override
  int get hashCode => row * 1031 + column;

  @override
  String toString() => '$columnName$row';
}

/// A rectangle of cells. The corners are normalized, so `D13:B2` and
/// `B2:D13` are the same range.
class CellRange {
  factory CellRange(CellAddress a, CellAddress b) {
    final top = a.row < b.row ? a.row : b.row;
    final bottom = a.row < b.row ? b.row : a.row;
    final left = a.column < b.column ? a.column : b.column;
    final right = a.column < b.column ? b.column : a.column;
    return CellRange._(CellAddress(top, left), CellAddress(bottom, right));
  }

  const CellRange._(this.start, this.end);

  /// Parses `B2:D13`. A single address is a one-cell range.
  factory CellRange.parse(String text) {
    final parts = text.split(':');
    if (parts.length == 1) {
      final cell = CellAddress.parse(parts[0]);
      return CellRange(cell, cell);
    }
    if (parts.length != 2) throw FormatException('Not a range', text);
    return CellRange(CellAddress.parse(parts[0]), CellAddress.parse(parts[1]));
  }

  /// Top-left corner.
  final CellAddress start;

  /// Bottom-right corner.
  final CellAddress end;

  int get rowCount => end.row - start.row + 1;
  int get columnCount => end.column - start.column + 1;
  int get cellCount => rowCount * columnCount;

  bool contains(CellAddress cell) =>
      cell.row >= start.row &&
      cell.row <= end.row &&
      cell.column >= start.column &&
      cell.column <= end.column;

  /// Every cell, row by row, left to right.
  Iterable<CellAddress> get cells sync* {
    for (var row = start.row; row <= end.row; row++) {
      for (var column = start.column; column <= end.column; column++) {
        yield CellAddress(row, column);
      }
    }
  }

  /// The smallest range covering this one and [other].
  CellRange union(CellRange other) => CellRange(
        CellAddress(
          start.row < other.start.row ? start.row : other.start.row,
          start.column < other.start.column
              ? start.column
              : other.start.column,
        ),
        CellAddress(
          end.row > other.end.row ? end.row : other.end.row,
          end.column > other.end.column ? end.column : other.end.column,
        ),
      );

  @override
  bool operator ==(Object other) =>
      other is CellRange && other.start == start && other.end == end;

  @override
  int get hashCode => Object.hash(start, end);

  @override
  String toString() => start == end ? '$start' : '$start:$end';
}
