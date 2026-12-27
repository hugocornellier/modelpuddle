import 'aisle.dart';

/// One line on the list. The name and aisle are fixed once it is added;
/// the rest is edited from the list itself.
class GroceryItem {
  GroceryItem({
    required this.id,
    required this.name,
    required this.aisle,
    this.quantity = 1,
    this.note = '',
    this.ticked = false,
  });

  /// Unique for the life of the list, never reused.
  final int id;
  final String name;
  final Aisle aisle;
  int quantity;
  String note;

  /// Already in the basket.
  bool ticked;

  @override
  String toString() => 'GroceryItem($id, $name, x$quantity'
      '${ticked ? ', ticked' : ''}${note.isEmpty ? '' : ', "$note"'})';
}
