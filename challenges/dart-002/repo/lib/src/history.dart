/// Undo and redo for cell edits.
library;

import 'address.dart';

/// One cell changing from [before] to [after], both as the user typed them
/// ('' for an empty cell).
class CellEdit {
  const CellEdit(this.address, this.before, this.after);

  final CellAddress address;
  final String before;
  final String after;

  @override
  String toString() => '$address: "$before" -> "$after"';
}

/// Undo steps. A step is usually one edit; edits made inside
/// [begin]/[end] form a single step.
class EditHistory {
  EditHistory({this.limit = 200});

  /// How many steps are kept. The oldest are dropped first.
  final int limit;

  final _undo = <List<CellEdit>>[];
  final _redo = <List<CellEdit>>[];
  List<CellEdit>? _open;
  var _depth = 0;

  bool get canUndo => _undo.isNotEmpty;
  bool get canRedo => _redo.isNotEmpty;

  /// Starts grouping edits into one step. Calls nest.
  void begin() {
    if (_depth++ == 0) _open = [];
  }

  /// Ends the group started by the matching [begin].
  void end() {
    if (_depth == 0) throw StateError('end() without begin()');
    if (--_depth > 0) return;
    final step = _open!;
    _open = null;
    if (step.isNotEmpty) _push(step);
  }

  void record(CellEdit edit) {
    final open = _open;
    if (open != null) {
      open.add(edit);
    } else {
      _push([edit]);
    }
  }

  void _push(List<CellEdit> step) {
    _undo.add(List.unmodifiable(step));
    if (_undo.length > limit) _undo.removeAt(0);
    _redo.clear();
  }

  /// The step to undo, moved to the redo list; null when there is none.
  /// The edits are in the order they were made.
  List<CellEdit>? takeUndo() {
    if (_undo.isEmpty || _open != null) return null;
    final step = _undo.removeLast();
    _redo.add(step);
    return step;
  }

  /// The step to redo, moved back to the undo list; null when there is
  /// none.
  List<CellEdit>? takeRedo() {
    if (_redo.isEmpty || _open != null) return null;
    final step = _redo.removeLast();
    _undo.add(step);
    return step;
  }

  void clear() {
    _undo.clear();
    _redo.clear();
  }
}
