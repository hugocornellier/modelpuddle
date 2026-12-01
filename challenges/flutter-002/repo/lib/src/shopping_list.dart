import 'package:flutter/foundation.dart';

import 'aisle.dart';
import 'grocery_item.dart';

const minQuantity = 1;
const maxQuantity = 99;

/// The whole list, in the order things were added.
class ShoppingList extends ChangeNotifier {
  final List<GroceryItem> _items = [];
  int _nextId = 1;

  /// Every item, in the order it was added.
  List<GroceryItem> get items => List.unmodifiable(_items);

  int get length => _items.length;

  int get tickedCount => _items.where((item) => item.ticked).length;

  /// Adds [name], tidied up. Returns false, and adds nothing, when the
  /// name is blank.
  bool add(String name) {
    final clean = name.trim().replaceAll(RegExp(r'\s+'), ' ');
    if (clean.isEmpty) return false;
    _items.add(GroceryItem(
      id: _nextId++,
      name: clean,
      aisle: guessAisle(clean),
    ));
    notifyListeners();
    return true;
  }

  void removeAt(int index) {
    _items.removeAt(index);
    notifyListeners();
  }

  void toggleAt(int index) {
    final item = _items[index];
    item.ticked = !item.ticked;
    notifyListeners();
  }

  void setQuantityAt(int index, int quantity) {
    final item = _items[index];
    final clamped = quantity.clamp(minQuantity, maxQuantity);
    if (clamped == item.quantity) return;
    item.quantity = clamped;
    notifyListeners();
  }

  void setNoteAt(int index, String note) {
    _items[index].note = note;
    notifyListeners();
  }

  /// Drops everything already in the basket.
  void clearTicked() {
    final before = _items.length;
    _items.removeWhere((item) => item.ticked);
    if (_items.length != before) notifyListeners();
  }
}
