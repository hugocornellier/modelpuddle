import 'package:flutter/material.dart';

/// Text field and button for putting a new item on the list.
class AddItemBar extends StatefulWidget {
  const AddItemBar({super.key, required this.onAdd});

  /// Called with the typed text. Returns whether it was accepted.
  final bool Function(String name) onAdd;

  @override
  State<AddItemBar> createState() => _AddItemBarState();
}

class _AddItemBarState extends State<AddItemBar> {
  final _controller = TextEditingController();
  final _focus = FocusNode();
  String? _error;

  void _submit() {
    if (widget.onAdd(_controller.text)) {
      _controller.clear();
      setState(() => _error = null);
    } else {
      setState(() => _error = 'Type a name first');
    }
    // Keep the keyboard up for the next item.
    _focus.requestFocus();
  }

  @override
  void dispose() {
    _controller.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: TextField(
              controller: _controller,
              focusNode: _focus,
              textCapitalization: TextCapitalization.sentences,
              textInputAction: TextInputAction.done,
              onSubmitted: (_) => _submit(),
              onChanged: (_) {
                if (_error != null) setState(() => _error = null);
              },
              decoration: InputDecoration(
                labelText: 'Add an item',
                errorText: _error,
                border: const OutlineInputBorder(),
                isDense: true,
              ),
            ),
          ),
          const SizedBox(width: 12),
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: FilledButton(
              onPressed: _submit,
              child: const Text('Add'),
            ),
          ),
        ],
      ),
    );
  }
}
