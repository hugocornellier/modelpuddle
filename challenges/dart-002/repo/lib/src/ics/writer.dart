import 'component.dart';
import 'content_line.dart';

/// The longest line written, not counting the line break.
const maxLineLength = 75;

/// Writes [line] as one or more physical lines, each ending in CRLF.
///
/// A line longer than [maxLineLength] is wrapped: the rest goes on the next
/// line, after a single space that readers remove again. Wrapping never
/// splits a surrogate pair.
String foldLine(String line) {
  if (line.length <= maxLineLength) return '$line\r\n';
  final out = StringBuffer();
  var start = 0;
  var width = maxLineLength;
  while (start < line.length) {
    var end = start + width;
    if (end >= line.length) {
      end = line.length;
    } else if (_isHighSurrogate(line.codeUnitAt(end - 1))) {
      end--;
    }
    if (start > 0) out.write(' ');
    out
      ..write(line.substring(start, end))
      ..write('\r\n');
    start = end;
    // Continuation lines start with the space, so they carry one character less.
    width = maxLineLength - 1;
  }
  return out.toString();
}

bool _isHighSurrogate(int unit) => unit >= 0xD800 && unit <= 0xDBFF;

/// Writes [component] and everything in it.
String writeComponent(Component component) {
  final out = StringBuffer();
  void write(Component c) {
    out.write(foldLine('BEGIN:${c.name}'));
    for (final property in c.properties) {
      out.write(foldLine(property.toString()));
    }
    c.children.forEach(write);
    out.write(foldLine('END:${c.name}'));
  }

  write(component);
  return out.toString();
}

/// A parameter for [ContentLine]s built in code.
Parameter param(String name, String value) => Parameter(name, [value]);
