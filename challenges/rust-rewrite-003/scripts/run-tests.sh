#!/usr/bin/env bash
# The CLI supplies its pinned Rust toolchain first on PATH. No crates, no network.
set -euo pipefail
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 2 || ( "$1" != public && "$1" != grade ) ]]; then
  echo "Usage: $0 <public|grade> <workspace>" >&2
  exit 2
fi
trap 'echo "Environment error: Rust test setup failed." >&2; exit 2' ERR
# Ignore user Rust and Cargo configuration, wrappers and flags.
unset RUSTC RUSTDOC RUSTC_WRAPPER RUSTC_WORKSPACE_WRAPPER RUSTFLAGS RUSTDOCFLAGS RUSTC_BOOTSTRAP
unset CARGO_ENCODED_RUSTFLAGS CARGO_ENCODED_RUSTDOCFLAGS CARGO_BUILD_RUSTFLAGS CARGO_BUILD_TARGET CARGO_BUILD_TARGET_DIR
unset CARGO_BUILD_RUSTC CARGO_BUILD_RUSTC_WRAPPER CARGO_BUILD_RUSTDOC CARGO_TARGET_DIR CARGO_PROFILE_TEST_DEBUG
unset RUSTUP_TOOLCHAIN RUST_TEST_THREADS RUST_TEST_NOCAPTURE RUST_MIN_STACK CARGO_MANIFEST_DIR
export TZ=UTC LC_ALL=C CARGO_NET_OFFLINE=true CARGO_TERM_COLOR=never CARGO_TERM_PROGRESS_WHEN=never
export CARGO_INCREMENTAL=0 RUST_BACKTRACE=0
if ! version=$(rustc --version 2>/dev/null) || [[ "$version" != "rustc 1.100.1 ("* ]] ||
   ! version=$(cargo --version 2>/dev/null) || [[ "$version" != "cargo 1.100.1 ("* ]]; then
  echo "Environment error: Rust 1.100.1 is required. Run puddle challenge setup first." >&2
  exit 2
fi
suite="$ROOT_DIR/tests/public"
if [[ "$1" == grade ]]; then suite="$ROOT_DIR/secret/tests/grade"; fi
if [[ ! -d "$2/src" || ! -f "$2/Cargo.toml" || ! -d "$suite" ]]; then
  echo "Environment error: workspace or test directory is missing." >&2
  exit 2
fi
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
export CARGO_HOME="$temp/cargo-home" CARGO_TARGET_DIR="$temp/target" HOME="$temp/home"
mkdir -p "$CARGO_HOME" "$CARGO_TARGET_DIR" "$HOME" "$temp/repo" "$temp/out"
cp -R "$2/." "$temp/repo/"
# Submitted tests, benches, examples, build output and Cargo config never run.
rm -rf "$temp/repo/tests" "$temp/repo/benches" "$temp/repo/examples" "$temp/repo/target" "$temp/repo/.cargo"
mkdir "$temp/repo/tests"
for file in "$suite"/*.rs; do
  if [[ -f "$file" ]]; then cp "$file" "$temp/repo/tests/"; fi
done
# Embedded std-only converter keeps the fixed public bundle allowlist unchanged.
cat > "$temp/report.rs" <<'RUST'
use std::fs;
use std::io::Write;
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

struct Row { name: String, passed: bool, message: String }

fn clip(text: &str) -> String {
    let mut out = String::new();
    for ch in text.chars() {
        if out.len() >= 2000 { break; }
        out.push(ch);
    }
    out
}

fn escape(text: &str) -> String {
    let mut out = String::new();
    for ch in text.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out
}

fn sections(stdout: &str) -> Vec<(String, String)> {
    let mut found = Vec::new();
    let mut current: Option<(String, String)> = None;
    for line in stdout.lines() {
        if let Some(rest) = line.strip_prefix("---- ") {
            if let Some(name) = rest.strip_suffix(" stdout ----") {
                if let Some(done) = current.take() { found.push(done); }
                current = Some((name.to_string(), String::new()));
                continue;
            }
        }
        if line == "failures:" || line.starts_with("test result: ") {
            if let Some(done) = current.take() { found.push(done); }
            continue;
        }
        if let Some((_, body)) = current.as_mut() {
            if body.len() < 4000 { body.push_str(line); body.push('\n'); }
        }
    }
    if let Some(done) = current.take() { found.push(done); }
    found
}

fn run(stem: &str, binary: &str, scratch: &str, deadline: Instant, rows: &mut Vec<Row>) {
    // Listing runs no test code.
    let listed: Vec<String> = match Command::new(binary).args(["--list", "--format", "terse"]).stdin(Stdio::null()).stderr(Stdio::null()).output() {
        Ok(out) => String::from_utf8_lossy(&out.stdout).lines().filter_map(|l| l.strip_suffix(": test")).map(str::to_string).collect(),
        Err(_) => Vec::new(),
    };
    let out_path = format!("{}/{}.out", scratch, stem);
    let err_path = format!("{}/{}.err", scratch, stem);
    let spawned = (|| -> std::io::Result<std::process::Child> {
        Command::new(binary)
            .args(["--test-threads=1", "--color", "never", "--format", "pretty"])
            .stdin(Stdio::null())
            .stdout(fs::File::create(&out_path)?)
            .stderr(fs::File::create(&err_path)?)
            .spawn()
    })();
    let mut child = match spawned {
        Ok(child) => child,
        Err(err) => {
            rows.push(Row { name: format!("{} (test binary)", stem), passed: false, message: format!("Could not start the test binary: {}", err) });
            return;
        }
    };
    let mut timed_out = false;
    let status = loop {
        match child.try_wait() {
            Ok(Some(status)) => break Some(status),
            Ok(None) => {}
            Err(_) => break None,
        }
        if Instant::now() >= deadline {
            let _ = child.kill();
            let _ = child.wait();
            timed_out = true;
            break None;
        }
        std::thread::sleep(Duration::from_millis(10));
    };
    let stdout = String::from_utf8_lossy(&fs::read(&out_path).unwrap_or_default()).into_owned();
    let stderr = String::from_utf8_lossy(&fs::read(&err_path).unwrap_or_default()).into_owned();
    eprintln!("=== {} ===\n{}{}", stem, clip(&stdout), clip(&stderr));
    let details = sections(&stdout);
    let start = rows.len();
    for line in stdout.lines() {
        let Some(rest) = line.strip_prefix("test ") else { continue };
        let Some((name, outcome)) = rest.rsplit_once(" ... ") else { continue };
        let name = name.strip_suffix(" - should panic").unwrap_or(name);
        let full = format!("{}::{}", stem, name);
        if rows[start..].iter().any(|row| row.name == full) { continue; }
        let (passed, message) = match outcome {
            "ok" => (true, String::new()),
            "FAILED" => {
                let body = details.iter().find(|(n, _)| n == name).map(|(_, b)| b.trim().to_string()).unwrap_or_default();
                (false, if body.is_empty() { "Test failed".to_string() } else { body })
            }
            o if o.starts_with("ignored") => (false, "Test was ignored".to_string()),
            _ => continue,
        };
        rows.push(Row { name: full, passed, message: clip(&message) });
    }
    let ended = if timed_out {
        "the suite used up its 40 s time budget".to_string()
    } else {
        match status.and_then(|s| s.code()) {
            Some(code) => format!("the test binary exited with code {}", code),
            None => "the test binary was killed by a signal".to_string(),
        }
    };
    // Every listed test needs its own result line; a binary that stops early fails the rest.
    for name in &listed {
        let full = format!("{}::{}", stem, name);
        if !rows[start..].iter().any(|row| row.name == full) {
            rows.push(Row { name: full, passed: false, message: format!("No result: {} before this test finished.", ended) });
        }
    }
    let all_passed = rows[start..].iter().all(|row| row.passed);
    let ok = matches!(status, Some(s) if s.success());
    if rows.len() == start {
        rows.push(Row { name: format!("{} (test binary)", stem), passed: false, message: clip(&format!("No test results reported: {}. {}", ended, stderr.trim())) });
    } else if !ok && all_passed {
        // A test binary that exits early or fails must never pass vacuously.
        rows.push(Row { name: format!("{} (test binary)", stem), passed: false, message: clip(&format!("The test binary did not finish cleanly: {}. {}", ended, stderr.trim())) });
    }
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let (mode, list, build_status, build_log, scratch, output) = (&args[1], &args[2], &args[3], &args[4], &args[5], &args[6]);
    let mut rows: Vec<Row> = Vec::new();
    if build_status != "0" {
        let log = String::from_utf8_lossy(&fs::read(build_log).unwrap_or_default()).into_owned();
        rows.push(Row { name: "cargo test build".to_string(), passed: false, message: clip(&format!("Build failed: {}", log.trim())) });
    } else {
        let listing = fs::read_to_string(list).unwrap_or_default();
        let deadline = Instant::now() + Duration::from_secs(40);
        for line in listing.lines() {
            if let Some((stem, binary)) = line.split_once('\t') {
                run(stem, binary, scratch, deadline, &mut rows);
            }
        }
        if rows.is_empty() {
            rows.push(Row { name: "rust tests".to_string(), passed: false, message: "No tests discovered".to_string() });
        }
    }
    let passed = rows.iter().filter(|row| row.passed).count();
    let mut json = format!(
        "{{\"numTotalTests\":{},\"numPassedTests\":{},\"numFailedTests\":{},\"numPendingTests\":0,\"success\":{},\"testResults\":[{{\"name\":\"{}\",\"assertionResults\":[",
        rows.len(), passed, rows.len() - passed, passed == rows.len(), escape(mode));
    for (i, row) in rows.iter().enumerate() {
        if i > 0 { json.push(','); }
        let messages = if row.passed { String::new() } else { format!("\"{}\"", escape(&row.message)) };
        json.push_str(&format!("{{\"fullName\":\"{}\",\"status\":\"{}\",\"failureMessages\":[{}]}}",
            escape(&row.name), if row.passed { "passed" } else { "failed" }, messages));
    }
    json.push_str("]}]}\n");
    let written = if output == "-" {
        std::io::stdout().write_all(json.as_bytes()).and_then(|_| std::io::stdout().flush())
    } else {
        fs::write(output, json.as_bytes())
    };
    if let Err(err) = written {
        eprintln!("Environment error: cannot write report: {}", err);
        std::process::exit(2);
    }
    std::process::exit(if passed == rows.len() { 0 } else { 1 });
}
RUST
rustc --edition 2024 -O -o "$temp/report" "$temp/report.rs" >"$temp/report-build.log" 2>&1
build_status=0
(cd "$temp/repo" && cargo test --offline --locked --test '*' --no-run) >"$temp/build.log" 2>&1 || build_status=$?
# Cargo names every test binary as "Executable tests/<stem>.rs (<path>)".
sed -n 's/^ *Executable tests\/\([A-Za-z0-9_-]*\)\.rs (\(.*\))$/\1	\2/p' "$temp/build.log" | sort >"$temp/binaries"
sed -n '1,200p' "$temp/build.log" | cut -b 1-500 >&2
trap - ERR
cd "$temp/repo"
"$temp/report" "$1" "$temp/binaries" "$build_status" "$temp/build.log" "$temp/out" "${VITEST_JSON_OUTPUT:--}"
