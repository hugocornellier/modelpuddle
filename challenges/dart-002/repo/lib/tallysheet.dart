/// tallysheet: a small spreadsheet engine with formulas, number formats,
/// CSV files and undo.
///
/// ```dart
/// final sheet = Sheet()
///   ..set('A1', '120')
///   ..set('A2', '80')
///   ..set('A3', '=SUM(A1:A2)');
/// sheet.display('A3'); // 200
/// ```
library;

export 'src/address.dart' show CellAddress, CellRange, columnLetters;
export 'src/csv.dart';
export 'src/fill.dart';
export 'src/format.dart';
export 'src/functions.dart'
    show
        Argument,
        ArgumentThunk,
        FunctionRegistry,
        RangeArgument,
        SheetFunction,
        ValueArgument;
export 'src/history.dart' show CellEdit;
export 'src/sheet.dart';
export 'src/values.dart';
