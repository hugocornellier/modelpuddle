import 'package:daybook/daybook.dart';
import 'package:flutter_test/flutter_test.dart';

/// A calendar file with one event. [eol] is the line ending: Windows by
/// default, '\n' for a file with Unix line endings.
String teamFile(List<String> eventLines, {String eol = '\r\n'}) => [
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
    ].join(eol);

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

  group('wrapped lines', () {
    test('a wrap just before a space keeps the space', () {
      final event = onlyEvent(teamFile([
        'SUMMARY:Quarterly review',
        'DESCRIPTION:Quarterly review of the roadmap. Bring your',
        '  laptop and charger.',
      ]));
      expect(event.description, 'Quarterly review of the roadmap. Bring your laptop and charger.');
    });

    test('a wrap before a space keeps it in titles and locations', () {
      final calendar = parseCalendar(teamFile([
        'SUMMARY:Planning session for the new',
        '  office',
        r'LOCATION:Building B\,',
        '  second floor',
      ]));
      expect(calendar.warnings, isEmpty);
      final event = calendar.events.single;
      expect(event.summary, 'Planning session for the new office');
      expect(event.location, 'Building B, second floor');
      expect(
        formatAgenda(buildAgenda(calendar, from: CalDate(2026, 12, 3), days: 1)),
        'Thu 3 Dec 2026\n'
        '  09:30-10:00  Planning session for the new office @ Building B, second floor\n',
      );
    });

    test('a wrap inside a word joins the word', () {
      final event = onlyEvent(teamFile([
        'SUMMARY:Retro',
        ' spective',
        'DESCRIPTION:Ple',
        ' ase come with one thing that went well.',
      ]));
      expect(event.summary, 'Retrospective');
      expect(event.description, 'Please come with one thing that went well.');
    });

    test('a line wrapped several times keeps every space', () {
      final event = onlyEvent(teamFile([
        'DESCRIPTION:We will go over the',
        r'  numbers for Q3\, then ',
        r' the hiring plan\, and fin',
        ' ish with',
        '  questions.',
        '   Coffee is on us.',
      ]));
      expect(event.description,
          'We will go over the numbers for Q3, then the hiring plan, and finish with questions.  Coffee is on us.');
    });

    test('a tab-wrapped description is complete, with no warning', () {
      final calendar = parseCalendar(teamFile([
        'SUMMARY:First day',
        'DESCRIPTION:Bring the signed contract to the front des',
        '\tk on your first day.',
      ]));
      expect(calendar.warnings, isEmpty);
      expect(calendar.events.single.description, 'Bring the signed contract to the front desk on your first day.');
    });

    test('after a tab wrap, a space is part of the text', () {
      final event = onlyEvent(teamFile([
        'SUMMARY:Welcome lunch for the new',
        '\t hires',
        'DESCRIPTION:Lunch is on the',
        '\t third floor.',
      ]));
      expect(event.summary, 'Welcome lunch for the new hires');
      expect(event.description, 'Lunch is on the third floor.');
    });

    test('wrapped lines work with Unix line endings', () {
      final calendar = parseCalendar(teamFile([
        'SUMMARY:Quarterly',
        '  review',
        'DESCRIPTION:Bring your',
        '  laptop and charger. The room is on the',
        '\t third floor.',
      ], eol: '\n'));
      expect(calendar.warnings, isEmpty);
      final event = calendar.events.single;
      expect(event.summary, 'Quarterly review');
      expect(event.description, 'Bring your laptop and charger. The room is on the third floor.');
    });
  });

  group('backslashes and escapes', () {
    test('a share path in a description keeps its backslashes', () {
      final calendar = parseCalendar(teamFile([
        'SUMMARY:IT setup',
        r'DESCRIPTION:Your files are on \\\\fs01\\new-hires\\notes.txt',
      ]));
      expect(calendar.warnings, isEmpty);
      expect(calendar.events.single.description, r'Your files are on \\fs01\new-hires\notes.txt');
      expect(
        formatAgenda(buildAgenda(calendar, from: CalDate(2026, 12, 3), days: 1)),
        'Thu 3 Dec 2026\n'
        '  09:30-10:00  IT setup\n'
        '               Your files are on \\\\fs01\\new-hires\\notes.txt\n',
      );
    });

    test('a backslash before n, a comma or a semicolon stays a backslash', () {
      final event = onlyEvent(teamFile([
        r'DESCRIPTION:Type \\n for a new line\, \\, for a comma and \\; for a semicolon.',
      ]));
      expect(event.description, r'Type \n for a new line, \, for a comma and \; for a semicolon.');
    });

    test('\\n and \\N in a description are line breaks', () {
      final event = onlyEvent(teamFile([r'DESCRIPTION:Agenda:\nBudget\NHiring']));
      expect(event.description, 'Agenda:\nBudget\nHiring');
    });

    test('escaped commas and semicolons show in titles, locations and descriptions', () {
      final event = onlyEvent(teamFile([
        r'SUMMARY:Lunch\; then review',
        r'LOCATION:Room 4\, Building B',
        r'DESCRIPTION:Bring snacks\, drinks\; and plates.',
      ]));
      expect(event.summary, 'Lunch; then review');
      expect(event.location, 'Room 4, Building B');
      expect(event.description, 'Bring snacks, drinks; and plates.');
    });

    test('a share path in a title or location keeps its backslashes', () {
      final event = onlyEvent(teamFile([
        r'SUMMARY:Clean up \\\\fs01\\old',
        r'LOCATION:\\\\fs01\\rooms\\4',
      ]));
      expect(event.summary, r'Clean up \\fs01\old');
      expect(event.location, r'\\fs01\rooms\4');
    });
  });

  group('categories', () {
    test('a category with an escaped comma stays whole', () {
      final event = onlyEvent(teamFile(['SUMMARY:One to one', r'CATEGORIES:Lee\, Sam,Planning']));
      expect(event.categories, ['Lee, Sam', 'Planning']);
    });

    test('commas without a backslash separate categories', () {
      final event = onlyEvent(teamFile(['SUMMARY:Standup', 'CATEGORIES:Ops,Planning,Q3']));
      expect(event.categories, ['Ops', 'Planning', 'Q3']);
    });
  });

  test('exporting and importing gives back the same text', () {
    final event = Event(
      uid: 'onboarding-7@example.org',
      start: CalDateTime(CalDate(2026, 12, 7), CalTime(10, 0)),
      end: CalDateTime(CalDate(2026, 12, 7), CalTime(11, 30)),
      summary: 'Onboarding for the new hires in the platform team, with a lunch in the cafeteria afterwards',
      location: 'Building B, second floor; room 4 next to the kitchen, past the front desk on the left',
      description: r'Your files are on \\fs01\new-hires\notes.txt; the forms, the handbook and the badge '
          'request are in the same folder.\n'
          r'Type \n in the chat to start a new line, and bring your laptop, charger and a photo ID.',
      categories: ['Lee, Sam', 'Planning; Q3', r'Ops\Infra', 'Onboarding'],
    );
    final text = writeCalendar(Calendar(events: [event]));
    final back = parseCalendar(text);
    expect(back.warnings, isEmpty);
    final copy = back.events.single;
    expect(copy.summary, event.summary);
    expect(copy.location, event.location);
    expect(copy.description, event.description);
    expect(copy.categories, event.categories);
  });
}
