import 'source_lines.dart';
import 'text_codec.dart';

/// A property parameter such as `CN="Lee, Sam"` or `MEMBER="a","b"`.
class Parameter {
  const Parameter(this.name, this.values);

  /// The parameter name in upper case.
  final String name;

  /// The values, unquoted, with `^` encoding removed.
  final List<String> values;

  String get value => values.join(',');

  @override
  String toString() => '$name=${values.map(encodeParamValue).join(',')}';
}

/// A parsed `NAME;PARAM=value:value` line.
class ContentLine {
  ContentLine(this.name, this.value, {this.parameters = const [], this.number = 0});

  /// The property name in upper case.
  final String name;

  final List<Parameter> parameters;

  /// The value as written in the file: TEXT values are still escaped.
  final String value;

  /// The line it came from, or 0 for a line built in code.
  final int number;

  /// The first value of parameter [name], or null when it is missing.
  String? param(String name) {
    for (final parameter in parameters) {
      if (parameter.name == name) return parameter.values.isEmpty ? '' : parameter.values.first;
    }
    return null;
  }

  /// Whether parameter [name] has the value [value], ignoring case.
  bool hasParam(String name, String value) {
    final upper = value.toUpperCase();
    return parameters.any((p) => p.name == name && p.values.any((v) => v.toUpperCase() == upper));
  }

  @override
  String toString() {
    final buffer = StringBuffer(name);
    for (final parameter in parameters) {
      buffer
        ..write(';')
        ..write(parameter);
    }
    return (buffer..write(':')..write(value)).toString();
  }
}

class ContentLineException implements FormatException {
  ContentLineException(this.number, this.message, [this.source]);

  final int number;

  @override
  final String message;

  @override
  final String? source;

  @override
  int? get offset => null;

  @override
  String toString() => 'line $number: $message';
}

bool _isNameChar(int unit) =>
    (unit >= 0x41 && unit <= 0x5A) || // A-Z
    (unit >= 0x61 && unit <= 0x7A) || // a-z
    (unit >= 0x30 && unit <= 0x39) || // 0-9
    unit == 0x2D; // -

/// Parses one logical line. Throws [ContentLineException] when the line is
/// not `NAME[;PARAM=VALUE...]:VALUE`.
ContentLine parseContentLine(SourceLine source) {
  final text = source.text;
  Never fail(String why) => throw ContentLineException(source.number, why, text);

  int nameEnd(int from) {
    var end = from;
    while (end < text.length && _isNameChar(text.codeUnitAt(end))) {
      end++;
    }
    return end;
  }

  var i = nameEnd(0);
  if (i == 0) fail('expected a property name');
  final name = text.substring(0, i).toUpperCase();
  final parameters = <Parameter>[];
  while (i < text.length && text[i] == ';') {
    final end = nameEnd(i + 1);
    if (end == i + 1) fail('expected a parameter name after ;');
    final paramName = text.substring(i + 1, end).toUpperCase();
    if (end >= text.length || text[end] != '=') fail('expected = after $paramName');
    i = end + 1;
    final values = <String>[];
    while (true) {
      if (i < text.length && text[i] == '"') {
        final close = text.indexOf('"', i + 1);
        if (close < 0) fail('unclosed quote in $paramName');
        values.add(decodeParamValue(text.substring(i + 1, close)));
        i = close + 1;
      } else {
        var stop = i;
        while (stop < text.length && !',;:'.contains(text[stop])) {
          if (text[stop] == '"') fail('stray quote in $paramName');
          stop++;
        }
        values.add(decodeParamValue(text.substring(i, stop)));
        i = stop;
      }
      if (i < text.length && text[i] == ',') {
        i++;
        continue;
      }
      break;
    }
    parameters.add(Parameter(paramName, values));
  }
  if (i >= text.length || text[i] != ':') fail('expected : after $name');
  return ContentLine(name, text.substring(i + 1), parameters: parameters, number: source.number);
}
