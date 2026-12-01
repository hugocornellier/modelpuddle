#!/usr/bin/env bash
# SDK-only reporter embedded to preserve the public bundle allowlist.
set -euo pipefail
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 2 || ( "$1" != public && "$1" != grade ) ]]; then
  echo "Usage: $0 <public|grade> <workspace>" >&2; exit 2
fi
trap 'echo "Environment error: Flutter test setup failed." >&2; exit 2' ERR
flutter=$(command -v flutter) || { echo 'Environment error: prepare Flutter 3.47.9 first.' >&2; exit 2; }
bin=$(cd "$(dirname "$flutter")" && pwd)
dart="$bin/cache/dart-sdk/bin/dart"
[[ -x "$dart" ]] || { echo 'Environment error: prepare Flutter 3.47.9 first.' >&2; exit 2; }
suite="$ROOT_DIR/tests/public"
if [[ "$1" == grade ]]; then suite="$ROOT_DIR/secret/tests/grade"; fi
[[ -d "$2/lib" && -d "$suite" ]] || { echo 'Environment error: missing workspace or suite.' >&2; exit 2; }
temp=$(mktemp -d "${TMPDIR:-/tmp}/puddle-flutter.XXXXXXXX")
trap 'rm -rf "$temp"' EXIT
export HOME="$temp/home" PUB_CACHE="${PUB_CACHE:-$bin/../pub-cache}"
export FLUTTER_SUPPRESS_ANALYTICS=true CI=true TZ=UTC LC_ALL=C.UTF-8
# Prepared package paths retain the locked hosted source while both default
# download endpoints remain deliberately unreachable.
export FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9 PUB_HOSTED_URL=http://127.0.0.1:9
mkdir -p "$HOME" "$temp/repo"
[[ -d "$PUB_CACHE" ]] || { echo 'Environment error: prepared pub cache is missing.' >&2; exit 2; }
"$flutter" config --no-analytics >&2
"$dart" --disable-analytics >&2
cp -R "$2/." "$temp/repo/"
rm -rf "$temp/repo/test" "$temp/repo/.dart_tool" "$temp/repo/build"
find "$temp/repo" \( -name '*_test.dart' -o -name flutter_test_config.dart \) -exec rm -f {} +
# Warm image caches are copied into this private workspace; source and suite
# timestamps/paths force the compiler to revalidate changed inputs.
name=$(grep '^name: ' "$temp/repo/pubspec.yaml" | cut -d ' ' -f2)
case "$name" in
  ''|*[!a-zA-Z0-9_]*) echo 'Environment error: invalid package name.' >&2; exit 2 ;;
esac
warm="$bin/../puddle-build-cache/$name/build"
if [[ -d "$warm" ]]; then cp -R "$warm" "$temp/repo/build"; fi
mkdir -p "$temp/repo/test"
cp -R "$suite/." "$temp/repo/test/"
cat > "$temp/report.dart" <<'DART'
import 'dart:convert';
import 'dart:io';

Future<void> main(List<String> args) async {
  final mode = args[0], repo = args[1], flutter = args[2], output = args[3];
  try {
    final version = await Process.run(flutter, ['--version', '--machine']);
    if (version.exitCode != 0 || jsonDecode(version.stdout)['frameworkVersion'] != '3.47.9') {
      throw StateError('Flutter 3.47.9 is required; run puddle challenge setup');
    }
    // Reuse the lock-enforced preparation. A different PUB_HOSTED_URL changes
    // pub's cache namespace, so resolving again with a dead URL cannot work.
    final sdk = File(flutter).absolute.parent.parent;
    final spec = File('$repo/pubspec.yaml').readAsStringSync();
    final lock = File('$repo/pubspec.lock').readAsStringSync();
    Map<String, dynamic>? prepared;
    for (final file in sdk.listSync()) {
      if (file is! File || !file.path.split(Platform.pathSeparator).last.startsWith('.pub-ready-')) continue;
      final candidate = jsonDecode(file.readAsStringSync());
      if (candidate['pubspec'] == spec && candidate['lock'] == lock) { prepared = candidate; break; }
    }
    if (prepared == null) throw StateError('prepare these exact locked manifests first');
    final config = prepared['config'];
    for (final package in config['packages']) {
      final uri = Uri.parse(package['rootUri']);
      if (uri.isAbsolute && !Directory.fromUri(uri).existsSync()) throw StateError('prepared package cache is incomplete');
    }
    Directory('$repo/.dart_tool').createSync();
    File('$repo/.dart_tool/package_config.json').writeAsStringSync(jsonEncode(config));
    File('$repo/.dart_tool/package_graph.json').writeAsStringSync(jsonEncode(prepared['graph']));
    final process = await Process.start(flutter, ['test', '--no-pub', '--machine', '--concurrency=1', '--timeout=10s'], workingDirectory: repo);
    final tests = <int, Map<String, dynamic>>{};
    final errors = <int, String>{};
    final logs = <int, String>{};
    var broken = false, diagnostics = '';
    final stderrDone = process.stderr.transform(utf8.decoder).listen((text) {
      if (diagnostics.length < 2000) diagnostics += text.substring(0, text.length.clamp(0, 2000 - diagnostics.length));
    }).asFuture<void>();
    final stdoutDone = process.stdout.transform(utf8.decoder).transform(const LineSplitter()).listen((line) {
      try {
        final event = jsonDecode(line);
        final id = event['testID'] as int?;
        if (event['type'] == 'testStart') {
          final test = event['test'];
          tests[test['id']] = {'fullName': test['name'], 'status': 'failed', 'failureMessages': <String>[]};
        } else if (event['type'] == 'print' && id != null) {
          final text = '${logs[id] ?? ''}${event['message']}\n';
          logs[id] = text.substring(0, text.length.clamp(0, 2000));
        } else if (event['type'] == 'error' && id != null) {
          final text = '${event['error']}';
          errors[id] = text.substring(0, text.length.clamp(0, 2000));
        } else if (event['type'] == 'testDone' && id != null) {
          if (event['hidden'] == true && event['result'] == 'success' && event['skipped'] != true) {
            tests.remove(id); // Successful load events are not assertions.
          } else if (tests[id] != null && event['result'] == 'success' && event['skipped'] != true && !errors.containsKey(id)) {
            tests[id]!['status'] = 'passed';
          }
        }
      } catch (_) {
        if (line.trim().startsWith('{')) { broken = true; }
        else if (diagnostics.length < 2000) { diagnostics += line.substring(0, line.length.clamp(0, 2000 - diagnostics.length)); }
      }
    }).asFuture<void>();
    final status = await process.exitCode.timeout(const Duration(seconds: 120), onTimeout: () {
      process.kill(ProcessSignal.sigkill); broken = true; return 124;
    });
    await Future.wait([stdoutDone, stderrDone]);
    for (final entry in tests.entries) {
      if (entry.value['status'] != 'passed') entry.value['failureMessages'] = ['${errors[entry.key] ?? 'Test failed, skipped, or did not finish'}\n${logs[entry.key] ?? ''}'];
    }
    final rows = tests.values.toList();
    final passed = rows.where((row) => row['status'] == 'passed').length;
    if (rows.isEmpty || broken || (status != 0 && passed == rows.length)) {
      rows.add({'fullName': 'flutter test', 'status': 'failed', 'failureMessages': ['No tests discovered or runner failed ($status). $diagnostics']});
    }
    final report = {'numTotalTests': rows.length, 'numPassedTests': passed,
      'numFailedTests': rows.length - passed, 'numPendingTests': 0, 'success': passed == rows.length,
      'testResults': [{'name': mode, 'assertionResults': rows}]};
    final text = '${jsonEncode(report)}\n';
    if (output == '-') { stdout.write(text); } else { File(output).writeAsStringSync(text); }
    stderr.write(diagnostics);
    exitCode = passed == rows.length ? 0 : 1;
  } catch (error) {
    stderr.writeln('Environment error: $error'); exitCode = 2;
  }
}
DART
trap - ERR
"$dart" "$temp/report.dart" "$1" "$temp/repo" "$flutter" "${VITEST_JSON_OUTPUT:--}"
