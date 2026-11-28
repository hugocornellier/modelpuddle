import '../ics/date_values.dart';
import '../model/calendar.dart';
import '../model/event.dart';

/// One occurrence of an event on a day of the agenda.
class AgendaEntry {
  AgendaEntry(this.event, this.start) : end = event.endOf(start);

  final Event event;
  final CalDateTime start;
  final CalDateTime end;

  bool get isAllDay => start.isAllDay;

  /// Whether this occurrence repeats a recurring event.
  bool get isRepeat => event.recurrence != null && start != event.start;
}

class AgendaDay {
  AgendaDay(this.date, List<AgendaEntry> entries) : entries = List.unmodifiable(entries);

  final CalDate date;

  /// Whole-day entries first, then by start time, then by title.
  final List<AgendaEntry> entries;
}

/// The occurrences that start on [days] days from [from], one [AgendaDay]
/// per day that has any (or per day, with [includeEmptyDays]).
///
/// Cancelled events are left out unless [includeCancelled] is set; [only]
/// keeps the events that have at least one of those categories.
List<AgendaDay> buildAgenda(
  Calendar calendar, {
  required CalDate from,
  int days = 7,
  bool includeCancelled = false,
  bool includeEmptyDays = false,
  Set<String> only = const {},
}) {
  if (days < 1) throw ArgumentError.value(days, 'days', 'must be at least 1');
  final byDay = <CalDate, List<AgendaEntry>>{};
  for (final event in calendar.events) {
    if (event.status == EventStatus.cancelled && !includeCancelled) continue;
    if (only.isNotEmpty && !event.categories.any(only.contains)) continue;
    for (final start in event.starts) {
      final offset = from.daysUntil(start.date);
      if (offset >= days) break;
      if (offset < 0) continue;
      byDay.putIfAbsent(start.date, () => []).add(AgendaEntry(event, start));
    }
  }
  return [
    for (var offset = 0; offset < days; offset++)
      if (byDay[from.addDays(offset)] case final entries?)
        AgendaDay(from.addDays(offset), entries..sort(_byStart))
      else if (includeEmptyDays)
        AgendaDay(from.addDays(offset), const []),
  ];
}

int _byStart(AgendaEntry a, AgendaEntry b) {
  final byTime = a.start.compareTo(b.start);
  if (byTime != 0) return byTime;
  final byTitle = a.event.summary.compareTo(b.event.summary);
  return byTitle != 0 ? byTitle : a.event.uid.compareTo(b.event.uid);
}

/// Pairs of overlapping timed occurrences on the same day, for a
/// "double booked" hint.
List<(AgendaEntry, AgendaEntry)> clashes(AgendaDay day) {
  final timed = day.entries.where((e) => !e.isAllDay).toList();
  final found = <(AgendaEntry, AgendaEntry)>[];
  for (var i = 0; i < timed.length; i++) {
    for (var j = i + 1; j < timed.length; j++) {
      if (timed[j].start.compareTo(timed[i].end) < 0) found.add((timed[i], timed[j]));
    }
  }
  return found;
}
