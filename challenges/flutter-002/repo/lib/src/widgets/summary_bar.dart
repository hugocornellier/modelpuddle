import 'package:flutter/material.dart';

/// "2 of 5 in the basket", with a shortcut to clear what is done.
class SummaryBar extends StatelessWidget {
  const SummaryBar({
    super.key,
    required this.total,
    required this.ticked,
    required this.onClearTicked,
  });

  final int total;
  final int ticked;
  final VoidCallback onClearTicked;

  String get _text {
    if (total == 0) return 'Nothing on the list yet';
    if (ticked == total) return 'All $total in the basket';
    return '$ticked of $total in the basket';
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(left: 16, right: 8),
      child: Row(
        children: [
          Expanded(
            child: Text(_text, style: Theme.of(context).textTheme.bodyMedium),
          ),
          TextButton(
            onPressed: ticked > 0 ? onClearTicked : null,
            child: const Text('Clear ticked'),
          ),
        ],
      ),
    );
  }
}
