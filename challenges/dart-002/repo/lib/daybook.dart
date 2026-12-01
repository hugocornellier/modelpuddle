/// Imports iCalendar (.ics) files, prints agendas and writes calendars back.
///
/// ```dart
/// final calendar = parseCalendar(File('team.ics').readAsStringSync());
/// final week = buildAgenda(calendar, from: CalDate(2026, 12, 1));
/// print(formatAgenda(week));
/// ```
library;

export 'src/agenda/agenda.dart';
export 'src/agenda/agenda_format.dart' show AgendaStyle, formatAgenda, formatEntry, titleLine;
export 'src/agenda/event_card.dart';
export 'src/calendar_io.dart';
export 'src/ics/date_values.dart';
export 'src/ics/durations.dart';
export 'src/ics/recurrence.dart';
export 'src/model/calendar.dart';
export 'src/model/event.dart';
