#!/usr/bin/env python3
"""Play a challenge the way a brand-new player does, in a terminal emulator (pyte), printing every screen.

Fresh HOME, no Node on PATH, plain `puddle` (or `puddle start`) against a server: open the first challenge (its
one-time setup starts: bundle download, pinned Node, npm ci), choose the model in the picker, wait for setup, send
one prompt, /done, and show the results screen. Release rule (LOG.md lesson 15): run this before every CLI release.

Usage: drive_stranger.py <puddle-binary> <fresh-home> <server-url> <model> <prompt-file> [plain|start] [cols] [rows]
Needs pyte:  python3 -m venv /tmp/tuivenv && /tmp/tuivenv/bin/pip install pyte
"""
import os, pty, re, sys, time, select, fcntl, termios, struct, pyte
BIN, HOME, SERVER, MODEL, PROMPT = sys.argv[1:6]
MODE = sys.argv[6] if len(sys.argv) > 6 else "plain"
COLS = int(sys.argv[7]) if len(sys.argv) > 7 else 100
ROWS = int(sys.argv[8]) if len(sys.argv) > 8 else 30
class Screen(pyte.Screen):
    """pyte ignores CSI S/T (scroll up/down), which the TUI uses; see drive_tui.py."""
    def _scroll(self, count, down):
        y, x = self.cursor.y, self.cursor.x
        self.cursor.y = self.margins.top if self.margins else 0
        (self.insert_lines if down else self.delete_lines)(max(1, count or 1))
        self.cursor.y, self.cursor.x = y, x
    def scroll_down(self, count=None, *a, **k): self._scroll(count, True)
    def scroll_up(self, count=None, *a, **k): self._scroll(count, False)
class Stream(pyte.ByteStream):
    csi = dict(pyte.ByteStream.csi, S="scroll_up", T="scroll_down")
screen = Screen(COLS, ROWS); stream = Stream(screen)
env = {"HOME": HOME, "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "TERM": "xterm-256color", "LANG": "en_US.UTF-8"}
argv = [BIN] + (["start"] if MODE == "start" else []) + ["--server", SERVER]
start = time.time()
pid, fd = pty.fork()
if pid == 0:
    os.execve(BIN, argv, env)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))
def pump(sec):
    end = time.time() + sec
    while time.time() < end:
        r, _, _ = select.select([fd], [], [], 0.1)
        if r:
            try: stream.feed(os.read(fd, 65536))
            except OSError: return
def snap(label):
    print(f"\n===== {label} (t={time.time() - start:.0f}s) =====")
    for line in screen.display: print(line.rstrip())
    sys.stdout.flush()
def send(b): os.write(fd, b)
def typ(s):
    for ch in s: send(ch.encode()); time.sleep(0.01)
def visible(text): return any(text in l for l in screen.display)
def wait_for(texts, timeout):
    end = time.time() + timeout
    while time.time() < end:
        pump(0.5)
        for t in texts:
            if visible(t): return t
    return None
def selected_model():
    for l in screen.display:
        s = l.strip()
        if s.startswith("❯"):
            parts = s[1:].split()
            return parts[0] if parts else ""
    return None

print(f"argv: {argv}\nenv: {env}")
ok = wait_for(["abc-001"], 30); snap(f"1. launch: challenge list (abc-001 listed: {bool(ok)})")
send(b"\r"); pump(2); snap("2. enter: challenge page, first-time setup starts")
send(b"m"); wait_for([MODEL], 30)
for _ in range(30): send(b"k"); pump(0.05)
for _ in range(30):
    if selected_model() == MODEL: break
    send(b"j"); pump(0.3)
snap(f"3. model picker (selected: {selected_model()})")
send(b"\r"); pump(2); snap("4. model chosen, back on the challenge page")
deadline, last = time.time() + 900, 0
while time.time() < deadline:
    send(b"\r"); pump(5)
    if visible("Mode 1"): break
    if time.time() - last > 30:
        snap("5. setup in progress"); last = time.time()
snap(f"6. play screen (reached: {visible('Mode 1')})")
typ(open(PROMPT).read().strip().replace("\n", " ")); pump(1); send(b"\r")
# Wait until the reply is finished before /done: a cold model load from the external drive can take minutes, and
# /done while the first request is still loading ends the run with 0 tokens.
def working(): return any(c in l for l in screen.display for c in "◐◓◑◒")
def has_tokens(): return any(re.search(r"(^|[^\d,])[1-9][\d,]* tokens", l) for l in screen.display)
end, idle_since, shown = time.time() + 900, None, 0
while time.time() < end:
    pump(1)
    if has_tokens() and not working():
        idle_since = idle_since or time.time()
        if time.time() - idle_since >= 3: break
    else:
        idle_since = None
    if time.time() - shown > 30:
        snap("7. model working"); shown = time.time()
snap("7. model reply finished")
typ("/done"); pump(1); send(b"\r")
res = wait_for(["INCLUDED TESTS PASSED", "DID NOT PASS", "PASSED", "FAILED"], 600)
pump(3); snap(f"8. results (matched: {res})")
send(b"q"); pump(2)
try: os.kill(pid, 9)
except OSError: pass
