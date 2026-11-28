/// One logical line of a calendar file, after unfolding.
class SourceLine {
  const SourceLine(this.number, this.text);

  /// The 1-based number of the physical line this logical line starts on.
  final int number;

  final String text;

  SourceLine extend(String more) => SourceLine(number, text + more);

  @override
  String toString() => 'line $number: $text';
}

final _lineBreak = RegExp(r'\r\n|\n|\r');

/// Splits [source] into logical lines.
///
/// Calendar files wrap long lines: a physical line that starts with
/// whitespace continues the line before it. Blank lines are skipped, and a
/// byte order mark at the start of the file is ignored.
List<SourceLine> unfoldLines(String source) {
  if (source.startsWith('﻿')) source = source.substring(1);
  final physical = source.split(_lineBreak);
  final lines = <SourceLine>[];
  for (var i = 0; i < physical.length; i++) {
    final text = physical[i];
    if (text.isEmpty) continue;
    if (lines.isNotEmpty && text.startsWith(' ')) {
      lines.last = lines.last.extend(text.trimLeft());
    } else {
      lines.add(SourceLine(i + 1, text));
    }
  }
  return lines;
}
