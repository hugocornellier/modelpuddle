import 'package:flutter/material.dart';

import '../grocery_item.dart';
import 'quantity_stepper.dart';

/// One row of the list: tick box, name, aisle, note, quantity and a bin.
class ItemTile extends StatefulWidget {
  const ItemTile({
    super.key,
    required this.item,
    required this.onToggle,
    required this.onRemove,
    required this.onQuantityChanged,
    required this.onNoteChanged,
  });

  final GroceryItem item;
  final VoidCallback onToggle;
  final VoidCallback onRemove;
  final ValueChanged<int> onQuantityChanged;
  final ValueChanged<String> onNoteChanged;

  @override
  State<ItemTile> createState() => _ItemTileState();
}

class _ItemTileState extends State<ItemTile> {
  // The note is edited in place, so the field owns its own controller
  // and reports each change upwards.
  late final TextEditingController _note;
  final _noteFocus = FocusNode();

  @override
  void initState() {
    super.initState();
    _note = TextEditingController(text: widget.item.note);
  }

  @override
  void dispose() {
    _note.dispose();
    _noteFocus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final item = widget.item;
    final theme = Theme.of(context);
    final muted = theme.colorScheme.outline;
    return ListTile(
      contentPadding: const EdgeInsets.only(left: 8, right: 4),
      leading: Checkbox(
        value: item.ticked,
        onChanged: (_) => widget.onToggle(),
      ),
      title: Text(
        item.name,
        style: item.ticked
            ? TextStyle(decoration: TextDecoration.lineThrough, color: muted)
            : null,
      ),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            item.aisle.label,
            style: theme.textTheme.labelSmall?.copyWith(color: muted),
          ),
          TextField(
            controller: _note,
            focusNode: _noteFocus,
            onChanged: widget.onNoteChanged,
            textInputAction: TextInputAction.done,
            onSubmitted: (_) => _noteFocus.unfocus(),
            style: theme.textTheme.bodySmall,
            decoration: const InputDecoration(
              hintText: 'Add a note',
              isDense: true,
              border: InputBorder.none,
              contentPadding: EdgeInsets.symmetric(vertical: 4),
            ),
          ),
        ],
      ),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          QuantityStepper(
            value: item.quantity,
            onChanged: widget.onQuantityChanged,
          ),
          IconButton(
            icon: const Icon(Icons.delete_outline),
            tooltip: 'Remove',
            onPressed: widget.onRemove,
          ),
        ],
      ),
    );
  }
}
