import 'package:flutter/material.dart';

import '../shopping_list.dart';

/// Compact minus / count / plus control.
class QuantityStepper extends StatelessWidget {
  const QuantityStepper({
    super.key,
    required this.value,
    required this.onChanged,
  });

  final int value;
  final ValueChanged<int> onChanged;

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        IconButton(
          icon: const Icon(Icons.remove),
          tooltip: 'Fewer',
          visualDensity: VisualDensity.compact,
          onPressed: value > minQuantity ? () => onChanged(value - 1) : null,
        ),
        SizedBox(
          width: 28,
          child: Text(
            '$value',
            textAlign: TextAlign.center,
            style: Theme.of(context).textTheme.titleMedium,
          ),
        ),
        IconButton(
          icon: const Icon(Icons.add),
          tooltip: 'More',
          visualDensity: VisualDensity.compact,
          onPressed: value < maxQuantity ? () => onChanged(value + 1) : null,
        ),
      ],
    );
  }
}
