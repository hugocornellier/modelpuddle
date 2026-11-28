#!/usr/bin/python3 -I
# docker-shim: the few `docker` commands the ModelPuddle server runs, done natively on this Mac,
# for the local pilot server only (ops/pilot/pilot-server.sh puts it first on the server's PATH
# as `docker`). The Mac has no Docker; a Linux VM (colima) would cost several GB of RAM and
# amd64 emulation next to the sweep's Ollama, so the pilot grades without containers instead:
#
#   docker build [--pull] -t IMAGE DIR   runs the grading Dockerfile's FROM/COPY/WORKDIR/RUN
#                                        steps into a directory "image" (RUN: only npm ci runs;
#                                        apt-get patch, chmod and chown are no-ops here)
#   docker run --rm --name N ... IMAGE sh -c SCRIPT grader /input
#                                        APFS-clones the image tree into a fresh temp dir, maps
#                                        /work and the /input mount there, and runs the server's
#                                        unchanged grading script under sandbox-exec: no network
#                                        except loopback (as --network none), writes only inside
#                                        the temp dir, nice 10, the image's toolchain from the
#                                        CLI's pinned runtimes (same versions as the base images)
#   docker rm -f N                       kills a timed-out run's process group
#   docker tag OLD NEW                   copies an image (admin rename-challenge)
#
# Gaps against the droplet (say them when reporting pilot verdicts): macOS instead of Debian,
# BSD patch instead of GNU patch 2.7.6 (same --fuzz=0 --batch, plain `diff -u` patches only),
# python-build-standalone's SQLite instead of Debian's, no --memory/--pids-limit, GOMAXPROCS=1
# stands in for --cpus 1. The droplet's own selftest after publish (gate 4) stays the check
# of the real grader.
#
# Env: PILOT_DOCKER_STORE (image and container state), PILOT_RUNTIMES (a copy of
# ~/.puddle/runtimes: the CLI's python, go, flutter and node toolchains).
import json, os, re, select, shutil, signal, subprocess, sys, tempfile, threading, time

STORE = os.environ.get("PILOT_DOCKER_STORE", "")
RUNTIMES = os.environ.get("PILOT_RUNTIMES", "")
# The server kills `docker run` at 120 s and then runs `docker rm -f`. The shim does not rely on
# that: a watchdog process kills the run's process group at RUN_LIMIT, or as soon as the shim
# dies (exec.CommandContext SIGKILLs only the shim, never the grading processes under it).
RUN_LIMIT = int(os.environ.get("PILOT_RUN_LIMIT", "150"))
BUILD_LIMIT = int(os.environ.get("PILOT_BUILD_LIMIT", "600"))

GO_ENV = {"GOTOOLCHAIN": "local", "GOFLAGS": "", "GOPROXY": "off", "GOSUMDB": "off", "GO111MODULE": "on",
          "CGO_ENABLED": "0", "TZ": "UTC", "LC_ALL": "C.UTF-8", "GOENV": "off", "GOWORK": "off"}


def base_runtime(base):
    """The runtime bin dir and image ENV that stand in for a grading base image."""
    if base == "modelpuddle-python-base:1":
        return "python-3.12.12-20251014-aarch64-apple-darwin/bin", {"LANG": "C.UTF-8"}
    if base == "modelpuddle-go-base:1":
        return "go-1.27.3-darwin-arm64/bin", GO_ENV
    if base == "modelpuddle-flutter-base:1":
        # The flutter tool rewrites its stamps and lock under bin/cache on every start; the base
        # image makes that directory world-writable (chmod a+rwX) for the grading user too.
        rt = os.path.join(RUNTIMES, "flutter-3.47.9-darwin-arm64")
        return "flutter-3.47.9-darwin-arm64/bin", {"PUB_CACHE": rt + "/pub-cache", "FLUTTER_SUPPRESS_ANALYTICS": "true",
                                                   "CI": "true", "TZ": "UTC", "LC_ALL": "C.UTF-8",
                                                   "PILOT_WRITABLE": rt + "/bin/cache"}
    if base == "modelpuddle-decompile-base:1":
        return "python-decompile/bin", {"LANG": "C.UTF-8"}
    m = re.fullmatch(r"node:(\d+\.\d+\.\d+)-slim", base)
    if m:
        return "node-v%s-darwin-arm64/bin" % m.group(1), {"NODE_VERSION": m.group(1)}
    return None, None


def die(msg, code=1):
    sys.stderr.write("docker-shim: %s\n" % msg)
    sys.exit(code)


def image_dir(image):
    return os.path.join(STORE, "images", re.sub(r"[^A-Za-z0-9_.-]", "_", image))


def clone(src, dst):
    subprocess.run(["/bin/cp", "-cR", src, dst], check=True)


def dockerfile_steps(text):
    lines, cur = [], ""
    for raw in text.splitlines():
        s = raw.rstrip()
        if not cur and (not s.strip() or s.lstrip().startswith("#")):
            continue
        if s.endswith("\\"):
            cur += s[:-1] + " "
            continue
        lines.append((cur + s).strip())
        cur = ""
    if cur:
        lines.append(cur.strip())
    for line in lines:
        word, _, rest = line.partition(" ")
        yield word.upper(), rest.strip()


def copy_into(srcp, target):
    """Docker COPY: a directory's contents merge into target; a file lands at target, or inside
    it when target ends with a slash."""
    if os.path.isdir(srcp):
        os.makedirs(target, exist_ok=True)
        for name in os.listdir(srcp):
            s = os.path.join(srcp, name)
            d = os.path.join(target, name)
            if os.path.isdir(d) and os.path.isdir(s):
                subprocess.run(["/bin/cp", "-cR", s + "/.", d], check=True)
            else:
                if os.path.lexists(d):
                    os.remove(d)
                clone(s, d)
    else:
        if target.endswith("/"):
            os.makedirs(target, exist_ok=True)
            target = os.path.join(target, os.path.basename(srcp))
        else:
            os.makedirs(os.path.dirname(target), exist_ok=True)
        if os.path.lexists(target):
            os.remove(target)
        clone(srcp, target)


def build(args):
    image, context, i = None, None, 0
    while i < len(args):
        a = args[i]
        if a == "--pull":
            pass
        elif a == "-t":
            i += 1
            image = args[i]
        elif a.startswith("-"):
            die("build: unsupported flag " + a)
        else:
            context = a
        i += 1
    if not image or not context:
        die("build: need -t IMAGE and a context dir")
    with open(os.path.join(context, "Dockerfile")) as f:
        steps = list(dockerfile_steps(f.read()))
    os.makedirs(os.path.join(STORE, "images"), exist_ok=True)
    work = tempfile.mkdtemp(prefix=".build-", dir=os.path.join(STORE, "images"))
    root = os.path.join(work, "root")
    os.makedirs(root)
    meta = {"image": image, "base": None, "workdir": "/", "env": {}, "built_at": int(time.time())}
    bindir = None
    try:
        for word, rest in steps:
            if word == "FROM":
                meta["base"] = rest
                bindir, env = base_runtime(rest)
                if bindir is None:
                    die("build: no local runtime stands in for base image " + rest)
                if not os.path.isdir(os.path.join(RUNTIMES, bindir)):
                    die("build: runtime missing: " + os.path.join(RUNTIMES, bindir))
                meta["env"].update(env)
                meta["bin"] = bindir
            elif word == "COPY":
                parts = [p for p in rest.split() if not p.startswith("--chown=")]
                if len(parts) < 2 or (len(parts) > 2 and not parts[-1].endswith("/")):
                    die("build: unsupported COPY " + rest)
                dst = parts[-1]
                if not dst.startswith("/"):
                    dst = os.path.join(meta["workdir"], dst)
                    if parts[-1].endswith("/"):
                        dst = dst.rstrip("/") + "/"
                for src in parts[:-1]:
                    copy_into(os.path.join(context, src), root + dst)
            elif word == "WORKDIR":
                meta["workdir"] = rest
                os.makedirs(root + rest, exist_ok=True)
            elif word == "USER":
                pass
            elif word == "ENV":
                for k, v in re.findall(r"(\w+)=(\S*)", rest):
                    meta["env"][k] = v
            elif word == "RUN":
                cmd = rest
                if cmd.startswith("apt-get ") or cmd.startswith("chmod ") or cmd.startswith("chown "):
                    continue  # patch comes with macOS; file modes are copied as they are
                if cmd.startswith("npm ci"):
                    if cmd.split("&&")[0].strip() != "npm ci":
                        die("build: unsupported RUN " + cmd)
                    env = dict(os.environ, PATH=os.path.join(RUNTIMES, bindir) + ":/usr/bin:/bin")
                    r = subprocess.run([os.path.join(RUNTIMES, bindir, "npm"), "ci", "--no-audit", "--no-fund"],
                                       cwd=root + meta["workdir"], env=env, stdout=sys.stderr, timeout=BUILD_LIMIT)
                    if r.returncode:
                        die("build: npm ci failed", r.returncode)
                    continue
                die("build: unsupported RUN " + cmd)
            else:
                die("build: unsupported instruction " + word)
        with open(os.path.join(work, "meta.json"), "w") as f:
            json.dump(meta, f, indent=1)
        final = image_dir(image)
        if os.path.exists(final):
            old = final + ".old-%d" % os.getpid()
            os.rename(final, old)
            shutil.rmtree(old)
        os.rename(work, final)
        print("Successfully tagged " + image)
    finally:
        if os.path.exists(work):
            shutil.rmtree(work)


def tag(args):
    if len(args) != 2:
        die("tag: need OLD NEW")
    src, dst = image_dir(args[0]), image_dir(args[1])
    if not os.path.isdir(src):
        die("No such image: " + args[0])
    if os.path.exists(dst):
        shutil.rmtree(dst)
    tmp = dst + ".tmp-%d" % os.getpid()
    clone(src, tmp)
    with open(os.path.join(tmp, "meta.json")) as f:
        meta = json.load(f)
    meta["image"] = args[1]
    with open(os.path.join(tmp, "meta.json"), "w") as f:
        json.dump(meta, f, indent=1)
    os.rename(tmp, dst)


def container_file(name):
    return os.path.join(STORE, "containers", re.sub(r"[^A-Za-z0-9_.-]", "_", name) + ".json")


def kill_container(name, pgid=None):
    path = container_file(name)
    try:
        with open(path) as f:
            c = json.load(f)
    except (OSError, ValueError):
        return False
    if pgid is not None and c.get("pgid") != pgid:
        return False  # already removed, and the name reused by a later run
    try:
        os.killpg(c["pgid"], signal.SIGKILL)
    except OSError:
        pass
    shutil.rmtree(c["tmp"], ignore_errors=True)
    try:
        os.remove(path)
    except OSError:
        pass
    return True


def rm(args):
    names = [a for a in args if not a.startswith("-")]
    for n in names:
        if not kill_container(n):
            sys.stderr.write("Error response from daemon: No such container: %s\n" % n)
            sys.exit(1)
        print(n)


def sandbox_profile(tmp, writable=()):
    extra = "".join(' (subpath "%s")' % w for w in writable)
    return ('(version 1)(allow default)'
            '(deny network*)(allow network* (local ip "localhost:*"))(allow network* (remote ip "localhost:*"))'
            '(allow network* (remote unix-socket))'
            '(deny file-write*)(allow file-write* (subpath "%s") (subpath "/dev") (subpath "/private/var/folders")%s)'
            % (tmp, extra))


_watch_fd = None


def watchdog(name, pgid):
    """Fork a process that removes the container at RUN_LIMIT or when the shim exits, however it
    exits: it waits on a pipe whose only write end the shim holds."""
    global _watch_fd
    r, w = os.pipe()
    if os.fork():
        os.close(r)
        _watch_fd = w  # kept open until the shim exits
        return
    try:
        os.setsid()
        os.close(w)
        devnull = os.open(os.devnull, os.O_RDWR)
        for fd in (0, 1, 2):
            os.dup2(devnull, fd)
        os.closerange(3, r)
        os.closerange(r + 1, 1 << 16)
        select.select([r], [], [], RUN_LIMIT + 5)
        kill_container(name, pgid)
    finally:
        os._exit(0)


def run(args):
    with_value = {"--name", "--pull", "--network", "--user", "--memory", "--cpus", "--pids-limit", "--cap-drop",
                  "--security-opt", "--mount", "--workdir"}
    opts, i = {}, 0
    while i < len(args) and args[i].startswith("-"):
        a = args[i]
        if a == "--rm":
            opts["rm"] = True
        elif a in with_value:
            i += 1
            opts.setdefault(a, []).append(args[i])
        else:
            die("run: unsupported flag " + a, 125)
        i += 1
    if i >= len(args):
        die("run: missing image", 125)
    image, cmd = args[i], args[i + 1:]
    if opts.get("--network", ["none"])[-1] != "none":
        die("run: only --network none is supported", 125)
    idir = image_dir(image)
    if not os.path.isdir(idir):
        sys.stderr.write("docker: Error response from daemon: No such image: %s\n" % image)
        sys.exit(125)
    with open(os.path.join(idir, "meta.json")) as f:
        meta = json.load(f)
    mounts = {}
    for m in opts.get("--mount", []):
        kv = dict(p.split("=", 1) if "=" in p else (p, "") for p in m.split(","))
        mounts[kv["dst"]] = kv["src"]
    os.makedirs(os.path.join(STORE, "tmp"), exist_ok=True)
    os.makedirs(os.path.join(STORE, "containers"), exist_ok=True)
    tmp = os.path.realpath(tempfile.mkdtemp(prefix="run-", dir=os.path.join(STORE, "tmp")))
    root = os.path.join(tmp, "root")
    clone(os.path.join(idir, "root"), root)
    os.makedirs(os.path.join(tmp, "home"))
    os.makedirs(os.path.join(tmp, "tmp"))

    def mapped(s):
        for dst, src in mounts.items():
            if s == dst or s.startswith(dst + "/"):
                return src + s[len(dst):]
        # absolute /work paths inside the grading script and its arguments
        return re.sub(r"(?<![\w./-])/work(?=[/\s\"']|$)", lambda _: root + "/work", s)

    cmd = [mapped(c) for c in cmd]
    workdir = root + opts.get("--workdir", [meta["workdir"]])[-1]
    env = {"PATH": os.path.join(RUNTIMES, meta["bin"]) + ":/usr/bin:/bin:/usr/sbin:/sbin",
           "HOME": os.path.join(tmp, "home"), "TMPDIR": os.path.join(tmp, "tmp"), "GOMAXPROCS": "1"}
    env.update(meta["env"])
    writable = [w for w in env.pop("PILOT_WRITABLE", "").split(":") if w]
    name = opts.get("--name", ["puddle-shim-%d" % os.getpid()])[-1]
    p = subprocess.Popen(["/usr/bin/sandbox-exec", "-p", sandbox_profile(tmp, writable), "/usr/bin/nice", "-n", "10"] + cmd,
                         cwd=workdir, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                         stderr=subprocess.PIPE, start_new_session=True)
    with open(container_file(name), "w") as f:
        json.dump({"pgid": p.pid, "tmp": tmp, "image": image}, f)
    watchdog(name, p.pid)

    def relay(src, dst):
        for chunk in iter(lambda: src.read1(65536), b""):
            dst.write(chunk)
            dst.flush()

    threads = [threading.Thread(target=relay, args=(p.stdout, sys.stdout.buffer), daemon=True),
               threading.Thread(target=relay, args=(p.stderr, sys.stderr.buffer), daemon=True)]
    for t in threads:
        t.start()
    try:
        rc = p.wait(timeout=RUN_LIMIT)
    except subprocess.TimeoutExpired:
        rc = 137
    for t in threads:
        t.join(timeout=5)
    kill_container(name)  # also removes the temp tree (--rm)
    sys.exit(rc)


def main():
    if not STORE or not RUNTIMES:
        die("PILOT_DOCKER_STORE and PILOT_RUNTIMES must be set", 125)
    if len(sys.argv) < 2:
        die("usage: docker build|run|rm|tag ...")
    sub, args = sys.argv[1], sys.argv[2:]
    if sub == "build":
        build(args)
    elif sub == "run":
        run(args)
    elif sub == "rm":
        rm(args)
    elif sub == "tag":
        tag(args)
    else:
        die("unsupported command " + sub)


if __name__ == "__main__":
    main()
