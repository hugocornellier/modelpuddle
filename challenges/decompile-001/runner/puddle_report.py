#!/usr/bin/env python3
"""Test runner for decompile challenges (puddle's run_tests contract).

Builds the workspace's C++ (src/*.cpp plus tests/public/shim_*.cpp) into a shared library,
runs every function's differential test in its own process (a crash or hang fails only that
function), and writes a Vitest-style JSON report or prints a summary.

Sets: "public" uses runner/config.json (seed, random cases); "grade" uses
secret/tests/grade/config.json, which only the grading server has.

usage: puddle_report.py <public|grade> <workspace> <json-out | ->
       puddle_report.py --one <index> <set> <lib> <json-out>      (internal)
"""
import json
import os
import pathlib
import re
import shutil
import signal
import subprocess
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
CHALLENGE = HERE.parent
TESTS_DIR = CHALLENGE / "tests" / "public"
CONFIG = json.loads((HERE / "config.json").read_text())
TEST_MODULE, STUB_SOURCE = CONFIG["test_module"], CONFIG["stub_source"]
BUILD_TIMEOUT, FUNCTION_TIMEOUT = 90, 120
CXXFLAGS = ["-std=c++17", "-O2", "-Wall", "-Wextra", "-Wno-unused-parameter", "-fwrapv",
            "-fno-strict-aliasing", "-fPIC", "-shared"]


def test_set(name):
    if name == "public":
        return CONFIG["public"]
    path = CHALLENGE / "secret" / "tests" / "grade" / "config.json"
    if not path.exists():
        raise FileNotFoundError("the grade set is only available on the grading server")
    return json.loads(path.read_text())


def load_tests():
    sys.path.insert(0, str(TESTS_DIR))
    sys.path.insert(0, str(HERE))
    import importlib
    return importlib.import_module(TEST_MODULE)


def deslash(msg):
    """puddle masks anything that looks like a path, so name files by base name only."""
    return re.sub(r"(?:[\w.+-]+/)+([\w.+-]+)", r"\1", msg)


def describe_input(case):
    parts = []
    for k, v in case.items():
        if isinstance(v, (list, tuple)):
            parts.append(f"{k}=[{', '.join(hex(x) for x in v)}]" if len(v) <= 12 else f"{k}=<{len(v)} values>")
        elif isinstance(v, int):
            parts.append(f"{k}={v:#x}" if abs(v) > 9 else f"{k}={v}")
        else:
            parts.append(f"{k}={v!r}")
    return ", ".join(parts) if parts else "no arguments"


def run_one(index, set_name, lib, out):
    mod = load_tests()
    import difftest
    cfg = test_set(set_name)
    test = mod.TESTS[index]
    runner = difftest.Runner(HERE, lib)
    result = {"name": test.name}
    try:
        ok, total, fails = runner.run_test(test, cfg["random_cases"], cfg["seed"])
        result.update(ok=ok, total=total)
        if fails:
            i, case, mism = fails[0]
            result["message"] = (f"{total - ok} of {total} cases differ from the original. "
                                 f"First difference, input {describe_input(case)}: {'; '.join(mism[:3])}")
    except Exception as ex:
        result.update(ok=0, total=0, message=f"test error: {type(ex).__name__}: {ex}")
    pathlib.Path(out).write_text(json.dumps(result))


def build(workspace, tmp):
    cxx = shutil.which("c++") or shutil.which("g++") or shutil.which("clang++")
    if not cxx:
        return None, "build failed: no C++ compiler (c++, g++ or clang++) on PATH"
    lib = os.path.join(tmp, "libshim.so")
    sources = sorted(str(p) for p in (workspace / "src").glob("*.cpp"))
    shims = sorted(str(p) for p in TESTS_DIR.glob("shim_*.cpp"))
    cmd = [cxx] + CXXFLAGS + ["-I", str(workspace / "include")] + sources + shims + ["-o", lib]
    try:
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=BUILD_TIMEOUT)
    except subprocess.TimeoutExpired:
        return None, f"build timed out after {BUILD_TIMEOUT} s"
    if p.returncode == 0:
        return lib, None
    text = (p.stderr + p.stdout).replace(str(workspace) + "/", "")
    undefined = re.findall(r'^\s*"([^"]+)", referenced from:|undefined reference to [`\']([^\'"]+)', text, re.M)
    names = [a or b for a, b in undefined]
    if names:
        return None, "build failed: link error, undefined symbol(s): " + ", ".join(dict.fromkeys(n.lstrip("_") for n in names))
    errors = [ln.strip() for ln in text.splitlines() if " error: " in ln or ln.startswith("error:")]
    errors = [e for e in errors if "linker command failed" not in e] or [ln.strip() for ln in text.splitlines() if ln.strip()][:3]
    msg = " | ".join(errors[:3]) + (f" | ({len(errors) - 3} more errors)" if len(errors) > 3 else "")
    return None, "build failed: " + msg[:900]


def main(argv):
    if argv and argv[0] == "--one":
        run_one(int(argv[1]), argv[2], argv[3], argv[4])
        return 0
    if len(argv) != 3 or argv[0] not in ("public", "grade"):
        print(__doc__, file=sys.stderr)
        return 2
    set_name, workspace, out = argv[0], pathlib.Path(argv[1]).resolve(), argv[2]
    mod = load_tests()
    names = [t.name for t in mod.TESTS]
    source_path = workspace / STUB_SOURCE
    source = source_path.read_text(errors="replace") if source_path.exists() else ""
    tmp = tempfile.mkdtemp(prefix="decompile-")
    results, suite_message = [], ""
    try:
        try:
            test_set(set_name)
        except FileNotFoundError as ex:
            suite_message = str(ex)
        lib, err = (None, suite_message) if suite_message else build(workspace, tmp)
        if err:
            suite_message = err
        else:
            for i, name in enumerate(names):
                if f"TODO: translate {name}" in source:
                    results.append((name, False, "not translated yet: its TODO line is still in " + STUB_SOURCE, 0))
                    continue
                res_path = os.path.join(tmp, f"result-{i}.json")
                cmd = [sys.executable, "-I", str(pathlib.Path(__file__).resolve()), "--one", str(i), set_name, lib, res_path]
                try:
                    p = subprocess.run(cmd, capture_output=True, text=True, timeout=FUNCTION_TIMEOUT)
                except subprocess.TimeoutExpired:
                    results.append((name, False, f"timed out after {FUNCTION_TIMEOUT} s (an endless loop?)", 0))
                    continue
                if p.returncode < 0:
                    results.append((name, False, f"your code crashed the test process ({signal.Signals(-p.returncode).name})", 0))
                    continue
                if not os.path.exists(res_path):
                    tail = (p.stderr.strip().splitlines() or ["no output"])[-1]
                    results.append((name, False, f"test error: {tail}", 0))
                    continue
                r = json.loads(pathlib.Path(res_path).read_text())
                passed = r.get("total", 0) > 0 and r["ok"] == r["total"]
                results.append((name, passed, "" if passed else r.get("message", "failed"), r.get("total", 0)))
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    if suite_message:
        report = {"numPassedTests": 0, "numFailedTests": len(names), "numTotalTests": len(names),
                  "testResults": [{"name": "build", "message": deslash(suite_message), "assertionResults": []}]}
    else:
        n_pass = sum(1 for r in results if r[1])
        report = {"numPassedTests": n_pass, "numFailedTests": len(results) - n_pass, "numTotalTests": len(results),
                  "testResults": [{"name": TEST_MODULE, "message": "", "assertionResults": [
                      {"fullName": n, "title": n, "status": "passed" if ok else "failed",
                       "failureMessages": [] if ok else [deslash(m)]} for n, ok, m, _ in results]}]}
    if out == "-":
        print(f"{report['numPassedTests']} of {report['numTotalTests']} functions match ({set_name})")
        if suite_message:
            print(suite_message)
        for n, ok, m, cases in results:
            print(f"  {'PASS' if ok else 'FAIL'}  {n} ({cases} cases)" + ("" if ok else f": {m}"))
    else:
        pathlib.Path(out).write_text(json.dumps(report))
    return 0 if report["numPassedTests"] == report["numTotalTests"] else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
