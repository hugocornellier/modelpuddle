/// Which cells read which: the sheet's dependency graph.
library;

import 'dart:collection';

import 'address.dart';

class DependencyGraph {
  /// For each formula cell, the cells it reads.
  final _precedents = <CellAddress, Set<CellAddress>>{};

  /// For each cell, the formula cells that read it, in the order they were
  /// added.
  final _dependents = <CellAddress, Set<CellAddress>>{};

  /// Replaces what [cell] reads. Pass an empty set for a cell that holds a
  /// plain value or nothing.
  void setPrecedents(CellAddress cell, Set<CellAddress> precedents) {
    final old = _precedents.remove(cell);
    if (old != null) {
      for (final precedent in old) {
        final readers = _dependents[precedent];
        readers?.remove(cell);
        if (readers != null && readers.isEmpty) _dependents.remove(precedent);
      }
    }
    if (precedents.isEmpty) return;
    _precedents[cell] = LinkedHashSet.of(precedents);
    for (final precedent in precedents) {
      _dependents.putIfAbsent(precedent, () => LinkedHashSet()).add(cell);
    }
  }

  Set<CellAddress> precedentsOf(CellAddress cell) =>
      UnmodifiableSetView(_precedents[cell] ?? const {});

  Set<CellAddress> dependentsOf(CellAddress cell) =>
      UnmodifiableSetView(_dependents[cell] ?? const {});

  /// Every cell that reads [cell], directly or through other formulas.
  Set<CellAddress> allDependents(CellAddress cell) {
    final found = <CellAddress>{};
    final pending = [cell];
    while (pending.isNotEmpty) {
      for (final reader in dependentsOf(pending.removeLast())) {
        if (found.add(reader)) pending.add(reader);
      }
    }
    found.remove(cell);
    return found;
  }

  /// Whether [cell] reads itself, directly or through other formulas.
  bool isInCycle(CellAddress cell) {
    final seen = <CellAddress>{};
    final pending = [...precedentsOf(cell)];
    while (pending.isNotEmpty) {
      final next = pending.removeLast();
      if (next == cell) return true;
      if (seen.add(next)) pending.addAll(precedentsOf(next));
    }
    return false;
  }

  /// The formula cells to recalculate after [changed] gets a new value, in
  /// the order to recalculate them. [changed] itself is not included.
  ///
  /// Breadth-first, so the cells that read [changed] directly come before
  /// the cells that read those.
  List<CellAddress> recalcOrder(CellAddress changed) {
    final order = <CellAddress>[];
    final seen = <CellAddress>{changed};
    final queue = Queue<CellAddress>()..add(changed);
    while (queue.isNotEmpty) {
      for (final reader in dependentsOf(queue.removeFirst())) {
        if (seen.add(reader)) {
          order.add(reader);
          queue.add(reader);
        }
      }
    }
    return order;
  }

  /// [cells] ordered so each comes after the cells it reads, for
  /// evaluating a whole sheet at once. Cells in a cycle come out in an
  /// arbitrary order among themselves; the sheet marks them #CYCLE!.
  List<CellAddress> orderAll(Iterable<CellAddress> cells) {
    final wanted = cells.toSet();
    final order = <CellAddress>[];
    final done = <CellAddress>{};
    final active = <CellAddress>{};

    void visit(CellAddress cell) {
      if (done.contains(cell) || !active.add(cell)) return;
      for (final precedent in precedentsOf(cell)) {
        visit(precedent);
      }
      active.remove(cell);
      done.add(cell);
      if (wanted.contains(cell)) order.add(cell);
    }

    for (final cell in wanted) {
      visit(cell);
    }
    return order;
  }

  void clear() {
    _precedents.clear();
    _dependents.clear();
  }
}
