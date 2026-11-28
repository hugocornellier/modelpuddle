import '../model/event.dart';
import '../model/text_cleanup.dart';
import 'agenda.dart';

/// The width of the time column, as in "09:30-10:00".
const _timeWidth = 11;
const _indent = '  ';

/// Where description lines start: under the title.
final _detailIndent = ' ' * (_indent.length + _timeWidth + 2);

/// How [formatAgenda] lays out each entry.
class AgendaStyle {
  const AgendaStyle({
    this.descriptions = true,
    this.maxDescriptionLines = 0,
    this.people = false,
    this.titleWidth = 0,
    this.markClashes = false,
  });

  /// Show descriptions under the title.
  final bool descriptions;

  /// At most this many description lines per entry; 0 shows them all.
  final int maxDescriptionLines;

  /// Show the organizer and attendees under the title.
  final bool people;

  /// Cut titles longer than this; 0 never cuts.
  final int titleWidth;

  /// Mark entries that overlap another one with "!".
  final bool markClashes;
}

/// The agenda as plain text, one block per day:
///
/// ```text
/// Thu 3 Dec 2026
///   all day      Office closed
///   09:30-10:00  Standup @ Room 4 [Ops, Planning]
///                Bring your laptop.
/// ```
String formatAgenda(List<AgendaDay> days, {AgendaStyle style = const AgendaStyle()}) {
  final out = StringBuffer();
  for (final day in days) {
    if (out.isNotEmpty) out.writeln();
    out.writeln(day.date.label);
    if (day.entries.isEmpty) {
      out.writeln('${_indent}nothing planned');
      continue;
    }
    final clashing = style.markClashes ? {for (final (a, b) in clashes(day)) ...[a, b]} : const <AgendaEntry>{};
    for (final entry in day.entries) {
      for (final line in formatEntry(entry, style: style, clash: clashing.contains(entry))) {
        out.writeln(line);
      }
    }
  }
  return out.toString();
}

/// The lines for one entry, without a trailing line break.
List<String> formatEntry(AgendaEntry entry, {AgendaStyle style = const AgendaStyle(), bool clash = false}) {
  final event = entry.event;
  final lines = <String>['$_indent${_timeColumn(entry)}${clash ? ' !' : '  '}${titleLine(event, style.titleWidth)}'];
  if (style.people) {
    final organizer = event.organizer;
    if (organizer != null) lines.add('${_detailIndent}organizer: ${organizer.label}');
    if (event.attendees.isNotEmpty) {
      lines.add('${_detailIndent}with: ${event.attendees.map(_attendeeLabel).join('; ')}');
    }
  }
  if (style.descriptions && event.description.isNotEmpty) {
    var text = event.description.split('\n');
    if (style.maxDescriptionLines > 0 && text.length > style.maxDescriptionLines) {
      text = [...text.take(style.maxDescriptionLines), '...'];
    }
    lines.addAll(text.map((line) => line.isEmpty ? '' : '$_detailIndent$line'));
  }
  return lines;
}

/// The title with its location and categories: "Standup @ Room 4 [Ops, Planning]".
String titleLine(Event event, [int titleWidth = 0]) {
  final buffer = StringBuffer();
  if (event.status == EventStatus.cancelled) buffer.write('(cancelled) ');
  if (event.status == EventStatus.tentative) buffer.write('(maybe) ');
  final title = event.summary.isEmpty ? '(no title)' : event.summary;
  buffer.write(titleWidth > 0 ? shorten(title, titleWidth) : title);
  if (event.location.isNotEmpty) buffer.write(' @ ${event.location}');
  if (event.categories.isNotEmpty) buffer.write(' [${event.categories.join(', ')}]');
  if (event.recurrence != null) buffer.write(' (repeats)');
  return buffer.toString();
}

String _timeColumn(AgendaEntry entry) {
  if (entry.isAllDay) return 'all day'.padRight(_timeWidth);
  final start = entry.start.time!.label;
  final end = entry.end;
  if (end.time == null || end == entry.start) return start.padRight(_timeWidth);
  final endLabel = end.date == entry.start.date ? end.time!.label : '${end.time!.label}+';
  return '$start-$endLabel'.padRight(_timeWidth);
}

String _attendeeLabel(Attendee attendee) {
  final mark = switch (attendee.participation) {
    Participation.accepted => ' (yes)',
    Participation.declined => ' (no)',
    Participation.tentative => ' (maybe)',
    _ => '',
  };
  return '${attendee.name ?? attendee.email}${attendee.optional ? ', optional' : ''}$mark';
}
