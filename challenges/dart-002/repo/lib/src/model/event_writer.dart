import '../ics/component.dart';
import '../ics/date_values.dart';
import '../ics/text_codec.dart';
import '../ics/writer.dart';
import 'event.dart';

/// Builds the VEVENT for [event], the reverse of readEvent.
Component eventComponent(Event event, {CalDateTime? stamp}) {
  final component = Component('VEVENT');
  void dateTime(String name, CalDateTime value) {
    component.add(name, value.toIcs(), [
      if (value.isAllDay) param('VALUE', 'DATE'),
      if (value.zone != null && !value.utc) param('TZID', value.zone!),
    ]);
  }

  component.add('UID', escapeText(event.uid));
  if (stamp != null) dateTime('DTSTAMP', stamp);
  dateTime('DTSTART', event.start);
  if (event.end != null) dateTime('DTEND', event.end!);
  if (event.duration != null) component.add('DURATION', event.duration!.toIcs());
  if (event.summary.isNotEmpty) component.add('SUMMARY', escapeText(event.summary));
  if (event.location.isNotEmpty) component.add('LOCATION', escapeText(event.location));
  if (event.description.isNotEmpty) component.add('DESCRIPTION', escapeText(event.description));
  if (event.categories.isNotEmpty) component.add('CATEGORIES', event.categories.map(escapeText).join(','));
  if (event.status != EventStatus.confirmed) component.add('STATUS', event.status.name.toUpperCase());
  final organizer = event.organizer;
  if (organizer != null) {
    component.add('ORGANIZER', organizer.address, [if (organizer.name != null) param('CN', organizer.name!)]);
  }
  for (final attendee in event.attendees) {
    component.add('ATTENDEE', attendee.address, [
      if (attendee.name != null) param('CN', attendee.name!),
      if (attendee.optional) param('ROLE', 'OPT-PARTICIPANT'),
      if (attendee.participation != Participation.needsAction)
        param('PARTSTAT', _partstat(attendee.participation)),
      if (attendee.rsvp) param('RSVP', 'TRUE'),
    ]);
  }
  if (event.recurrence != null) component.add('RRULE', event.recurrence!.toIcs());
  if (event.exceptions.isNotEmpty) {
    component.add('EXDATE', event.exceptions.map((e) => e.toIcs()).join(','),
        [if (event.exceptions.first.isAllDay) param('VALUE', 'DATE')]);
  }
  if (event.url != null) component.add('URL', event.url!);
  if (event.sequence != 0) component.add('SEQUENCE', '${event.sequence}');
  for (final alarm in event.alarms) {
    final before = alarm.before;
    final trigger = before.isZero ? 'PT0S' : (before.negative ? before.toIcs().substring(1) : '-${before.toIcs()}');
    component.children.add(Component('VALARM')
      ..add('ACTION', alarm.action)
      ..add('TRIGGER', trigger)
      ..add('DESCRIPTION', escapeText(alarm.description.isEmpty ? event.summary : alarm.description)));
  }
  return component;
}

String _partstat(Participation participation) => switch (participation) {
      Participation.needsAction => 'NEEDS-ACTION',
      Participation.accepted => 'ACCEPTED',
      Participation.declined => 'DECLINED',
      Participation.tentative => 'TENTATIVE',
      Participation.delegated => 'DELEGATED',
    };
