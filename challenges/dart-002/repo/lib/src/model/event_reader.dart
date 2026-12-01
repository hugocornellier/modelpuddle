import '../ics/component.dart';
import '../ics/content_line.dart';
import '../ics/date_values.dart';
import '../ics/durations.dart';
import '../ics/property_values.dart';
import '../ics/recurrence.dart';
import 'event.dart';
import 'text_cleanup.dart';

/// Reads one VEVENT. Returns null, with a warning, when it has no usable
/// DTSTART. Properties that cannot be read are skipped with a warning.
Event? readEvent(Component component, List<String> warnings) {
  void warn(ContentLine line, String message) =>
      warnings.add('line ${line.number == 0 ? component.number : line.number}: $message');

  T? read<T extends PropertyValue>(ContentLine line) {
    try {
      final value = decodeValue(line);
      if (value is T) return value;
      warn(line, '${line.name} has an unexpected value type');
    } on FormatException catch (error) {
      warn(line, '${line.name}: ${error.message}');
    }
    return null;
  }

  String? uid;
  CalDateTime? start, end;
  CalDuration? duration;
  var summary = '', description = '', location = '';
  final categories = <String>[];
  var status = EventStatus.confirmed;
  Person? organizer;
  final attendees = <Attendee>[];
  RecurrenceRule? recurrence;
  final exceptions = <CalDateTime>[];
  String? url;
  var sequence = 0;

  for (final line in component.properties) {
    switch (line.name) {
      case 'UID':
        uid = read<TextValue>(line)?.text.trim();
      case 'DTSTART':
        start = read<DateTimeValue>(line)?.value;
      case 'DTEND':
        end = read<DateTimeValue>(line)?.value;
      case 'DURATION':
        duration = read<DurationValue>(line)?.value;
      case 'SUMMARY':
        summary = read<TextValue>(line)?.text ?? summary;
      case 'DESCRIPTION':
        final text = read<TextValue>(line)?.text;
        if (text != null) description = cleanMultiline(text);
      case 'LOCATION':
        location = read<TextValue>(line)?.text ?? location;
      case 'CATEGORIES':
        categories.addAll(read<TextListValue>(line)?.items ?? const []);
      case 'STATUS':
        final text = read<TextValue>(line)?.text.trim().toUpperCase();
        final known = EventStatus.values.where((s) => s.name.toUpperCase() == text).firstOrNull;
        if (known == null) {
          warn(line, 'unknown STATUS $text');
        } else {
          status = known;
        }
      case 'ORGANIZER':
        final address = read<AddressValue>(line)?.address;
        if (address != null) organizer = Person(address, name: line.param('CN'));
      case 'ATTENDEE':
        final address = read<AddressValue>(line)?.address;
        if (address != null) attendees.add(_attendee(address, line));
      case 'RRULE':
        recurrence = read<RecurrenceValue>(line)?.rule ?? recurrence;
      case 'EXDATE':
        exceptions.addAll(read<DateTimeListValue>(line)?.values ?? const []);
      case 'URL':
        url = read<UriValue>(line)?.uri;
      case 'SEQUENCE':
        sequence = read<IntegerValue>(line)?.value ?? sequence;
    }
  }

  if (start == null) {
    warnings.add('line ${component.number}: VEVENT without a usable DTSTART skipped');
    return null;
  }
  if (end != null && duration != null) {
    warnings.add('line ${component.number}: VEVENT has both DTEND and DURATION; DURATION ignored');
    duration = null;
  }
  if (end != null && end.compareTo(start) < 0) {
    warnings.add('line ${component.number}: DTEND before DTSTART ignored');
    end = null;
  }

  return Event(
    uid: uid == null || uid.isEmpty ? 'line-${component.number}' : uid,
    start: start,
    end: end,
    duration: duration,
    summary: summary,
    description: description,
    location: location,
    categories: categories,
    status: status,
    organizer: organizer,
    attendees: attendees,
    recurrence: recurrence,
    exceptions: exceptions,
    alarms: [
      for (final alarm in component.childrenNamed('VALARM')) ?_readAlarm(alarm, warnings),
    ],
    url: url,
    sequence: sequence,
  );
}

Attendee _attendee(String address, ContentLine line) {
  final partstat = line.param('PARTSTAT')?.toUpperCase().replaceAll('-', '');
  return Attendee(
    address,
    name: line.param('CN'),
    participation: Participation.values
            .where((p) => p.name.toUpperCase() == partstat)
            .firstOrNull ??
        Participation.needsAction,
    optional: line.hasParam('ROLE', 'OPT-PARTICIPANT'),
    rsvp: line.hasParam('RSVP', 'TRUE'),
  );
}

Alarm? _readAlarm(Component component, List<String> warnings) {
  final trigger = component.first('TRIGGER');
  if (trigger == null) {
    warnings.add('line ${component.number}: VALARM without TRIGGER skipped');
    return null;
  }
  final PropertyValue value;
  try {
    value = decodeValue(trigger);
  } on FormatException catch (error) {
    warnings.add('line ${trigger.number}: TRIGGER: ${error.message}');
    return null;
  }
  if (value is! DurationValue || trigger.hasParam('RELATED', 'END')) {
    warnings.add('line ${trigger.number}: only alarms relative to the start are supported');
    return null;
  }
  final before = value.value;
  final description = component.first('DESCRIPTION');
  return Alarm(
    CalDuration(days: before.days, seconds: before.seconds, negative: !before.negative),
    action: component.first('ACTION')?.value.trim().toUpperCase() ?? 'DISPLAY',
    description: description == null ? '' : switch (decodeValue(description)) {
      TextValue(:final text) => text,
      _ => '',
    },
  );
}
