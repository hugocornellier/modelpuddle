/// Escaping rules for TEXT values and parameter values.
library;

/// Decodes a TEXT value as written in a calendar file.
///
/// `\\`, `\;` and `\,` stand for the character after the backslash, and `\n`
/// or `\N` for a line break. A backslash before anything else is kept as it
/// is, so text from careless exporters survives.
String unescapeText(String raw) {
  if (!raw.contains(r'\')) return raw;
  final out = StringBuffer();
  for (var i = 0; i < raw.length; i++) {
    final char = raw[i];
    if (char != r'\' || i + 1 == raw.length) {
      out.write(char);
      continue;
    }
    final next = raw[i + 1];
    switch (next) {
      case 'n' || 'N':
        out.write('\n');
      case r'\' || ';' || ',':
        out.write(next);
      default:
        out
          ..write(char)
          ..write(next);
    }
    i++;
  }
  return out.toString();
}

/// Encodes [text] as a TEXT value: the reverse of [unescapeText].
String escapeText(String text) {
  final out = StringBuffer();
  for (var i = 0; i < text.length; i++) {
    final char = text[i];
    switch (char) {
      case r'\':
        out.write(r'\\');
      case ';':
        out.write(r'\;');
      case ',':
        out.write(r'\,');
      case '\n':
        out.write(r'\n');
      case '\r':
        // A Windows line break is written once, as \n.
        if (i + 1 == text.length || text[i + 1] != '\n') out.write(r'\n');
      default:
        out.write(char);
    }
  }
  return out.toString();
}

/// Removes the `^` encoding of RFC 6868 from a parameter value:
/// `^n` is a line break, `^'` a double quote and `^^` a caret.
String decodeParamValue(String raw) {
  if (!raw.contains('^')) return raw;
  final out = StringBuffer();
  for (var i = 0; i < raw.length; i++) {
    final char = raw[i];
    if (char == '^' && i + 1 < raw.length) {
      final next = raw[i + 1];
      final decoded = switch (next) { 'n' => '\n', "'" => '"', '^' => '^', _ => null };
      if (decoded != null) {
        out.write(decoded);
        i++;
        continue;
      }
    }
    out.write(char);
  }
  return out.toString();
}

/// Encodes a parameter value, quoting it when it holds `:`, `;` or `,`.
String encodeParamValue(String value) {
  final encoded = value.replaceAll('^', '^^').replaceAll('"', "^'").replaceAll('\n', '^n');
  final quote = encoded.contains(RegExp('[:;,]')) || encoded != encoded.trim();
  return quote ? '"$encoded"' : encoded;
}
