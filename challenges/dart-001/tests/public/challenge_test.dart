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
}
