import 'date_values.dart';

enum Frequency { daily, weekly, monthly, yearly }

const _dayCodes = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'];

/// The subset of RRULE that daybook understands: FREQ, INTERVAL, COUNT,
/// UNTIL, and BYDAY for weekly rules. Other parts are kept in [extra] and
/// written back unchanged, but do not affect [occurrences].
class RecurrenceRule {
  RecurrenceRule(this.frequency,
      {this.interval = 1, this.count, this.until, List<int> byWeekday = const [], Map<String, String>? extra})
      : byWeekday = List.unmodifiable(byWeekday.toSet().toList()..sort()),
        extra = Map.unmodifiable(extra ?? const {}) {
    if (interval < 1) throw FormatException('INTERVAL must be at least 1');
    if (count != null && until != null) throw FormatException('COUNT and UNTIL together');
  }

  factory RecurrenceRule.parse(String text) {
    Frequency? frequency;
    var interval = 1;
    int? count;
    CalDateTime? until;
    var byWeekday = <int>[];
    final extra = <String, String>{};
    for (final part in text.split(';')) {
      if (part.isEmpty) continue;
      final eq = part.indexOf('=');
      if (eq <= 0) throw FormatException('expected NAME=VALUE', part);
      final name = part.substring(0, eq).toUpperCase();
      final value = part.substring(eq + 1);
      switch (name) {
        case 'FREQ':
          frequency = Frequency.values.where((f) => f.name.toUpperCase() == value.toUpperCase()).firstOrNull;
          if (frequency == null) throw FormatException('unsupported FREQ', value);
        case 'INTERVAL':
          interval = _positive(value);
        case 'COUNT':
          count = _positive(value);
        case 'UNTIL':
          until = CalDateTime.parse(value);
        case 'BYDAY':
          byWeekday = [];
          for (final code in value.split(',')) {
            final index = _dayCodes.indexOf(code.toUpperCase());
            if (index < 0) throw FormatException('unsupported BYDAY', code);
            byWeekday.add(index + 1);
          }
        default:
          extra[name] = value;
      }
    }
    if (frequency == null) throw FormatException('RRULE without FREQ', text);
    return RecurrenceRule(frequency,
        interval: interval, count: count, until: until, byWeekday: byWeekday, extra: extra);
  }

  final Frequency frequency;
  final int interval;
  final int? count;
  final CalDateTime? until;

  /// 1 for Monday up to 7 for Sunday, sorted.
  final List<int> byWeekday;

  final Map<String, String> extra;

  /// Safety stop for rules without COUNT or UNTIL.
  static const maxOccurrences = 5000;

  /// The starts of every occurrence, beginning with [start] itself.
  Iterable<CalDateTime> occurrences(CalDateTime start) sync* {
    var produced = 0;
    for (final candidate in _candidates(start)) {
      if (candidate.compareTo(start) < 0) continue;
      final last = until;
      if (last != null && _afterUntil(candidate, last)) return;
      yield candidate;
      produced++;
      if (produced == count || produced == maxOccurrences) return;
    }
  }

  bool _afterUntil(CalDateTime candidate, CalDateTime last) {
    if (last.isAllDay || candidate.isAllDay) return last.date < candidate.date;
    return last.compareTo(candidate) < 0;
  }

  Iterable<CalDateTime> _candidates(CalDateTime start) sync* {
    switch (frequency) {
      case Frequency.daily:
        for (var step = 0;; step += interval) {
          yield start.withDate(start.date.addDays(step));
        }
      case Frequency.weekly:
        final days = byWeekday.isEmpty ? [start.date.weekday] : byWeekday;
        final monday = start.date.addDays(1 - start.date.weekday);
        for (var week = 0;; week += interval) {
          for (final day in days) {
            yield start.withDate(monday.addDays(week * 7 + day - 1));
          }
        }
      case Frequency.monthly:
        for (var step = 0;; step += interval) {
          final date = start.date.addMonths(step);
          if (date != null) yield start.withDate(date);
          if (step > maxOccurrences * 12) return;
        }
      case Frequency.yearly:
        for (var step = 0;; step += interval) {
          final date = start.date.addMonths(12 * step);
          if (date != null) yield start.withDate(date);
          if (step > maxOccurrences * 4) return;
        }
    }
  }

  String toIcs() {
    final parts = <String>['FREQ=${frequency.name.toUpperCase()}'];
    if (interval != 1) parts.add('INTERVAL=$interval');
    if (count != null) parts.add('COUNT=$count');
    if (until != null) parts.add('UNTIL=${until!.toIcs()}');
    if (byWeekday.isNotEmpty) parts.add('BYDAY=${byWeekday.map((d) => _dayCodes[d - 1]).join(',')}');
    extra.forEach((name, value) => parts.add('$name=$value'));
    return parts.join(';');
  }

  /// For example "every 2 weeks on Mon, Wed, 6 times".
  String get label {
    final unit = switch (frequency) {
      Frequency.daily => 'day',
      Frequency.weekly => 'week',
      Frequency.monthly => 'month',
      Frequency.yearly => 'year',
    };
    final buffer = StringBuffer(interval == 1 ? 'every $unit' : 'every $interval ${unit}s');
    if (byWeekday.isNotEmpty) buffer.write(' on ${byWeekday.map((d) => weekdayNames[d - 1]).join(', ')}');
    if (count != null) buffer.write(count == 1 ? ', once' : ', $count times');
    if (until != null) buffer.write(', until ${until!.date.label}');
    return buffer.toString();
  }

  @override
  String toString() => toIcs();
}

int _positive(String text) {
  final value = int.tryParse(text);
  if (value == null || value < 1) throw FormatException('expected a positive number', text);
  return value;
}
