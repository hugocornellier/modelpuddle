import 'package:flutter/foundation.dart';

import 'grocery_item.dart';

enum SortOrder {
  added('Added'),
  name('Name'),
  aisle('Aisle');

  const SortOrder(this.label);

  final String label;
}

/// How the list is shown. Applying it never changes the list itself.
@immutable
class ListOptions {
  const ListOptions({this.sort = SortOrder.added, this.hideTicked = false});

  final SortOrder sort;
  final bool hideTicked;

  ListOptions copyWith({SortOrder? sort, bool? hideTicked}) => ListOptions(
        sort: sort ?? this.sort,
        hideTicked: hideTicked ?? this.hideTicked,
      );

  /// The rows to show, top to bottom.
  List<GroceryItem> apply(List<GroceryItem> items) {
    final shown = [
      for (final item in items)
        if (!hideTicked || !item.ticked) item,
    ];
    switch (sort) {
      case SortOrder.added:
        break;
      case SortOrder.name:
        shown.sort(_byName);
      case SortOrder.aisle:
        shown.sort((a, b) {
          final byAisle = a.aisle.index.compareTo(b.aisle.index);
          return byAisle != 0 ? byAisle : _byName(a, b);
        });
    }
    return shown;
  }

  @override
  bool operator ==(Object other) =>
      other is ListOptions &&
      other.sort == sort &&
      other.hideTicked == hideTicked;

  @override
  int get hashCode => Object.hash(sort, hideTicked);
}

// Case-insensitive, then oldest first so equal names keep a fixed order.
int _byName(GroceryItem a, GroceryItem b) {
  final byName = a.name.toLowerCase().compareTo(b.name.toLowerCase());
  return byName != 0 ? byName : a.id.compareTo(b.id);
}
