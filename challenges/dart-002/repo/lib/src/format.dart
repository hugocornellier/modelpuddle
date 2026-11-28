/// Number formats for display, such as `#,##0.00` or `0%`.
library;

import 'functions.dart' show roundHalfAway;
import 'values.dart' show generalNumber;

class NumberFormat {
  const NumberFormat._({
    this.decimals,
    this.grouping = false,
    this.percent = false,
    this.prefix = '',
    this.suffix = '',
    this.negativeInParentheses = false,
  });

  /// Up to 10 significant digits, no grouping.
  static const general = NumberFormat._();

  /// A fixed number of decimals, optionally with thousands separators.
  const NumberFormat.fixed(int decimals, {bool grouping = false})
      : this._(decimals: decimals, grouping: grouping);

  /// Parses a pattern: `0`, `0.00`, `#,##0`, `0.0%`, `$#,##0.00`,
  /// `0.0 "kg"`, or two sections such as `#,##0;(#,##0)` where the second
  /// says how negatives look (only parentheses are supported there).
  factory NumberFormat.pattern(String pattern) {
    final sections = pattern.split(';');
    if (sections.length > 2) {
      throw FormatException('Too many sections', pattern);
    }
    final positive = _Section.parse(sections[0], pattern);
    var parentheses = false;
    if (sections.length == 2) {
      final negative = sections[1].trim();
      if (!negative.startsWith('(') || !negative.endsWith(')')) {
        throw FormatException('Unsupported negative section', pattern);
      }
      parentheses = true;
    }
    return NumberFormat._(
      decimals: positive.decimals,
      grouping: positive.grouping,
      percent: positive.percent,
      prefix: positive.prefix,
      suffix: positive.suffix,
      negativeInParentheses: parentheses,
    );
  }

  /// Null for the general format.
  final int? decimals;
  final bool grouping;
  final bool percent;
  final String prefix;
  final String suffix;
  final bool negativeInParentheses;

  String format(double number) {
    final places = decimals;
    if (places == null) return generalNumber(number);
    final scaled = percent ? number * 100 : number;
    final rounded = roundHalfAway(scaled.abs(), places);
    final fixed = rounded.toStringAsFixed(places);
    final dot = fixed.indexOf('.');
    var whole = dot < 0 ? fixed : fixed.substring(0, dot);
    final fraction = dot < 0 ? '' : fixed.substring(dot);
    if (grouping) whole = _group(whole);
    final body = '$prefix$whole$fraction${percent ? '%' : ''}$suffix';
    if (scaled >= 0 || rounded == 0) return body;
    return negativeInParentheses ? '($body)' : '-$body';
  }

  @override
  bool operator ==(Object other) =>
      other is NumberFormat &&
      other.decimals == decimals &&
      other.grouping == grouping &&
      other.percent == percent &&
      other.prefix == prefix &&
      other.suffix == suffix &&
      other.negativeInParentheses == negativeInParentheses;

  @override
  int get hashCode => Object.hash(
      decimals, grouping, percent, prefix, suffix, negativeInParentheses);
}

String _group(String digits) {
  final buffer = StringBuffer();
  for (var i = 0; i < digits.length; i++) {
    if (i > 0 && (digits.length - i) % 3 == 0) buffer.write(',');
    buffer.write(digits[i]);
  }
  return buffer.toString();
}

class _Section {
  _Section(this.prefix, this.suffix, this.decimals, this.grouping,
      this.percent);

  final String prefix;
  final String suffix;
  final int decimals;
  final bool grouping;
  final bool percent;

  static _Section parse(String section, String pattern) {
    final prefix = StringBuffer();
    final suffix = StringBuffer();
    var inNumber = false, afterNumber = false;
    var grouping = false, percent = false, decimals = 0, seenDot = false;
    var i = 0;
    while (i < section.length) {
      final char = section[i];
      if (char == '"') {
        final close = section.indexOf('"', i + 1);
        if (close < 0) throw FormatException('Unterminated quote', pattern);
        (afterNumber || inNumber ? suffix : prefix)
            .write(section.substring(i + 1, close));
        if (inNumber) {
          inNumber = false;
          afterNumber = true;
        }
        i = close + 1;
        continue;
      }
      if (char == '0' || char == '#' || char == ',' || char == '.') {
        if (afterNumber) {
          throw FormatException('Digits after the suffix', pattern);
        }
        inNumber = true;
        if (char == ',') {
          if (seenDot) throw FormatException('Comma after the point', pattern);
          grouping = true;
        } else if (char == '.') {
          if (seenDot) throw FormatException('Two decimal points', pattern);
          seenDot = true;
        } else if (seenDot) {
          if (char == '#') {
            throw FormatException('Optional decimals are unsupported', pattern);
          }
          decimals++;
        }
      } else if (char == '%') {
        percent = true;
        if (inNumber) {
          inNumber = false;
          afterNumber = true;
        }
      } else {
        if (inNumber) {
          inNumber = false;
          afterNumber = true;
        }
        (afterNumber ? suffix : prefix).write(char);
      }
      i++;
    }
    if (!inNumber && !afterNumber) {
      throw FormatException('No digits in format', pattern);
    }
    return _Section(
        prefix.toString(), suffix.toString(), decimals, grouping, percent);
  }
}
