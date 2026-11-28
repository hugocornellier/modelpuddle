/// What a cell holds after evaluation.
library;

enum ErrorKind {
  divideByZero('#DIV/0!'),
  value('#VALUE!'),
  reference('#REF!'),
  name('#NAME?'),
  notAvailable('#N/A'),
  cycle('#CYCLE!'),
  syntax('#ERROR!');

  const ErrorKind(this.code);

  /// The text a cell shows for this error.
  final String code;
}

sealed class CellValue {
  const CellValue();

  static const CellValue empty = EmptyValue._();

  /// The value as a plain Dart object: null, double, String, bool, or the
  /// [ErrorKind] for errors. Handy in tests and exports.
  Object? get plain => switch (this) {
        EmptyValue() => null,
        NumberValue(:final number) => number,
        TextValue(:final text) => text,
        BoolValue(:final flag) => flag,
        ErrorValue(:final kind) => kind,
      };

  bool get isError => this is ErrorValue;
}

final class EmptyValue extends CellValue {
  const EmptyValue._();

  @override
  bool operator ==(Object other) => other is EmptyValue;

  @override
  int get hashCode => 0;

  @override
  String toString() => 'EmptyValue';
}

final class NumberValue extends CellValue {
  const NumberValue(this.number);
  final double number;

  @override
  bool operator ==(Object other) =>
      other is NumberValue && other.number == number;

  @override
  int get hashCode => number.hashCode;

  @override
  String toString() => 'NumberValue($number)';
}

final class TextValue extends CellValue {
  const TextValue(this.text);
  final String text;

  @override
  bool operator ==(Object other) => other is TextValue && other.text == text;

  @override
  int get hashCode => text.hashCode;

  @override
  String toString() => 'TextValue($text)';
}

final class BoolValue extends CellValue {
  const BoolValue(this.flag);
  final bool flag;

  @override
  bool operator ==(Object other) => other is BoolValue && other.flag == flag;

  @override
  int get hashCode => flag.hashCode;

  @override
  String toString() => 'BoolValue($flag)';
}

final class ErrorValue extends CellValue {
  const ErrorValue(this.kind);
  final ErrorKind kind;

  static const divideByZero = ErrorValue(ErrorKind.divideByZero);
  static const value = ErrorValue(ErrorKind.value);
  static const reference = ErrorValue(ErrorKind.reference);
  static const name = ErrorValue(ErrorKind.name);
  static const notAvailable = ErrorValue(ErrorKind.notAvailable);
  static const cycle = ErrorValue(ErrorKind.cycle);
  static const syntax = ErrorValue(ErrorKind.syntax);

  @override
  bool operator ==(Object other) => other is ErrorValue && other.kind == kind;

  @override
  int get hashCode => kind.hashCode;

  @override
  String toString() => 'ErrorValue(${kind.code})';
}

/// Reads [value] as a number the way arithmetic does: empty is 0, TRUE is
/// 1, numeric text is parsed. Returns an [ErrorValue] when that fails.
CellValue toNumber(CellValue value) => switch (value) {
      EmptyValue() => const NumberValue(0),
      NumberValue() => value,
      BoolValue(:final flag) => NumberValue(flag ? 1 : 0),
      TextValue(:final text) => _parseNumericText(text),
      ErrorValue() => value,
    };

CellValue _parseNumericText(String text) {
  final number = parseNumber(text);
  return number == null ? ErrorValue.value : NumberValue(number);
}

/// Parses user-typed numbers: `12`, `-3.5`, `1,234.50`, `12%`, `1e3`.
/// Returns null for anything else.
double? parseNumber(String text) {
  var source = text.trim();
  if (source.isEmpty) return null;
  var scale = 1.0;
  if (source.endsWith('%')) {
    scale = 0.01;
    source = source.substring(0, source.length - 1).trimRight();
  }
  if (source.contains(',')) {
    if (!RegExp(r'^[-+]?\d{1,3}(,\d{3})+(\.\d*)?$').hasMatch(source)) {
      return null;
    }
    source = source.replaceAll(',', '');
  }
  if (!RegExp(r'^[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?$').hasMatch(source)) {
    return null;
  }
  return double.parse(source) * scale;
}

/// Reads [value] as text: numbers use the general format.
String toText(CellValue value) => switch (value) {
      EmptyValue() => '',
      NumberValue(:final number) => generalNumber(number),
      TextValue(:final text) => text,
      BoolValue(:final flag) => flag ? 'TRUE' : 'FALSE',
      ErrorValue(:final kind) => kind.code,
    };

/// Reads [value] as a condition. Returns an [ErrorValue] for text that is
/// not TRUE or FALSE.
CellValue toBool(CellValue value) => switch (value) {
      EmptyValue() => const BoolValue(false),
      NumberValue(:final number) => BoolValue(number != 0),
      BoolValue() => value,
      TextValue(:final text) => switch (text.toUpperCase()) {
          'TRUE' => const BoolValue(true),
          'FALSE' => const BoolValue(false),
          _ => ErrorValue.value,
        },
      ErrorValue() => value,
    };

/// Numbers in the general format: up to 10 significant digits, no
/// trailing zeros.
String generalNumber(double number) {
  if (number == 0) return '0';
  if (number == number.truncateToDouble() && number.abs() < 1e15) {
    return number.toInt().toString();
  }
  var text = number.toStringAsPrecision(10);
  if (text.contains('e')) {
    final parts = text.split('e');
    return '${_trimZeros(parts[0])}E${parts[1]}';
  }
  return _trimZeros(text);
}

String _trimZeros(String text) {
  if (!text.contains('.')) return text;
  var end = text.length;
  while (text[end - 1] == '0') {
    end--;
  }
  if (text[end - 1] == '.') end--;
  return text.substring(0, end);
}

/// Orders two values for comparison operators: numbers before text before
/// booleans; text compares without case. Both must be non-errors.
int compareValues(CellValue a, CellValue b) {
  int rank(CellValue v) => switch (v) {
        EmptyValue() || NumberValue() => 0,
        TextValue() => 1,
        BoolValue() => 2,
        ErrorValue() => 3,
      };
  final ra = rank(a), rb = rank(b);
  if (ra != rb) {
    // An empty cell compared with text acts as empty text.
    if (a is EmptyValue && b is TextValue) return b.text.isEmpty ? 0 : -1;
    if (b is EmptyValue && a is TextValue) return a.text.isEmpty ? 0 : 1;
    return ra - rb;
  }
  return switch ((a, b)) {
    (TextValue(text: final x), TextValue(text: final y)) =>
      x.toLowerCase().compareTo(y.toLowerCase()),
    (BoolValue(flag: final x), BoolValue(flag: final y)) =>
      (x ? 1 : 0) - (y ? 1 : 0),
    _ => _numberOf(a).compareTo(_numberOf(b)),
  };
}

double _numberOf(CellValue v) => v is NumberValue ? v.number : 0;
