#!/usr/bin/env python3
"""Test runner for decompile challenges (puddle's run_tests contract).

Builds the workspace's C++ (src/*.cpp plus tests/public/shim_*.cpp) into a shared library,
checks what the translation imports (check_imports), runs every function's differential test
in its own process (a crash or hang fails only that function), and writes a Vitest-style JSON
report or prints a summary. The library itself only ever runs in runner/host, a child process
that sees the inputs and never the original's results (difftest.py).

Sets: "public" uses runner/config.json (seed, random cases) and tests/public; "grade" uses
secret/tests/grade/config.json and the test module it names there, which only the grading
server has.

usage: puddle_report.py <public|grade> <workspace> <json-out | ->
       puddle_report.py --one <index> <set> <lib> <host> <json-out>      (internal)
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
import time

HERE = pathlib.Path(__file__).resolve().parent
CHALLENGE = HERE.parent
TESTS_DIR = CHALLENGE / "tests" / "public"
GRADE_DIR = CHALLENGE / "secret" / "tests" / "grade"
CONFIG = json.loads((HERE / "config.json").read_text())
TEST_MODULE, STUB_SOURCE = CONFIG["test_module"], CONFIG["stub_source"]
# The grading server gives one container 120 s for both sets (public, then grade), so each set
# has a SET_BUDGET for its build and every function together; a function that hangs costs at most
# FUNCTION_TIMEOUT (difftest.HOST_TIMEOUT is shorter, so its own message usually wins) and the
# functions after it still run. A normal set takes about 3 s.
BUILD_TIMEOUT, FUNCTION_TIMEOUT, SET_BUDGET = 20, 20, 50
DEADLINE = time.monotonic() + SET_BUDGET
CXXFLAGS = ["-std=c++17", "-O2", "-Wall", "-Wextra", "-Wno-unused-parameter", "-fwrapv",
            "-fno-strict-aliasing", "-fPIC"]
LINUX = sys.platform.startswith("linux")
# Symbols a translation's objects may import: C++ runtime names (mangled, _Z...), compiler and
# loader helpers, libgcc's arithmetic helpers (__popcountdi2, __udivti3, ...), and the memory
# builtins -O2 can emit. Any other C symbol (dlsym, popen, a Python API call) means the code
# reaches outside its own logic. This is a second layer: the library already runs in a process
# of its own that never holds the original's results (difftest.py).
ALLOWED_IMPORTS = re.compile(r"_*(Z\w+|cxa_\w+|ITM_\w+|gmon_start__|memcpy|memmove|memset|memcmp|bzero"
                             r"|stack_chk_\w+|dyld_stub_binder|Unwind_\w+|gxx_personality_v0|dso_handle"
                             r"|tls_get_addr|GLOBAL_OFFSET_TABLE_|aarch64_\w+|[a-z]+(?:[sdtx]f|[sdt]i)[234])")


def test_set(name):
    if name == "public":
        return CONFIG["public"]
    path = GRADE_DIR / "config.json"
    if not path.exists():
        raise FileNotFoundError("the grade set is only available on the grading server")
    return json.loads(path.read_text())


def load_tests(set_name):
    sys.path.insert(0, str(TESTS_DIR))
    sys.path.insert(0, str(HERE))
    import importlib
    module = TEST_MODULE
    if set_name == "grade" and (GRADE_DIR / "config.json").exists():
        module = test_set("grade").get("test_module", TEST_MODULE)
        sys.path.insert(0, str(GRADE_DIR))
    return importlib.import_module(module)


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


def run_one(index, set_name, lib, host, out):
    mod = load_tests(set_name)
    import difftest
    cfg = test_set(set_name)
    test = mod.TESTS[index]
    runner = difftest.Runner(HERE, host, lib)
    result = {"name": test.name}
    try:
        ok, total, fails = runner.run_test(test, cfg["random_cases"], cfg["seed"])
        result.update(ok=ok, total=total)
        if fails:
            i, case, mism = fails[0]
            result["message"] = (f"{total - ok} of {total} cases differ from the original. "
                                 f"First difference, input {describe_input(case)}: {'; '.join(mism[:3])}")
    except difftest.HostError as ex:
        result.update(ok=0, total=0, message=str(ex))
    except Exception as ex:
        result.update(ok=0, total=0, message=f"test error: {type(ex).__name__}: {ex}")
    pathlib.Path(out).write_text(json.dumps(result))


def time_left(limit):
    return max(0.0, min(limit, DEADLINE - time.monotonic()))


def run_group(cmd, timeout, cwd=None):
    """subprocess.run in its own process group, all of which is killed on timeout (a hung host
    process would otherwise keep a CPU busy for the functions after it)."""
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, cwd=cwd,
                         start_new_session=True)
    try:
        out, err = p.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        os.killpg(p.pid, signal.SIGKILL)
        p.communicate()
        raise
    return subprocess.CompletedProcess(cmd, p.returncode, out, err)


def compile_step(cmd, workspace, cwd=None):
    """Runs one compiler command; returns None or a build-failure message."""
    try:
        p = run_group(cmd, time_left(BUILD_TIMEOUT), cwd=cwd)
    except subprocess.TimeoutExpired:
        return "build failed: the build did not finish in the test time"
    return None if p.returncode == 0 else failure_message(p, workspace)


def find_nm(cxx):
    nm = shutil.which("nm")
    if nm:
        return nm
    p = run_group([cxx, "-dumpmachine"], time_left(BUILD_TIMEOUT))
    return shutil.which(p.stdout.strip() + "-nm") if p.returncode == 0 and p.stdout.strip() else None


def check_imports(objects, set_name, cxx):
    """The import gate: every symbol the translation's objects use must be defined in src/ or
    be on ALLOWED_IMPORTS. The grade set fails closed when there is no nm."""
    nm = find_nm(cxx)
    if not nm:
        return "build failed: the grader has no nm to check the build with" if set_name == "grade" else None
    defined, used = set(), set()
    for obj in objects:
        p = run_group([nm, "-g", obj], time_left(BUILD_TIMEOUT))
        if p.returncode != 0:
            return "build failed: could not list the symbols of the build"
        for ln in p.stdout.splitlines():
            f = ln.split()
            if len(f) == 2 and f[0] in ("U", "w", "v"):
                used.add(f[1])
            elif len(f) >= 3:
                defined.add(f[-1])
    bad = sorted({n.lstrip("_") for n in used - defined if not ALLOWED_IMPORTS.fullmatch(n)})
    if bad:
        return ("build failed: the translation calls code outside src/ (" + ", ".join(bad[:6]) +
                "); a translation needs only its own arithmetic, loads and stores")
    return None


def build(workspace, tmp, set_name):
    cxx = shutil.which("c++") or shutil.which("g++") or shutil.which("clang++")
    if not cxx:
        return None, None, "build failed: no C++ compiler (c++, g++ or clang++) on PATH"
    lib, host, objdir = os.path.join(tmp, "libshim.so"), os.path.join(tmp, "host"), os.path.join(tmp, "obj")
    os.mkdir(objdir)
    sources = sorted(str(p) for p in (workspace / "src").glob("*.cpp"))
    shims = sorted(str(p) for p in TESTS_DIR.glob("shim_*.cpp"))
    err = compile_step([cxx] + CXXFLAGS + ["-I", str(workspace / "include"), "-c"] + sources, workspace, cwd=objdir)
    objects = sorted(str(p) for p in pathlib.Path(objdir).glob("*.o"))
    try:
        err = err or check_imports(objects, set_name, cxx)
    except subprocess.TimeoutExpired:
        err = "build failed: the build did not finish in the test time"
    err = err or compile_step([cxx] + CXXFLAGS + ["-shared", "-I", str(workspace / "include")] + objects + shims +
                              (["-Wl,-z,defs"] if LINUX else []) + ["-o", lib], workspace)
    err = err or compile_step([cxx, "-std=c++17", "-O2", str(HERE / "host.cpp"), "-o", host] +
                              (["-ldl"] if LINUX else []), workspace)
    return (None, None, err) if err else (lib, host, None)


def failure_message(p, workspace):
    text = (p.stderr + p.stdout).replace(str(workspace) + "/", "")
    undefined = re.findall(r'^\s*"([^"]+)", referenced from:|undefined reference to [`\']([^\'"]+)', text, re.M)
    names = [a or b for a, b in undefined]
    if names:
        return "build failed: link error, undefined symbol(s): " + ", ".join(dict.fromkeys(n.lstrip("_") for n in names))
    errors = [ln.strip() for ln in text.splitlines() if " error: " in ln or ln.startswith("error:")]
    errors = [e for e in errors if "linker command failed" not in e] or [ln.strip() for ln in text.splitlines() if ln.strip()][:3]
    msg = " | ".join(errors[:3]) + (f" | ({len(errors) - 3} more errors)" if len(errors) > 3 else "")
    return "build failed: " + msg[:900]


def main(argv):
    if argv and argv[0] == "--one":
        run_one(int(argv[1]), argv[2], argv[3], argv[4], argv[5])
        return 0
    if len(argv) != 3 or argv[0] not in ("public", "grade"):
        print(__doc__, file=sys.stderr)
        return 2
    set_name, workspace, out = argv[0], pathlib.Path(argv[1]).resolve(), argv[2]
    mod = load_tests(set_name)
    names = [t.name for t in mod.TESTS]
    tmp = tempfile.mkdtemp(prefix="decompile-")
    results, suite_message = [], ""
    try:
        try:
            test_set(set_name)
        except FileNotFoundError as ex:
            suite_message = str(ex)
        lib, host, err = (None, None, suite_message) if suite_message else build(workspace, tmp, set_name)
        if err:
            suite_message = err
        else:
            for i, name in enumerate(names):
                res_path = os.path.join(tmp, f"result-{i}.json")
                cmd = [sys.executable, "-I", str(pathlib.Path(__file__).resolve()), "--one", str(i), set_name, lib, host, res_path]
                timeout = time_left(FUNCTION_TIMEOUT)
                if timeout < 1:
                    results.append((name, False, f"not run: the set's {SET_BUDGET} s test time ran out (an endless loop in an earlier function?)", 0))
                    continue
                try:
                    p = run_group(cmd, timeout)
                except subprocess.TimeoutExpired:
                    results.append((name, False, f"timed out after {timeout:.0f} s (an endless loop?)", 0))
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
        # A build that fails is the translation's failure, not the runner's: every function is
        # reported failed with the build's message. A suite with no assertions is an invalid report
        # to the grading server (countTests), which would grade the run "hidden ?/?" instead of 0/N.
        results = [(n, False, suite_message, 0) for n in names]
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
            print(f"  {'PASS' if ok else 'FAIL'}  {n} ({cases} cases)" + ("" if ok else ": not run" if suite_message else f": {m}"))
    else:
        pathlib.Path(out).write_text(json.dumps(report))
    return 0 if report["numPassedTests"] == report["numTotalTests"] else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
