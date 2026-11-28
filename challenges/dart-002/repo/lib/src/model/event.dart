import '../ics/date_values.dart';
import '../ics/durations.dart';
import '../ics/recurrence.dart';

enum EventStatus { tentative, confirmed, cancelled }

/// Someone named in an event: an organizer or an attendee.
class Person {
  const Person(this.address, {this.name});

  /// The calendar address, usually `mailto:someone@example.org`.
  final String address;

  /// The common name (the CN parameter), when the file gives one.
  final String? name;

  String get email => address.replaceFirst(RegExp('^mailto:', caseSensitive: false), '');

  /// For example "Lee, Sam <sam@example.org>", or just the address.
  String get label => name == null || name!.isEmpty ? email : '$name <$email>';

  @override
  bool operator ==(Object other) => other is Person && other.address == address && other.name == name;

  @override
  int get hashCode => Object.hash(address, name);

  @override
  String toString() => label;
}

enum Participation { needsAction, accepted, declined, tentative, delegated }

class Attendee extends Person {
  const Attendee(super.address,
      {super.name, this.participation = Participation.needsAction, this.optional = false, this.rsvp = false});

  final Participation participation;

  /// Whether the ROLE parameter is OPT-PARTICIPANT.
  final bool optional;

  final bool rsvp;
}

/// A reminder (VALARM). Only alarms relative to the start are supported.
class Alarm {
  const Alarm(this.before, {this.action = 'DISPLAY', this.description = ''});

  /// How long before the start the alarm goes off.
  final CalDuration before;

  final String action;
  final String description;
}

class Event {
  Event({
    required this.uid,
    required this.start,
    this.end,
    this.duration,
    this.summary = '',
    this.description = '',
    this.location = '',
    List<String> categories = const [],
    this.status = EventStatus.confirmed,
    this.organizer,
    List<Attendee> attendees = const [],
    this.recurrence,
    List<CalDateTime> exceptions = const [],
    List<Alarm> alarms = const [],
    this.url,
    this.sequence = 0,
  })  : categories = List.unmodifiable(categories),
        attendees = List.unmodifiable(attendees),
        exceptions = List.unmodifiable(exceptions),
        alarms = List.unmodifiable(alarms);

  final String uid;
  final CalDateTime start;

  /// The end as written (DTEND), if any.
  final CalDateTime? end;

  /// The length as written (DURATION), if any.
  final CalDuration? duration;

  /// The title.
  final String summary;

  /// The description; line breaks are `\n`.
  final String description;

  final String location;
  final List<String> categories;
  final EventStatus status;
  final Person? organizer;
  final List<Attendee> attendees;
  final RecurrenceRule? recurrence;

  /// Starts excluded from [recurrence] (EXDATE).
  final List<CalDateTime> exceptions;

  final List<Alarm> alarms;
  final String? url;
  final int sequence;

  bool get isAllDay => start.isAllDay;

  /// How long one occurrence lasts. Without DTEND or DURATION a timed event
  /// takes no time and a whole-day event takes one day.
  CalDuration get length {
    if (duration != null) return duration!;
    final e = end;
    if (e == null) return isAllDay ? const CalDuration(days: 1) : CalDuration.zero;
    if (isAllDay) return CalDuration(days: start.date.daysUntil(e.date));
    final seconds = start.secondsUntil(e);
    return seconds <= 0 ? CalDuration.zero : CalDuration(days: seconds ~/ 86400, seconds: seconds % 86400);
  }

  /// The end of the occurrence that starts at [occurrenceStart].
  CalDateTime endOf(CalDateTime occurrenceStart) => occurrenceStart.add(length);

  /// Every occurrence start, without the [exceptions].
  Iterable<CalDateTime> get starts {
    final rule = recurrence;
    final all = rule == null ? [start] : rule.occurrences(start);
    return exceptions.isEmpty ? all : all.where((s) => !exceptions.contains(s));
  }

  Event copyWith({String? summary, String? description, String? location, List<String>? categories,
          EventStatus? status, CalDateTime? start, CalDateTime? end}) =>
      Event(
        uid: uid,
        start: start ?? this.start,
        end: end ?? this.end,
        duration: duration,
        summary: summary ?? this.summary,
        description: description ?? this.description,
        location: location ?? this.location,
        categories: categories ?? this.categories,
        status: status ?? this.status,
        organizer: organizer,
        attendees: attendees,
        recurrence: recurrence,
        exceptions: exceptions,
        alarms: alarms,
        url: url,
        sequence: sequence,
      );

  @override
  String toString() => 'Event($uid, $start, $summary)';
}
