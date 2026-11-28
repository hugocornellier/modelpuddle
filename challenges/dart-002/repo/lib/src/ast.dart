/// Parsed formula trees.
library;

import 'address.dart';

sealed class Expr {
  const Expr();
}

final class NumberLiteral extends Expr {
  const NumberLiteral(this.value);
  final double value;
}

final class TextLiteral extends Expr {
  const TextLiteral(this.value);
  final String value;
}

final class BoolLiteral extends Expr {
  const BoolLiteral(this.value);
  final bool value;
}

final class CellRef extends Expr {
  const CellRef(this.address);
  final CellAddress address;
}

final class RangeRef extends Expr {
  const RangeRef(this.range);
  final CellRange range;
}

/// `-x`, `+x`, or the postfix percent `x%`.
final class Unary extends Expr {
  const Unary(this.operator, this.operand);
  final String operator;
  final Expr operand;
}

final class Binary extends Expr {
  const Binary(this.operator, this.left, this.right);
  final String operator;
  final Expr left;
  final Expr right;
}

final class Call extends Expr {
  const Call(this.name, this.arguments);
  final String name;
  final List<Expr> arguments;
}

/// Prints [expr] back as formula text with minimal spacing. Used for
/// normalizing formulas the user typed and in error messages.
String formatExpr(Expr expr) => switch (expr) {
      NumberLiteral(:final value) => _number(value),
      TextLiteral(:final value) => '"${value.replaceAll('"', '""')}"',
      BoolLiteral(:final value) => value ? 'TRUE' : 'FALSE',
      CellRef(:final address) => '$address',
      RangeRef(:final range) => '${range.start}:${range.end}',
      Unary(operator: '%', :final operand) => '${formatExpr(operand)}%',
      Unary(:final operator, :final operand) =>
        '$operator${formatExpr(operand)}',
      Binary(:final operator, :final left, :final right) =>
        '(${formatExpr(left)}$operator${formatExpr(right)})',
      Call(:final name, :final arguments) =>
        '$name(${arguments.map(formatExpr).join(',')})',
    };

String _number(double value) {
  if (value == value.truncateToDouble() && value.abs() < 1e15) {
    return value.toInt().toString();
  }
  return value.toString();
}
