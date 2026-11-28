import 'package:daybook/daybook.dart';
import 'package:flutter_test/flutter_test.dart';

/// A calendar file with one event, written with Windows line endings.
String teamFile(List<String> eventLines) => [
      'BEGIN:VCALENDAR',
      'VERSION:2.0',
      'PRODID:-//Example Corp//Team Calendar//EN',
      'BEGIN:VEVENT',
      'UID:team-1@example.org',
      'DTSTART:20261203T093000',
      'DTEND:20261203T100000',
      ...eventLines,
      'END:VEVENT',
      'END:VCALENDAR',
      '',
    ].join('\r\n');

Event onlyEvent(String source) {
  final calendar = parseCalendar(source);
  expect(calendar.warnings, isEmpty);
  expect(calendar.events, hasLength(1));
  return calendar.events.single;
}

void main() {
  test('an event shows in the agenda', () {
    final calendar = parseCalendar(teamFile([
      'SUMMARY:Standup',
      'LOCATION:Room 4',
      'DESCRIPTION:Daily check-in with the platform team. Please be on ti',
      ' me.',
    ]));
    expect(calendar.warnings, isEmpty);
    expect(
      formatAgenda(buildAgenda(calendar, from: CalDate(2026, 12, 1))),
      'Thu 3 Dec 2026\n'
      '  09:30-10:00  Standup @ Room 4\n'
      '               Daily check-in with the platform team. Please be on time.\n',
    );
  });

  test('a wrap just before a space keeps the space', () {
    final event = onlyEvent(teamFile([
      'SUMMARY:Quarterly review',
      'DESCRIPTION:Quarterly review of the roadmap. Bring your',
      '  laptop and charger.',
    ]));
    expect(event.description, 'Quarterly review of the roadmap. Bring your laptop and charger.');
  });

  test('categories show after the title', () {
    final event = onlyEvent(teamFile(['SUMMARY:Standup', 'CATEGORIES:Ops,Planning']));
    expect(event.categories, ['Ops', 'Planning']);
    expect(titleLine(event), 'Standup [Ops, Planning]');
  });

  test('a line break in a description starts a new line', () {
    final calendar = parseCalendar(teamFile([
      'SUMMARY:Budget meeting',
      r'DESCRIPTION:Agenda:\n1. Budget\n2. Hiring',
    ]));
    expect(calendar.events.single.description, 'Agenda:\n1. Budget\n2. Hiring');
    expect(
      formatAgenda(buildAgenda(calendar, from: CalDate(2026, 12, 3), days: 1)),
      'Thu 3 Dec 2026\n'
      '  09:30-10:00  Budget meeting\n'
      '               Agenda:\n'
      '               1. Budget\n'
      '               2. Hiring\n',
    );
  });
}
