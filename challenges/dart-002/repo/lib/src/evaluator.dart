/// Evaluates parsed formulas against the current cell values.
library;

import 'dart:math' as math;

import 'address.dart';
import 'ast.dart';
import 'functions.dart';
import 'values.dart';

/// Where the evaluator reads cell values from. It never evaluates other
/// cells itself: it reads whatever value each cell holds right now.
abstract interface class CellLookup {
  CellValue valueAt(CellAddress address);
}

class Evaluator {
  Evaluator(this._lookup, [FunctionRegistry? functions])
      : _functions = functions ?? FunctionRegistry.standard;

  final CellLookup _lookup;
  final FunctionRegistry _functions;

  CellValue evaluate(Expr expr) => _scalar(expr);

  Argument _argument(Expr expr) => switch (expr) {
        RangeRef(:final range) => RangeArgument(
            range, [for (final cell in range.cells) _lookup.valueAt(cell)]),
        _ => ValueArgument(_scalar(expr)),
      };

  CellValue _scalar(Expr expr) {
    switch (expr) {
      case NumberLiteral(:final value):
        return NumberValue(value);
      case TextLiteral(:final value):
        return TextValue(value);
      case BoolLiteral(:final value):
        return BoolValue(value);
      case CellRef(:final address):
        return _lookup.valueAt(address);
      case RangeRef():
        return scalarOf(_argument(expr));
      case Unary(:final operator, :final operand):
        final value = toNumber(_scalar(operand));
        if (value is! NumberValue) return value;
        return switch (operator) {
          '-' => NumberValue(-value.number),
          '%' => NumberValue(value.number / 100),
          _ => value,
        };
      case Binary(:final operator, :final left, :final right):
        return _binary(operator, _scalar(left), _scalar(right));
      case Call(:final name, :final arguments):
        final function = _functions[name];
        if (function == null) return ErrorValue.name;
        return function([
          for (final argument in arguments) () => _argument(argument),
        ]);
    }
  }

  CellValue _binary(String operator, CellValue left, CellValue right) {
    if (left is ErrorValue) return left;
    if (right is ErrorValue) return right;
    switch (operator) {
      case '&':
        return TextValue(toText(left) + toText(right));
      case '=':
        return BoolValue(compareValues(left, right) == 0);
      case '<>':
        return BoolValue(compareValues(left, right) != 0);
      case '<':
        return BoolValue(compareValues(left, right) < 0);
      case '<=':
        return BoolValue(compareValues(left, right) <= 0);
      case '>':
        return BoolValue(compareValues(left, right) > 0);
      case '>=':
        return BoolValue(compareValues(left, right) >= 0);
    }
    final a = toNumber(left);
    if (a is! NumberValue) return a;
    final b = toNumber(right);
    if (b is! NumberValue) return b;
    final x = a.number, y = b.number;
    final double result;
    switch (operator) {
      case '+':
        result = x + y;
      case '-':
        result = x - y;
      case '*':
        result = x * y;
      case '/':
        if (y == 0) return ErrorValue.divideByZero;
        result = x / y;
      case '^':
        if (x == 0 && y < 0) return ErrorValue.divideByZero;
        result = math.pow(x, y).toDouble();
      default:
        return ErrorValue.value;
    }
    if (result.isNaN || result.isInfinite) return ErrorValue.value;
    return NumberValue(result);
  }
}
