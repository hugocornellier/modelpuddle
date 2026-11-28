import 'package:flutter/material.dart';

import 'src/basket_screen.dart';
import 'src/shopping_list.dart';

void main() => runApp(const BasketApp());

/// Root of the app. The list lives as long as the app does.
class BasketApp extends StatefulWidget {
  const BasketApp({super.key});

  @override
  State<BasketApp> createState() => _BasketAppState();
}

class _BasketAppState extends State<BasketApp> {
  final _list = ShoppingList();

  @override
  void dispose() {
    _list.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Basket',
      debugShowCheckedModeBanner: false,
      theme: ThemeData(
        colorSchemeSeed: const Color(0xFF2E7D32),
        useMaterial3: true,
      ),
      home: BasketScreen(list: _list),
    );
  }
}
