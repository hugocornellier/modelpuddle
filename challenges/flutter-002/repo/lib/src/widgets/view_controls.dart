import 'package:flutter/material.dart';

import '../list_options.dart';

/// Sort order and the "Hide ticked" filter.
class ViewControls extends StatelessWidget {
  const ViewControls({
    super.key,
    required this.options,
    required this.onChanged,
  });

  final ListOptions options;
  final ValueChanged<ListOptions> onChanged;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
      child: Wrap(
        spacing: 12,
        runSpacing: 8,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          SegmentedButton<SortOrder>(
            showSelectedIcon: false,
            segments: [
              for (final order in SortOrder.values)
                ButtonSegment(value: order, label: Text(order.label)),
            ],
            selected: {options.sort},
            onSelectionChanged: (selection) =>
                onChanged(options.copyWith(sort: selection.single)),
          ),
          FilterChip(
            label: const Text('Hide ticked'),
            selected: options.hideTicked,
            onSelected: (value) => onChanged(options.copyWith(hideTicked: value)),
          ),
        ],
      ),
    );
  }
}
