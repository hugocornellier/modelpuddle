import 'package:flutter/material.dart';

import 'grocery_item.dart';
import 'list_options.dart';
import 'shopping_list.dart';
import 'widgets/add_item_bar.dart';
import 'widgets/item_tile.dart';
import 'widgets/summary_bar.dart';
import 'widgets/view_controls.dart';

/// The one screen: add bar, view controls, summary and the list.
class BasketScreen extends StatefulWidget {
  const BasketScreen({super.key, required this.list});

  final ShoppingList list;

  @override
  State<BasketScreen> createState() => _BasketScreenState();
}

class _BasketScreenState extends State<BasketScreen> {
  // How the list is shown is screen state; the list itself is not.
  var _options = const ListOptions();

  void _setOptions(ListOptions options) {
    if (options == _options) return;
    setState(() => _options = options);
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: widget.list,
      builder: (context, _) {
        final list = widget.list;
        final shown = _options.apply(list.items);
        return Scaffold(
          appBar: AppBar(title: const Text('Basket')),
          body: Column(
            children: [
              AddItemBar(onAdd: list.add),
              ViewControls(options: _options, onChanged: _setOptions),
              SummaryBar(
                total: list.length,
                ticked: list.tickedCount,
                onClearTicked: list.clearTicked,
              ),
              const Divider(height: 1),
              Expanded(
                child: shown.isEmpty
                    ? _EmptyMessage(everythingHidden: list.length > 0)
                    : ListView.builder(
                        itemCount: shown.length,
                        itemBuilder: (context, index) =>
                            _buildRow(shown[index], index),
                      ),
              ),
            ],
          ),
        );
      },
    );
  }

  Widget _buildRow(GroceryItem item, int index) {
    final list = widget.list;
    return ItemTile(
      item: item,
      onToggle: () => list.toggleAt(index),
      onRemove: () => list.removeAt(index),
      onQuantityChanged: (quantity) => list.setQuantityAt(index, quantity),
      onNoteChanged: (note) => list.setNoteAt(index, note),
    );
  }
}

class _EmptyMessage extends StatelessWidget {
  const _EmptyMessage({required this.everythingHidden});

  final bool everythingHidden;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(32),
        child: Text(
          everythingHidden
              ? 'Everything left is ticked off.'
              : 'Your list is empty. Add something above.',
          textAlign: TextAlign.center,
          style: theme.textTheme.bodyLarge
              ?.copyWith(color: theme.colorScheme.outline),
        ),
      ),
    );
  }
}
