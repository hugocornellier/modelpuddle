/// Built-in worksheet functions.
library;

import 'dart:math' as math;

import 'address.dart';
import 'values.dart';

/// One evaluated function argument: a single value or a whole range.
sealed class Argument {
  const Argument();
}

final class ValueArgument extends Argument {
  const ValueArgument(this.value);
  final CellValue value;
}

final class RangeArgument extends Argument {
  const RangeArgument(this.range, this.values);
  final CellRange range;

  /// Values row by row, the same order as [CellRange.cells].
  final List<CellValue> values;
}

/// Evaluates one argument on demand, so functions such as IF only
/// evaluate the branch they return.
typedef ArgumentThunk = Argument Function();

class SheetFunction {
  const SheetFunction(this.name, this.minArguments, this.maxArguments,
      this._body);

  /// A function that needs every argument evaluated first.
  factory SheetFunction.eager(String name, int minArguments, int? maxArguments,
          CellValue Function(List<Argument> arguments) body) =>
      SheetFunction(name, minArguments, maxArguments,
          (thunks) => body([for (final thunk in thunks) thunk()]));

  final String name;
  final int minArguments;

  /// Null means any number.
  final int? maxArguments;
  final CellValue Function(List<ArgumentThunk> arguments) _body;

  CellValue call(List<ArgumentThunk> arguments) {
    if (arguments.length < minArguments ||
        (maxArguments != null && arguments.length > maxArguments!)) {
      return ErrorValue.value;
    }
    return _body(arguments);
  }
}

class FunctionRegistry {
  FunctionRegistry(Iterable<SheetFunction> functions)
      : _byName = {for (final f in functions) f.name: f};

  final Map<String, SheetFunction> _byName;

  static final FunctionRegistry standard = FunctionRegistry(_builtins);

  SheetFunction? operator [](String name) => _byName[name.toUpperCase()];

  Iterable<String> get names => _byName.keys;

  /// A copy of this registry with [extra] added or replacing a built-in.
  FunctionRegistry including(Iterable<SheetFunction> extra) =>
      FunctionRegistry([..._byName.values, ...extra]);
}

/// A single value from an argument. A one-cell range counts as that cell;
/// a larger range is a #VALUE! error.
CellValue scalarOf(Argument argument) => switch (argument) {
      ValueArgument(:final value) => value,
      RangeArgument(:final values) =>
        values.length == 1 ? values.single : ErrorValue.value,
    };

/// Numbers from [arguments] for aggregate functions. Typed values are
/// converted (`"3"` is 3, TRUE is 1); inside ranges only numbers count and
/// text, booleans and empty cells are skipped. The first error wins.
(List<double>, ErrorValue?) _numbers(List<Argument> arguments) {
  final numbers = <double>[];
  for (final argument in arguments) {
    switch (argument) {
      case ValueArgument(:final value):
        final number = toNumber(value);
        if (number is ErrorValue) return (numbers, number);
        numbers.add((number as NumberValue).number);
      case RangeArgument(:final values):
        for (final value in values) {
          if (value is ErrorValue) return (numbers, value);
          if (value is NumberValue) numbers.add(value.number);
        }
    }
  }
  return (numbers, null);
}

CellValue _aggregate(
    List<Argument> arguments, CellValue Function(List<double>) combine) {
  final (numbers, error) = _numbers(arguments);
  return error ?? combine(numbers);
}

CellValue _number(List<Argument> arguments, int index) {
  if (index >= arguments.length) return ErrorValue.value;
  return toNumber(scalarOf(arguments[index]));
}

/// Rounds half away from zero. The value is first trimmed to 15
/// significant digits so 1.005 rounds to 1.01 as typed.
double roundHalfAway(double value, int digits) {
  final factor = math.pow(10, digits).toDouble();
  final scaled = double.parse((value * factor).toStringAsPrecision(15));
  return scaled.round() / factor;
}

CellValue _round(List<Argument> arguments) {
  final value = _number(arguments, 0);
  if (value is ErrorValue) return value;
  var digits = 0;
  if (arguments.length > 1) {
    final d = _number(arguments, 1);
    if (d is ErrorValue) return d;
    digits = (d as NumberValue).number.truncate();
  }
  if (digits.abs() > 15) return ErrorValue.value;
  return NumberValue(roundHalfAway((value as NumberValue).number, digits));
}

CellValue _unaryNumber(List<Argument> arguments, double Function(double) f) {
  final value = _number(arguments, 0);
  if (value is ErrorValue) return value;
  return NumberValue(f((value as NumberValue).number));
}

CellValue _mod(List<Argument> arguments) {
  final a = _number(arguments, 0);
  if (a is ErrorValue) return a;
  final b = _number(arguments, 1);
  if (b is ErrorValue) return b;
  final x = (a as NumberValue).number, y = (b as NumberValue).number;
  if (y == 0) return ErrorValue.divideByZero;
  // The result takes the sign of the divisor.
  return NumberValue(x - y * (x / y).floorToDouble());
}

/// Conditions for AND and OR. Typed values must read as booleans; inside
/// ranges, text and empty cells are skipped.
(List<bool>, ErrorValue?) _conditions(List<Argument> arguments) {
  final flags = <bool>[];
  for (final argument in arguments) {
    switch (argument) {
      case ValueArgument(:final value):
        final flag = toBool(value);
        if (flag is ErrorValue) return (flags, flag);
        flags.add((flag as BoolValue).flag);
      case RangeArgument(:final values):
        for (final value in values) {
          if (value is ErrorValue) return (flags, value);
          if (value is BoolValue) flags.add(value.flag);
          if (value is NumberValue) flags.add(value.number != 0);
        }
    }
  }
  return (flags, null);
}

CellValue _logic(List<Argument> arguments, bool all) {
  final (flags, error) = _conditions(arguments);
  if (error != null) return error;
  if (flags.isEmpty) return ErrorValue.value;
  return BoolValue(all ? flags.every((f) => f) : flags.any((f) => f));
}

CellValue _text(List<Argument> arguments, String Function(String) f) {
  final value = scalarOf(arguments[0]);
  if (value is ErrorValue) return value;
  return TextValue(f(toText(value)));
}

CellValue _concat(List<Argument> arguments) {
  final buffer = StringBuffer();
  for (final argument in arguments) {
    final values = switch (argument) {
      ValueArgument(:final value) => [value],
      RangeArgument(:final values) => values,
    };
    for (final value in values) {
      if (value is ErrorValue) return value;
      buffer.write(toText(value));
    }
  }
  return TextValue(buffer.toString());
}

CellValue _if(List<ArgumentThunk> arguments) {
  final condition = toBool(scalarOf(arguments[0]()));
  if (condition is ErrorValue) return condition;
  if ((condition as BoolValue).flag) return scalarOf(arguments[1]());
  return arguments.length > 2
      ? scalarOf(arguments[2]())
      : const BoolValue(false);
}

CellValue _ifError(List<ArgumentThunk> arguments) {
  final value = scalarOf(arguments[0]());
  return value is ErrorValue ? scalarOf(arguments[1]()) : value;
}

final List<SheetFunction> _builtins = [
  SheetFunction.eager('SUM', 1, null,
      (a) => _aggregate(a, (n) => NumberValue(n.fold(0.0, (s, x) => s + x)))),
  SheetFunction.eager('PRODUCT', 1, null,
      (a) => _aggregate(a, (n) => NumberValue(n.fold(1.0, (s, x) => s * x)))),
  SheetFunction.eager(
      'AVERAGE',
      1,
      null,
      (a) => _aggregate(
          a,
          (n) => n.isEmpty
              ? ErrorValue.divideByZero
              : NumberValue(n.fold(0.0, (s, x) => s + x) / n.length))),
  SheetFunction.eager(
      'MIN',
      1,
      null,
      (a) => _aggregate(
          a, (n) => NumberValue(n.isEmpty ? 0 : n.reduce(math.min)))),
  SheetFunction.eager(
      'MAX',
      1,
      null,
      (a) => _aggregate(
          a, (n) => NumberValue(n.isEmpty ? 0 : n.reduce(math.max)))),
  SheetFunction.eager('COUNT', 1, null, (arguments) {
    var count = 0;
    for (final argument in arguments) {
      switch (argument) {
        case ValueArgument(:final value):
          if (toNumber(value) is NumberValue && value is! EmptyValue) count++;
        case RangeArgument(:final values):
          count += values.whereType<NumberValue>().length;
      }
    }
    return NumberValue(count.toDouble());
  }),
  SheetFunction.eager('COUNTA', 1, null, (arguments) {
    var count = 0;
    for (final argument in arguments) {
      switch (argument) {
        case ValueArgument(:final value):
          if (value is! EmptyValue) count++;
        case RangeArgument(:final values):
          count += values.where((v) => v is! EmptyValue).length;
      }
    }
    return NumberValue(count.toDouble());
  }),
  SheetFunction.eager('ROUND', 1, 2, _round),
  SheetFunction.eager('ABS', 1, 1, (a) => _unaryNumber(a, (x) => x.abs())),
  SheetFunction.eager(
      'INT', 1, 1, (a) => _unaryNumber(a, (x) => x.floorToDouble())),
  SheetFunction.eager('MOD', 2, 2, _mod),
  SheetFunction.eager('AND', 1, null, (a) => _logic(a, true)),
  SheetFunction.eager('OR', 1, null, (a) => _logic(a, false)),
  SheetFunction.eager('NOT', 1, 1, (arguments) {
    final flag = toBool(scalarOf(arguments[0]));
    return flag is BoolValue ? BoolValue(!flag.flag) : flag;
  }),
  SheetFunction.eager('CONCAT', 1, null, _concat),
  SheetFunction.eager('LEN', 1, 1, (arguments) {
    final value = scalarOf(arguments[0]);
    if (value is ErrorValue) return value;
    return NumberValue(toText(value).length.toDouble());
  }),
  SheetFunction.eager('UPPER', 1, 1, (a) => _text(a, (s) => s.toUpperCase())),
  SheetFunction.eager('LOWER', 1, 1, (a) => _text(a, (s) => s.toLowerCase())),
  SheetFunction.eager('TRIM', 1, 1,
      (a) => _text(a, (s) => s.trim().replaceAll(RegExp(r' {2,}'), ' '))),
  const SheetFunction('IF', 2, 3, _if),
  const SheetFunction('IFERROR', 2, 2, _ifError),
];
