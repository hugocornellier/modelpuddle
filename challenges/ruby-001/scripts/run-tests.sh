#!/usr/bin/env bash
# Minitest reporter, embedded here to keep the public bundle minimal. The CLI puts
# its managed Ruby first on PATH; minitest is Ruby's own bundled gem. No gems are
# installed and no user Ruby configuration is read.
set -euo pipefail
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 2 || ( "$1" != public && "$1" != grade ) ]]; then
  echo "Usage: $0 <public|grade> <workspace>" >&2
  exit 2
fi
if ! command -v ruby >/dev/null 2>&1; then
  echo "Environment error: Ruby 4.0.9 is required. Run puddle challenge setup first." >&2
  exit 2
fi
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
unset RUBYOPT RUBYLIB RUBYSHELL GEM_HOME GEM_PATH GEM_SPEC_CACHE GEMRC BUNDLE_GEMFILE BUNDLE_PATH RUBYGEMS_GEMDEPS
unset SEED TESTOPTS N MT_COMPAT MT_CPU
export TZ=UTC LC_ALL=C.UTF-8 HOME="$temp" MT_NO_PLUGINS=1
cat > "$temp/runner.rb" <<'RUBY'
root, mode, workspace, output = ARGV
unless RUBY_VERSION == "4.0.9"
  warn "Environment error: Ruby 4.0.9 is required (use the managed runtime)."
  exit 2
end
begin
  gem "minitest", "6.0.0"
  require "minitest"
  require "json"
  require "timeout"
rescue LoadError => error
  warn "Environment error: minitest 6.0.0 is missing: #{error.message}"
  exit 2
end
repo = File.expand_path(workspace)
tests = File.join(root, mode == "public" ? "tests/public" : "secret/tests/grade")
unless File.directory?(File.join(repo, "src")) && File.directory?(tests)
  warn "Environment error: workspace or test directory is missing."
  exit 2
end
ENV["PUDDLE_TEST_REPO"] = repo
# From here on, exit codes come from submitted code, not from the environment checks.
File.write(File.join(File.dirname(output), "started"), "")
$LOAD_PATH.unshift(File.join(repo, "src"))
# Suites never schedule their own run; this script runs them once.
Minitest.class_variable_set(:@@installed_at_exit, true)

class PuddleReporter < Minitest::AbstractReporter
  attr_reader :rows

  def initialize
    super
    @rows = []
  end

  def record(result)
    row = { "fullName" => "#{result.class_name}##{result.name}", "status" => "failed", "failureMessages" => [] }
    if result.passed?
      row["status"] = "passed"
    elsif result.skipped?
      row["failureMessages"] << "Test was skipped"
    else
      failure = result.failure
      text = failure ? "#{failure.class}: #{failure.message}" : "Test did not pass"
      row["failureMessages"] << text.strip[0, 2000]
    end
    @rows << row
  end
end

# 10 s per test and 45 s per suite, so both suites fit the grader's 120 s.
PUDDLE_DEADLINE = Process.clock_gettime(Process::CLOCK_MONOTONIC) + 45
module PuddleTimeout
  def run
    left = PUDDLE_DEADLINE - Process.clock_gettime(Process::CLOCK_MONOTONIC)
    limit = left < 10 ? [left, 0.01].max : 10
    Timeout.timeout(limit, Timeout::Error, "test timed out (10 s per test, 45 s per suite)") { super }
  end
end
Minitest::Test.prepend(PuddleTimeout)

puddle = PuddleReporter.new
load_errors = []
saved_stdout = $stdout
$stdout = $stderr
begin
  Dir.glob(File.join(tests, "test_*.rb")).sort.each do |file|
    begin
      load file
    rescue ScriptError, StandardError => error
      load_errors << { "fullName" => "load #{File.basename(file)}", "status" => "failed",
                       "failureMessages" => ["#{error.class}: #{error.message}"[0, 2000]] }
    end
  end
  options = { io: $stderr, seed: 0, args: "--seed 0" }
  Minitest.seed = 0
  srand 0
  reporter = Minitest::CompositeReporter.new
  reporter << Minitest::SummaryReporter.new($stderr, options)
  reporter << puddle
  Minitest.parallel_executor.start if Minitest.parallel_executor.respond_to?(:start)
  expected = Minitest::Runnable.runnables.flat_map { |klass| klass.runnable_methods.map { |name| "#{klass}##{name}" } }
  stopped = nil
  begin
    reporter.start
    Minitest.run_all_suites(reporter, options)
    Minitest.parallel_executor.shutdown if Minitest.parallel_executor.respond_to?(:shutdown)
    reporter.report
  rescue SystemExit, Timeout::Error, StandardError => error
    stopped = "#{error.class}: #{error.message}"[0, 2000]
  end
  # Every discovered test needs its own result; a run that stops early fails the rest.
  seen = puddle.rows.map { |row| row["fullName"] }
  (expected - seen).each do |name|
    puddle.rows << { "fullName" => name, "status" => "failed",
                     "failureMessages" => ["No result: the run stopped before this test finished#{stopped ? " (#{stopped})" : ""}"] }
  end
ensure
  $stdout = saved_stdout
end
rows = load_errors + puddle.rows
if rows.empty?
  rows = [{ "fullName" => "no tests discovered", "status" => "failed", "failureMessages" => ["No tests discovered"] }]
end
passed = rows.count { |row| row["status"] == "passed" }
report = {
  "numTotalTests" => rows.size, "numPassedTests" => passed,
  "numFailedTests" => rows.size - passed, "numPendingTests" => 0,
  "success" => passed == rows.size,
  "testResults" => [{ "name" => mode, "assertionResults" => rows }],
}
text = JSON.generate(report) + "\n"
begin
  File.write(output, text)
rescue SystemCallError => error
  warn "Environment error: cannot write report: #{error.message}"
  exit 2
end
exit!(passed == rows.size ? 0 : 1)
RUBY
# A supervisor kills the run after 50 s even if submitted code ignores the per-test timeout.
status=0
ruby -e '
pid = Process.spawn(RbConfig.ruby, *ARGV, pgroup: true, in: File::NULL)
deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + 50
loop do
  exit($?.exitstatus || 2) if Process.wait(pid, Process::WNOHANG)
  if Process.clock_gettime(Process::CLOCK_MONOTONIC) > deadline
    Process.kill(:KILL, -pid) rescue nil
    Process.wait(pid) rescue nil
    warn "The Ruby test run was stopped after 50 s."
    exit 3
  end
  sleep 0.02
end' "$temp/runner.rb" "$ROOT_DIR" "$1" "$2" "$temp/report.json" || status=$?
if [[ ! -e "$temp/started" ]]; then exit 2; fi
if [[ ! -s "$temp/report.json" ]] || (( status > 1 )); then
  # The process stopped before writing a trustworthy report: one failing row, never a pass.
  printf '{"numTotalTests":1,"numPassedTests":0,"numFailedTests":1,"numPendingTests":0,"success":false,"testResults":[{"name":"%s","assertionResults":[{"fullName":"ruby test run","status":"failed","failureMessages":["The Ruby test run stopped before reporting results (status %s)."]}]}]}\n' "$1" "$status" >"$temp/report.json"
  status=1
fi
if [[ -n "${VITEST_JSON_OUTPUT:-}" ]]; then cp "$temp/report.json" "$VITEST_JSON_OUTPUT"; else cat "$temp/report.json"; fi
exit "$status"
