import '../ics/text_codec.dart';

final _lineBreaks = RegExp(r'\r\n?');
final _trailingSpace = RegExp(r'[ \t]+$', multiLine: true);

/// Tidies a multi-line text such as a description for display.
///
/// Windows and old Mac line breaks become `\n`, spaces at the end of a line
/// go, and blank lines at the start and the end are dropped. Some calendar
/// apps write the two characters `\n` instead of a real line break; those
/// become line breaks too.
String cleanMultiline(String text) {
  final unified = unescapeText(text).replaceAll(_lineBreaks, '\n').replaceAll(_trailingSpace, '');
  final lines = unified.split('\n');
  var first = 0, last = lines.length;
  while (first < last && lines[first].isEmpty) {
    first++;
  }
  while (last > first && lines[last - 1].isEmpty) {
    last--;
  }
  return lines.sublist(first, last).join('\n');
}

/// [text] on one line: line breaks and runs of spaces become one space.
String singleLine(String text) => text.replaceAll(RegExp(r'\s+'), ' ').trim();

/// Cuts [text] to at most [width] characters, ending in "..." when cut.
String shorten(String text, int width) {
  if (text.length <= width) return text;
  if (width <= 3) return text.substring(0, width);
  return '${text.substring(0, width - 3).trimRight()}...';
}
