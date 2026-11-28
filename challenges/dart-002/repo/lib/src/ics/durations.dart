/// A calendar duration such as `PT1H30M` or `-P1D`.
///
/// Days and seconds are kept apart, as calendar files do: a day is a calendar
/// day, not 86400 seconds, when a whole-day event moves.
class CalDuration implements Comparable<CalDuration> {
  const CalDuration({this.days = 0, this.seconds = 0, this.negative = false});

  static const zero = CalDuration();

  /// Parses `[+|-]P[nW]` or `[+|-]P[nD][T[nH][nM][nS]]`.
  factory CalDuration.parse(String text) {
    var i = 0;
    var negative = false;
    if (i < text.length && (text[i] == '+' || text[i] == '-')) {
      negative = text[i] == '-';
      i++;
    }
    if (i >= text.length || text[i] != 'P') throw FormatException('expected P', text, i);
    i++;
    var days = 0, seconds = 0, inTime = false, any = false;
    var lastUnit = -1;
    while (i < text.length) {
      if (text[i] == 'T') {
        if (inTime) throw FormatException('second T', text, i);
        inTime = true;
        i++;
        continue;
      }
      final start = i;
      while (i < text.length && text.codeUnitAt(i) >= 0x30 && text.codeUnitAt(i) <= 0x39) {
        i++;
      }
      if (i == start || i == text.length) throw FormatException('expected a number and a unit', text, start);
      final amount = int.parse(text.substring(start, i));
      final unit = text[i++];
      final order = inTime ? 'HMS'.indexOf(unit) + 2 : 'WD'.indexOf(unit);
      if (order < (inTime ? 2 : 0) || order <= lastUnit) throw FormatException('unexpected $unit', text, i - 1);
      lastUnit = order;
      any = true;
      switch (unit) {
        case 'W':
          days += 7 * amount;
        case 'D':
          days += amount;
        case 'H':
          seconds += 3600 * amount;
        case 'M':
          seconds += 60 * amount;
        case 'S':
          seconds += amount;
      }
    }
    if (!any) throw FormatException('empty duration', text);
    return CalDuration(days: days, seconds: seconds, negative: negative);
  }

  final int days;
  final int seconds;
  final bool negative;

  int get _signedSeconds => (negative ? -1 : 1) * (days * 86400 + seconds);

  bool get isZero => days == 0 && seconds == 0;

  String toIcs() {
    if (isZero) return 'PT0S';
    final buffer = StringBuffer(negative ? '-P' : 'P');
    if (days > 0) buffer.write(days % 7 == 0 && seconds == 0 ? '${days ~/ 7}W' : '${days}D');
    if (seconds > 0) {
      buffer.write('T');
      final h = seconds ~/ 3600, m = seconds ~/ 60 % 60, s = seconds % 60;
      if (h > 0) buffer.write('${h}H');
      if (m > 0) buffer.write('${m}M');
      if (s > 0) buffer.write('${s}S');
    }
    return buffer.toString();
  }

  /// For example "1 h 30 min" or "2 days".
  String get label {
    if (isZero) return '0 min';
    final parts = <String>[
      if (days > 0) days == 1 ? '1 day' : '$days days',
      if (seconds >= 3600) '${seconds ~/ 3600} h',
      if (seconds % 3600 >= 60) '${seconds % 3600 ~/ 60} min',
      if (seconds % 60 > 0) '${seconds % 60} s',
    ];
    return '${negative ? '-' : ''}${parts.join(' ')}';
  }

  @override
  int compareTo(CalDuration other) => _signedSeconds - other._signedSeconds;

  @override
  bool operator ==(Object other) =>
      other is CalDuration && other.days == days && other.seconds == seconds && other.negative == negative;

  @override
  int get hashCode => Object.hash(days, seconds, negative);

  @override
  String toString() => toIcs();
}
