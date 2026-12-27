import 'package:flutter_test/flutter_test.dart';
import 'package:clip_duration/format_duration.dart';

void main() {
  test('clips below an hour keep m:ss', () {
    expect(formatDuration(9), '0:09');
    expect(formatDuration(125), '2:05');
    expect(formatDuration(3599), '59:59');
  });
  test('one hour five minutes nine seconds', () {
    expect(formatDuration(3909), '1:05:09');
  });
  test('zero', () => expect(formatDuration(0), '0:00'));
  test('last second', () => expect(formatDuration(59), '0:59'));
  test('minute', () => expect(formatDuration(60), '1:00'));
  test('hour', () => expect(formatDuration(3600), '1:00:00'));
  test('hour minute second', () => expect(formatDuration(3661), '1:01:01'));
  test('end of day', () => expect(formatDuration(86399), '23:59:59'));
  test('beyond a day', () => expect(formatDuration(90061), '25:01:01'));
  test('negative', () => expect(formatDuration(-1), '0:00'));
}
