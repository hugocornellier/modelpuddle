import 'package:flutter/material.dart';

void main() => runApp(const ShoppingApp());

class ShoppingApp extends StatelessWidget {
  const ShoppingApp({super.key});

  @override
  Widget build(BuildContext context) {
    return const MaterialApp(home: ShoppingList());
  }
}

class ShoppingList extends StatefulWidget {
  const ShoppingList({super.key});

  @override
  State<ShoppingList> createState() => _ShoppingListState();
}

class _ShoppingListState extends State<ShoppingList> {
  final _controller = TextEditingController();
  final _items = <String>[];

  void _addItem() {
    final item = _controller.text.trim();
    if (item.isEmpty) return;
    _items.add(item);
    _controller.clear();
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final count = _items.length;
    return Scaffold(
      appBar: AppBar(title: const Text('Shopping list')),
      body: Column(
        children: [
          TextField(controller: _controller),
          ElevatedButton(onPressed: _addItem, child: const Text('Add')),
          Text('$count ${count == 1 ? 'item' : 'items'}'),
          Expanded(
            child: ListView(
              children: [
                for (final item in _items) ListTile(title: Text(item)),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
