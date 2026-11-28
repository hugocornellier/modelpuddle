#!/usr/bin/python3 -I
# flutter-prepare.py REPO RUNTIME: the CLI's Flutter package preparation
# (cli/internal/challenge/flutterstd.go, prepareFlutterStdRuntime) for the pilot grader's runtimes.
# A flutter-kind challenge's run-tests.sh only tests when RUNTIME holds a .pub-ready-<sha256> marker
# for its exact pubspec.yaml and pubspec.lock. $PILOT/runtimes is a one-time clone of
# ~/.puddle/runtimes, so a challenge first published after that clone (or whose marker was deleted
# there) has none, and its selftest fails as "invalid_test_report: public report: Vitest JSON
# report missing or malformed". pilot-server.sh load runs this before the selftest. It runs
# `flutter pub get --enforce-lockfile` against RUNTIME's pub cache with outbound network denied
# (loopback only), so it never downloads: a package missing from the cache is an error.
import hashlib, json, os, shutil, subprocess, sys, tempfile, urllib.parse

repo, target = sys.argv[1], sys.argv[2]
h = hashlib.sha256()
for n in ("pubspec.yaml", "pubspec.lock"):
    h.update((n + "\0").encode())
    with open(os.path.join(repo, n), "rb") as f:
        h.update(f.read())
key = ".pub-ready-" + h.hexdigest()
if os.path.exists(os.path.join(target, key)):
    print("flutter packages already prepared (%s)" % key[:24])
    sys.exit(0)
temp = tempfile.mkdtemp(prefix=".flutter-pub-", dir=os.path.dirname(target))
try:
    for n in ("pubspec.yaml", "pubspec.lock"):
        shutil.copyfile(os.path.join(repo, n), os.path.join(temp, n))
    bindir = os.path.join(target, "bin")
    env = dict(os.environ, PATH=bindir + ":/usr/bin:/bin", HOME=temp, PUB_CACHE=os.path.join(target, "pub-cache"),
               PUB_HOSTED_URL="https://pub.dev", FLUTTER_STORAGE_BASE_URL="http://127.0.0.1:9",
               FLUTTER_SUPPRESS_ANALYTICS="true", CI="true", TZ="UTC", LC_ALL="C.UTF-8")
    profile = ('(version 1)(allow default)(deny network*)(allow network* (local ip "localhost:*"))'
               '(allow network* (remote ip "localhost:*"))(allow network* (remote unix-socket))')
    for args in (["flutter", "config", "--no-analytics"], ["dart", "--disable-analytics"],
                 ["flutter", "pub", "get", "--enforce-lockfile"]):
        r = subprocess.run(["/usr/bin/sandbox-exec", "-p", profile, os.path.join(bindir, args[0])] + args[1:],
                           cwd=temp, env=env, capture_output=True, text=True, timeout=300)
        if r.returncode:
            sys.exit("flutter-prepare: %s failed:\n%s" % (" ".join(args), (r.stdout + r.stderr)[-2000:]))
    with open(os.path.join(temp, ".dart_tool", "package_config.json")) as f:
        config = json.load(f)
    base = "file://" + os.path.join(temp, ".dart_tool") + "/"
    for pkg in config["packages"]:
        resolved = urllib.parse.urljoin(base, pkg["rootUri"])
        pkg["rootUri"] = "../" if urllib.parse.urlparse(resolved).path.rstrip("/") == temp else resolved
    with open(os.path.join(temp, ".dart_tool", "package_graph.json")) as f:
        graph = json.load(f)
    with open(os.path.join(temp, "pubspec.yaml")) as f:
        spec = f.read()
    with open(os.path.join(temp, "pubspec.lock")) as f:
        lock = f.read()
    with open(os.path.join(target, key + ".tmp"), "w") as f:
        json.dump({"pubspec": spec, "lock": lock, "config": config, "graph": graph}, f, separators=(",", ":"))
    os.replace(os.path.join(target, key + ".tmp"), os.path.join(target, key))
    print("flutter packages prepared (%s, %d packages)" % (key[:24], len(config["packages"])))
finally:
    shutil.rmtree(temp, ignore_errors=True)
