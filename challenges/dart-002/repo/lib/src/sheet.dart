/// A sheet of cells holding values and formulas.
library;

import 'address.dart';
import 'ast.dart';
import 'evaluator.dart';
import 'format.dart';
import 'functions.dart';
import 'graph.dart';
import 'history.dart';
import 'lexer.dart';
import 'parser.dart';
import 'references.dart';
import 'values.dart';

/// Called after a cell's value changes.
typedef CellListener = void Function(CellAddress address, CellValue value);

/// What a cell holds before evaluation.
sealed class _Content {
  const _Content(this.input);

  /// The text as the user typed it.
  final String input;
}

final class _Literal extends _Content {
  const _Literal(super.input, this.value);
  final CellValue value;
}

final class _Formula extends _Content {
  const _Formula(super.input, this.expr, this.failure);

  /// Null when the formula could not be parsed.
  final Expr? expr;

  /// The error shown when [expr] is null.
  final ErrorValue? failure;

  String get body => input.substring(1);
}

/// A single sheet.
///
/// Cells are addressed with text such as `B12`. Typing `=` first makes a
/// formula; `'` first keeps the rest as text; anything else is read as a
/// number, TRUE/FALSE, or text. Every edit can be undone.
class Sheet implements CellLookup {
  Sheet({FunctionRegistry? functions})
      : _functions = functions ?? FunctionRegistry.standard;

  /// Builds a sheet from cell inputs in one go, without undo history.
  /// This is how saved sheets are opened.
  factory Sheet.load(Map<String, String> inputs,
      {FunctionRegistry? functions}) {
    final sheet = Sheet(functions: functions);
    for (final MapEntry(:key, :value) in inputs.entries) {
      sheet._store(CellAddress.parse(key), value);
    }
    for (final cell in sheet._graph.orderAll(sheet._contents.keys)) {
      sheet._refresh(cell, sheet._evaluate(cell));
    }
    return sheet;
  }

  final FunctionRegistry _functions;
  final _contents = <CellAddress, _Content>{};
  final _values = <CellAddress, CellValue>{};
  final _formats = <CellAddress, NumberFormat>{};
  final _graph = DependencyGraph();
  final _history = EditHistory();
  final _listeners = <CellListener>[];

  // Reading.

  /// The current value of [address].
  CellValue value(String address) => valueAt(CellAddress.parse(address));

  @override
  CellValue valueAt(CellAddress address) =>
      _values[address] ?? CellValue.empty;

  /// The number in [address], or null when it holds something else.
  double? number(String address) => switch (value(address)) {
        NumberValue(:final number) => number,
        _ => null,
      };

  /// What the cell shows: numbers in the cell's format, errors as their
  /// code, empty cells as ''.
  String display(String address) {
    final cell = CellAddress.parse(address);
    return switch (valueAt(cell)) {
      NumberValue(:final number) =>
        (_formats[cell] ?? NumberFormat.general).format(number),
      final other => toText(other),
    };
  }

  /// The text typed into [address], '' when it is empty.
  String input(String address) => _inputOf(CellAddress.parse(address));

  String _inputOf(CellAddress address) => _contents[address]?.input ?? '';

  /// Cells with content, row by row.
  List<CellAddress> get filledCells => _contents.keys.toList()..sort();

  /// The smallest range covering every filled cell, null when empty.
  CellRange? get usedRange {
    CellRange? range;
    for (final cell in _contents.keys) {
      final one = CellRange(cell, cell);
      range = range == null ? one : range.union(one);
    }
    return range;
  }

  /// The cells [address] reads directly.
  Set<CellAddress> precedentsOf(String address) =>
      _graph.precedentsOf(CellAddress.parse(address));

  /// The formulas that read [address] directly.
  Set<CellAddress> dependentsOf(String address) =>
      _graph.dependentsOf(CellAddress.parse(address));

  /// The function names a formula calls that this sheet does not know.
  List<String> unknownFunctions(String address) {
    final content = _contents[CellAddress.parse(address)];
    if (content is! _Formula) return const [];
    return [
      for (final name in calledFunctions(content.body))
        if (_functions[name] == null) name,
    ];
  }

  NumberFormat formatOf(String address) =>
      _formats[CellAddress.parse(address)] ?? NumberFormat.general;

  // Editing.

  void set(String address, String input) =>
      setCell(CellAddress.parse(address), input);

  void clear(String address) => set(address, '');

  void setCell(CellAddress address, String input) {
    final before = _inputOf(address);
    if (before == input) return;
    _history.record(CellEdit(address, before, input));
    _store(address, input);
    _recalculateFrom(address);
  }

  /// Clears every cell in [range] as one undo step.
  void clearRange(String range) {
    batch(() {
      for (final cell in CellRange.parse(range).cells) {
        setCell(cell, '');
      }
    });
  }

  /// Runs [edits] so that undo treats them as one step.
  void batch(void Function() edits) {
    _history.begin();
    try {
      edits();
    } finally {
      _history.end();
    }
  }

  /// Sets the display format of every cell in [range]. Formats are not
  /// part of undo.
  void setFormat(String range, NumberFormat format) {
    for (final cell in CellRange.parse(range).cells) {
      if (format == NumberFormat.general) {
        _formats.remove(cell);
      } else {
        _formats[cell] = format;
      }
    }
  }

  bool get canUndo => _history.canUndo;
  bool get canRedo => _history.canRedo;

  /// Undoes the last step. Returns false when there is nothing to undo.
  bool undo() {
    final step = _history.takeUndo();
    if (step == null) return false;
    _restore([
      for (final edit in step.reversed) (edit.address, edit.before),
    ]);
    return true;
  }

  /// Redoes the last undone step. Returns false when there is none.
  bool redo() {
    final step = _history.takeRedo();
    if (step == null) return false;
    _restore([
      for (final edit in step) (edit.address, edit.after),
    ]);
    return true;
  }

  void addListener(CellListener listener) => _listeners.add(listener);

  void removeListener(CellListener listener) => _listeners.remove(listener);

  // Internals.

  /// Puts back inputs from history without recording new edits.
  void _restore(List<(CellAddress, String)> inputs) {
    for (final (address, input) in inputs) {
      _store(address, input);
    }
    for (final (address, _) in inputs) {
      _recalculateFrom(address);
    }
  }

  /// Saves [input] as the content of [address] and records what it reads.
  /// Does not evaluate anything.
  void _store(CellAddress address, String input) {
    final content = _parseInput(input);
    if (content == null) {
      _contents.remove(address);
    } else {
      _contents[address] = content;
    }
    _graph.setPrecedents(
      address,
      content is _Formula ? referencedCells(content.body) : <CellAddress>{},
    );
  }

  _Content? _parseInput(String input) {
    if (input.isEmpty) return null;
    if (input.startsWith("'")) {
      return _Literal(input, TextValue(input.substring(1)));
    }
    if (input.startsWith('=') && input.length > 1) {
      final body = input.substring(1);
      if (body.contains(ErrorKind.reference.code)) {
        return _Formula(input, null, ErrorValue.reference);
      }
      try {
        return _Formula(input, parseFormula(body), null);
      } on FormulaSyntaxError {
        return _Formula(input, null, ErrorValue.syntax);
      }
    }
    final upper = input.trim().toUpperCase();
    if (upper == 'TRUE' || upper == 'FALSE') {
      return _Literal(input, BoolValue(upper == 'TRUE'));
    }
    final number = parseNumber(input);
    if (number != null) return _Literal(input, NumberValue(number));
    return _Literal(input, TextValue(input));
  }

  CellValue _evaluate(CellAddress address) {
    switch (_contents[address]) {
      case null:
        return CellValue.empty;
      case _Literal(:final value):
        return value;
      case _Formula(:final failure?):
        return failure;
      case _Formula(:final expr?):
        if (_graph.isInCycle(address)) return ErrorValue.cycle;
        final result = Evaluator(this, _functions).evaluate(expr);
        return result is EmptyValue ? const NumberValue(0) : result;
      case _Formula():
        return ErrorValue.syntax;
    }
  }

  /// Re-evaluates [changed], then every formula that reads it.
  void _recalculateFrom(CellAddress changed) {
    _refresh(changed, _evaluate(changed));
    for (final cell in _graph.recalcOrder(changed)) {
      _refresh(cell, _evaluate(cell));
    }
  }

  void _refresh(CellAddress address, CellValue value) {
    final old = valueAt(address);
    if (value is EmptyValue) {
      _values.remove(address);
    } else {
      _values[address] = value;
    }
    if (old != value) {
      for (final listener in List.of(_listeners)) {
        listener(address, value);
      }
    }
  }
}
