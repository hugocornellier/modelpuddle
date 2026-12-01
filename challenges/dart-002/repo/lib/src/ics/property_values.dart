import 'content_line.dart';
import 'date_values.dart';
import 'durations.dart';
import 'recurrence.dart';
import 'text_codec.dart';

/// How a property's value is written in the file.
enum ValueKind { text, textList, integer, dateTime, dateTimeList, duration, address, uri, recurrence }

/// The default value kind of each property daybook reads. Anything else,
/// including X- properties, is TEXT.
const propertyKinds = <String, ValueKind>{
  'SUMMARY': ValueKind.text,
  'DESCRIPTION': ValueKind.text,
  'LOCATION': ValueKind.text,
  'COMMENT': ValueKind.text,
  'STATUS': ValueKind.text,
  'UID': ValueKind.text,
  'CATEGORIES': ValueKind.textList,
  'RESOURCES': ValueKind.textList,
  'DTSTART': ValueKind.dateTime,
  'DTEND': ValueKind.dateTime,
  'DTSTAMP': ValueKind.dateTime,
  'RECURRENCE-ID': ValueKind.dateTime,
  'EXDATE': ValueKind.dateTimeList,
  'DURATION': ValueKind.duration,
  'TRIGGER': ValueKind.duration,
  'SEQUENCE': ValueKind.integer,
  'PRIORITY': ValueKind.integer,
  'REPEAT': ValueKind.integer,
  'ORGANIZER': ValueKind.address,
  'ATTENDEE': ValueKind.address,
  'URL': ValueKind.uri,
  'RRULE': ValueKind.recurrence,
};

/// The value kind of [line], taking a VALUE parameter into account.
ValueKind kindOf(ContentLine line) {
  final declared = line.param('VALUE')?.toUpperCase();
  final kind = propertyKinds[line.name] ?? ValueKind.text;
  return switch (declared) {
    'DATE' || 'DATE-TIME' when kind == ValueKind.duration => ValueKind.dateTime,
    'URI' => ValueKind.uri,
    'TEXT' when kind != ValueKind.textList => ValueKind.text,
    _ => kind,
  };
}

sealed class PropertyValue {
  const PropertyValue();
}

final class TextValue extends PropertyValue {
  const TextValue(this.text);
  final String text;
}

final class TextListValue extends PropertyValue {
  const TextListValue(this.items);
  final List<String> items;
}

final class IntegerValue extends PropertyValue {
  const IntegerValue(this.value);
  final int value;
}

final class DateTimeValue extends PropertyValue {
  const DateTimeValue(this.value);
  final CalDateTime value;
}

final class DateTimeListValue extends PropertyValue {
  const DateTimeListValue(this.values);
  final List<CalDateTime> values;
}

final class DurationValue extends PropertyValue {
  const DurationValue(this.value);
  final CalDuration value;
}

/// A calendar user address, usually `mailto:...`.
final class AddressValue extends PropertyValue {
  const AddressValue(this.address);
  final String address;
}

final class UriValue extends PropertyValue {
  const UriValue(this.uri);
  final String uri;
}

final class RecurrenceValue extends PropertyValue {
  const RecurrenceValue(this.rule);
  final RecurrenceRule rule;
}

/// Decodes the value of [line] according to [kindOf]. Throws a
/// [FormatException] when the value does not fit its kind.
PropertyValue decodeValue(ContentLine line) {
  final raw = line.value;
  final dateOnly = line.hasParam('VALUE', 'DATE');
  final zone = line.param('TZID');
  switch (kindOf(line)) {
    case ValueKind.text:
      return TextValue(unescapeText(raw));
    case ValueKind.textList:
      return TextListValue(unescapeText(raw).split(','));
    case ValueKind.integer:
      final value = int.tryParse(raw.trim());
      if (value == null) throw FormatException('${line.name} is not a number', raw);
      return IntegerValue(value);
    case ValueKind.dateTime:
      return DateTimeValue(CalDateTime.parse(raw.trim(), dateOnly: dateOnly, zone: zone));
    case ValueKind.dateTimeList:
      return DateTimeListValue([
        for (final item in raw.split(','))
          if (item.trim().isNotEmpty) CalDateTime.parse(item.trim(), dateOnly: dateOnly, zone: zone),
      ]);
    case ValueKind.duration:
      return DurationValue(CalDuration.parse(raw.trim()));
    case ValueKind.address:
      return AddressValue(raw.trim());
    case ValueKind.uri:
      return UriValue(raw.trim());
    case ValueKind.recurrence:
      return RecurrenceValue(RecurrenceRule.parse(raw.trim()));
  }
}
