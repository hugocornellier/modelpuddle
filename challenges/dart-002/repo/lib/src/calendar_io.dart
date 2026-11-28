import 'ics/component.dart';
import 'ics/content_line.dart';
import 'ics/date_values.dart';
import 'ics/property_values.dart';
import 'ics/source_lines.dart';
import 'ics/text_codec.dart';
import 'ics/writer.dart';
import 'model/calendar.dart';
import 'model/event.dart';
import 'model/event_reader.dart';
import 'model/event_writer.dart';

const daybookProductId = '-//daybook//daybook 1.4//EN';

/// Reads an iCalendar (.ics) file.
///
/// Every VEVENT in every VCALENDAR becomes an [Event]; other components
/// (VTODO, VTIMEZONE, ...) are skipped. Nothing in the file stops the
/// import: problems end up in [Calendar.warnings].
Calendar parseCalendar(String source) {
  final warnings = <String>[];
  final roots = readComponents(unfoldLines(source), warnings);
  final events = <Event>[];
  String? name, productId;
  for (final root in roots) {
    if (root.name != 'VCALENDAR') {
      warnings.add('line ${root.number}: ${root.name} outside VCALENDAR skipped');
      continue;
    }
    name ??= _text(root.first('X-WR-CALNAME'));
    productId ??= root.first('PRODID')?.value;
    for (final child in root.children) {
      if (child.name != 'VEVENT') continue;
      final event = readEvent(child, warnings);
      if (event != null) events.add(event);
    }
  }
  if (roots.isEmpty) warnings.add('no VCALENDAR found');
  return Calendar(events: events, warnings: warnings, name: name, productId: productId);
}

String? _text(ContentLine? line) {
  if (line == null) return null;
  final value = decodeValue(line);
  return value is TextValue ? value.text : null;
}

/// Writes [calendar] as an iCalendar file with CRLF line breaks.
///
/// [stamp] is written as every event's DTSTAMP; leave it out for output that
/// does not change from one run to the next.
String writeCalendar(Calendar calendar, {CalDateTime? stamp}) {
  final root = Component('VCALENDAR')
    ..add('VERSION', '2.0')
    ..add('PRODID', calendar.productId ?? daybookProductId)
    ..add('CALSCALE', 'GREGORIAN');
  if (calendar.name != null) root.add('X-WR-CALNAME', escapeText(calendar.name!));
  for (final event in calendar.events) {
    root.children.add(eventComponent(event, stamp: stamp));
  }
  return writeComponent(root);
}
