import '../ics/date_values.dart';
import '../ics/durations.dart';
import '../model/event.dart';

/// Everything about one event as labelled plain-text lines, for a detail view:
///
/// ```text
/// Standup
/// When: Thu 3 Dec 2026, 09:30-10:00 (30 min)
/// Repeats: every week on Mon, Thu, 10 times
/// Where: Room 4
/// Organizer: Lee, Sam <sam@example.org>
/// Categories: Ops, Planning
///
/// Bring your laptop.
/// ```
String formatEventCard(Event event) {
  final lines = <String>[event.summary.isEmpty ? '(no title)' : event.summary];
  lines.add('When: ${whenLabel(event.start, event.length)}');
  if (event.recurrence != null) {
    final skipped = event.exceptions.length;
    lines.add('Repeats: ${event.recurrence!.label}'
        '${skipped == 0 ? '' : ', except ${event.exceptions.map((e) => e.date.label).join(', ')}'}');
  }
  if (event.status != EventStatus.confirmed) lines.add('Status: ${event.status.name}');
  if (event.location.isNotEmpty) lines.add('Where: ${event.location}');
  if (event.organizer != null) lines.add('Organizer: ${event.organizer!.label}');
  if (event.attendees.isNotEmpty) {
    final going = event.attendees.where((a) => a.participation == Participation.accepted).length;
    lines.add('Attendees (${event.attendees.length}, $going accepted):');
    for (final attendee in event.attendees) {
      lines.add('  ${attendee.label}${attendee.optional ? ' (optional)' : ''}');
    }
  }
  if (event.categories.isNotEmpty) lines.add('Categories: ${event.categories.join(', ')}');
  for (final alarm in event.alarms) {
    lines.add('Reminder: ${alarm.before.isZero ? 'at the start' : '${alarm.before.label} before'}');
  }
  if (event.url != null) lines.add('Link: ${event.url}');
  if (event.description.isNotEmpty) {
    lines
      ..add('')
      ..addAll(event.description.split('\n'));
  }
  return '${lines.join('\n')}\n';
}

/// For example "Thu 3 Dec 2026, 09:30-10:00 (30 min)" or
/// "Mon 7 Dec 2026 to Wed 9 Dec 2026 (all day)".
String whenLabel(CalDateTime start, CalDuration length) {
  final zone = start.zone == null ? (start.utc ? ' UTC' : '') : ' ${start.zone}';
  if (start.isAllDay) {
    final days = length.days < 1 ? 1 : length.days;
    if (days == 1) return '${start.date.label} (all day)';
    return '${start.date.label} to ${start.date.addDays(days - 1).label} (all day)';
  }
  final end = start.add(length);
  if (length.isZero) return '${start.date.label}, ${start.time!.label}$zone';
  final endText = end.date == start.date ? end.time!.label : '${end.date.label}, ${end.time!.label}';
  return '${start.date.label}, ${start.time!.label}-$endText$zone (${length.label})';
}
