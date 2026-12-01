import 'event.dart';

/// An imported or hand-built calendar.
class Calendar {
  Calendar({List<Event> events = const [], List<String> warnings = const [], this.name, this.productId})
      : events = List.unmodifiable(events),
        warnings = List.unmodifiable(warnings);

  final List<Event> events;

  /// What the import skipped or had to guess, one message per problem, such
  /// as "line 12: expected a property name".
  final List<String> warnings;

  /// X-WR-CALNAME, when the file gives one.
  final String? name;

  /// PRODID: the program that wrote the file.
  final String? productId;

  Event? byUid(String uid) => events.where((e) => e.uid == uid).firstOrNull;

  /// The events whose title contains [text], ignoring case.
  List<Event> search(String text) {
    final needle = text.toLowerCase();
    return events.where((e) => e.summary.toLowerCase().contains(needle)).toList();
  }

  /// Every category used, in the order first seen.
  List<String> get categories => {for (final e in events) ...e.categories}.toList();

  /// Two calendars as one; events with the same UID keep the higher SEQUENCE.
  Calendar merge(Calendar other) {
    final byUid = <String, Event>{};
    for (final event in [...events, ...other.events]) {
      final known = byUid[event.uid];
      if (known == null || event.sequence > known.sequence) byUid[event.uid] = event;
    }
    return Calendar(
      events: byUid.values.toList(),
      warnings: [...warnings, ...other.warnings],
      name: name ?? other.name,
      productId: productId ?? other.productId,
    );
  }
}
