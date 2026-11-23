// Build-time only. Same prepared-config contract as the CLI runtime provider.
import 'dart:convert';
import 'dart:io';

void main(List<String> args) {
  if (args[0] == '--check') {
    final rows = <int, bool>{};
    for (final line in File(args[1]).readAsLinesSync()) {
      if (!line.startsWith('{')) continue; // Flutter's storage URL notice.
      final event = jsonDecode(line);
      if (event['type'] == 'testStart') rows[event['test']['id']] = false;
      if (event['type'] == 'testDone') {
        final passed = event['result'] == 'success' && event['skipped'] != true;
        if (event['hidden'] == true && passed) {
          rows.remove(event['testID']);
        } else {
          rows[event['testID']] = passed;
        }
      }
    }
    if (rows.length != 2 || rows.values.where((passed) => passed).length != int.parse(args[2])) {
      throw StateError('warm-up did not execute the expected two public tests');
    }
    return;
  }
  final repo = Directory(args[0]).absolute.path;
  final base = Uri.directory('$repo/.dart_tool/');
  final config = jsonDecode(File('$repo/.dart_tool/package_config.json').readAsStringSync());
  for (final package in config['packages']) {
    final resolved = base.resolve(package['rootUri']);
    package['rootUri'] = resolved == Uri.directory('$repo/') ? '../' : resolved.toString();
  }
  File(args[1]).writeAsStringSync(jsonEncode({
    'pubspec': File('$repo/pubspec.yaml').readAsStringSync(),
    'lock': File('$repo/pubspec.lock').readAsStringSync(),
    'config': config,
    'graph': jsonDecode(File('$repo/.dart_tool/package_graph.json').readAsStringSync()),
  }));
}
