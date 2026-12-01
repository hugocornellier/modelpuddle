import 'durations.dart';

const weekdayNames = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
const monthNames = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

String _two(int value) => value.toString().padLeft(2, '0');

int _int(String text, int from, int to) {
  final value = int.tryParse(text.substring(from, to));
  if (value == null || text.substring(from, to).contains(RegExp(r'\D'))) {
    throw FormatException('not a number', text, from);
  }
  return value;
}

/// A calendar day with no time zone.
class CalDate implements Comparable<CalDate> {
  CalDate(this.year, this.month, this.day) {
    if (month < 1 || month > 12 || day < 1 || day > daysInMonth(year, month)) {
      throw FormatException('no such day: $year-$month-$day');
    }
  }

  /// Parses the `YYYYMMDD` form used in calendar files.
  factory CalDate.parse(String text) {
    if (text.length != 8) throw FormatException('expected YYYYMMDD', text);
    return CalDate(_int(text, 0, 4), _int(text, 4, 6), _int(text, 6, 8));
  }

  factory CalDate._fromUtc(DateTime utc) => CalDate(utc.year, utc.month, utc.day);

  final int year;
  final int month;
  final int day;

  static bool isLeapYear(int year) => year % 4 == 0 && (year % 100 != 0 || year % 400 == 0);

  static int daysInMonth(int year, int month) => switch (month) {
        2 => isLeapYear(year) ? 29 : 28,
        4 || 6 || 9 || 11 => 30,
        _ => 31,
      };

  DateTime get _utc => DateTime.utc(year, month, day);

  /// 1 for Monday up to 7 for Sunday.
  int get weekday => _utc.weekday;

  CalDate addDays(int days) => CalDate._fromUtc(_utc.add(Duration(days: days)));

  /// The number of days from this day to [other]; negative when [other] is earlier.
  int daysUntil(CalDate other) => other._utc.difference(_utc).inDays;

  /// The same day of the month [months] later, or null when that month is too short.
  CalDate? addMonths(int months) {
    final index = year * 12 + month - 1 + months;
    final y = index ~/ 12, m = index % 12 + 1;
    return day <= daysInMonth(y, m) ? CalDate(y, m, day) : null;
  }

  String toIcs() => '${year.toString().padLeft(4, '0')}${_two(month)}${_two(day)}';

  /// For example "Thu 3 Dec 2026".
  String get label => '${weekdayNames[weekday - 1]} $day ${monthNames[month - 1]} $year';

  @override
  int compareTo(CalDate other) =>
      year != other.year ? year - other.year : (month != other.month ? month - other.month : day - other.day);

  bool operator <(CalDate other) => compareTo(other) < 0;

  @override
  bool operator ==(Object other) => other is CalDate && compareTo(other) == 0;

  @override
  int get hashCode => Object.hash(year, month, day);

  @override
  String toString() => '${year.toString().padLeft(4, '0')}-${_two(month)}-${_two(day)}';
}

/// A time of day, to the second.
class CalTime implements Comparable<CalTime> {
  CalTime(this.hour, this.minute, [this.second = 0]) {
    // A second of 60 is a leap second, which calendar files may contain.
    if (hour < 0 || hour > 23 || minute < 0 || minute > 59 || second < 0 || second > 60) {
      throw FormatException('no such time: $hour:$minute:$second');
    }
  }

  factory CalTime.parse(String text) {
    if (text.length != 6) throw FormatException('expected HHMMSS', text);
    return CalTime(_int(text, 0, 2), _int(text, 2, 4), _int(text, 4, 6));
  }

  final int hour;
  final int minute;
  final int second;

  int get secondOfDay => hour * 3600 + minute * 60 + second;

  String toIcs() => '${_two(hour)}${_two(minute)}${_two(second)}';

  /// For example "09:30".
  String get label => '${_two(hour)}:${_two(minute)}';

  @override
  int compareTo(CalTime other) => secondOfDay - other.secondOfDay;

  @override
  bool operator ==(Object other) => other is CalTime && compareTo(other) == 0;

  @override
  int get hashCode => secondOfDay;

  @override
  String toString() => '${_two(hour)}:${_two(minute)}:${_two(second)}';
}

/// A start or end as written in a calendar file: a whole day, a floating
/// local time, or a UTC time. Times are kept as written and never converted
/// between zones; [zone] keeps a TZID parameter for display.
class CalDateTime implements Comparable<CalDateTime> {
  CalDateTime(this.date, [this.time, this.utc = false, this.zone]) {
    if (time == null && utc) throw ArgumentError('a whole day has no UTC form');
  }

  /// Parses `YYYYMMDD`, `YYYYMMDDTHHMMSS` or `YYYYMMDDTHHMMSSZ`.
  ///
  /// With [dateOnly] (a `VALUE=DATE` parameter) only the first form is accepted.
  factory CalDateTime.parse(String text, {bool dateOnly = false, String? zone}) {
    if (dateOnly || text.length == 8) {
      if (text.length != 8) throw FormatException('expected a date', text);
      return CalDateTime(CalDate.parse(text));
    }
    final utc = text.endsWith('Z');
    final body = utc ? text.substring(0, text.length - 1) : text;
    if (body.length != 15 || body[8] != 'T') throw FormatException('expected a date-time', text);
    return CalDateTime(CalDate.parse(body.substring(0, 8)), CalTime.parse(body.substring(9)), utc, zone);
  }

  final CalDate date;

  /// The time of day, or null for a whole day.
  final CalTime? time;

  final bool utc;

  final String? zone;

  bool get isAllDay => time == null;

  CalDateTime withDate(CalDate other) => CalDateTime(other, time, utc, zone);

  /// Adds [duration]. A whole day stays a whole day; only the days count.
  CalDateTime add(CalDuration duration) {
    final sign = duration.negative ? -1 : 1;
    final t = time;
    if (t == null) return CalDateTime(date.addDays(sign * duration.days));
    final total = t.secondOfDay + sign * (duration.days * 86400 + duration.seconds);
    final dayShift = total < 0 ? -((86399 - total) ~/ 86400) : total ~/ 86400;
    final second = total - dayShift * 86400;
    return CalDateTime(
        date.addDays(dayShift), CalTime(second ~/ 3600, second ~/ 60 % 60, second % 60), utc, zone);
  }

  /// Seconds from this to [other]; a whole day counts from midnight.
  int secondsUntil(CalDateTime other) =>
      date.daysUntil(other.date) * 86400 + (other.time?.secondOfDay ?? 0) - (time?.secondOfDay ?? 0);

  String toIcs() {
    final t = time;
    return t == null ? date.toIcs() : '${date.toIcs()}T${t.toIcs()}${utc ? 'Z' : ''}';
  }

  @override
  int compareTo(CalDateTime other) {
    final byDate = date.compareTo(other.date);
    if (byDate != 0) return byDate;
    // A whole day sorts before any time on that day.
    return (time?.secondOfDay ?? -1) - (other.time?.secondOfDay ?? -1);
  }

  @override
  bool operator ==(Object other) =>
      other is CalDateTime && other.date == date && other.time == time && other.utc == utc;

  @override
  int get hashCode => Object.hash(date, time, utc);

  @override
  String toString() => toIcs();
}
