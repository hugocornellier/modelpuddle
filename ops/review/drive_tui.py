#!/usr/bin/env python3
"""Drive the real puddle TUI inside a terminal emulator (pyte) and print what a player sees.

Usage: python3 drive_tui.py <puddle-binary> <challenges-dir> [cols] [rows]
Needs pyte:  python3 -m venv /tmp/tuivenv && /tmp/tuivenv/bin/pip install pyte
Checks: every frame fits the window, nothing is overprinted, input typed while the model is
working is not lost, and /done reaches the results screen.
"""
import os, pty, sys, time, select, fcntl, termios, struct, pyte
BIN, CH = sys.argv[1], sys.argv[2]
COLS = int(sys.argv[3]) if len(sys.argv) > 3 else 100
ROWS = int(sys.argv[4]) if len(sys.argv) > 4 else 30
class Screen(pyte.Screen):
    """pyte 0.8.2 ignores CSI S/T (scroll up/down), which the TUI renderer uses inside scroll
    regions. Without them, partial redraws look garbled here but are fine in real terminals."""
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
env = dict(os.environ, PUDDLE_HOME=os.environ.get("PUDDLE_HOME", "/tmp/tuilive"), TERM="xterm-256color")
pid, fd = pty.fork()
if pid == 0:
    os.execvpe(BIN, [BIN, "--challenges", CH], env)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))
def pump(sec):
    end = time.time() + sec
    while time.time() < end:
        r, _, _ = select.select([fd], [], [], 0.1)
        if r:
            try: stream.feed(os.read(fd, 65536))
            except OSError: return
def snap(label):
    print(f"\n===== {label} =====")
    for line in screen.display: print(line.rstrip())
def send(b): os.write(fd, b)
def typ(s):
    for ch in s: send(ch.encode()); time.sleep(0.01)
def wait_for(text, timeout):
    end = time.time() + timeout
    while time.time() < end:
        pump(0.5)
        if any(text in l for l in screen.display): return True
    return False
pump(3); snap("1. launch (home)")
send(b"\r"); pump(2); snap("2. enter -> challenge page")
send(b"\r"); pump(4); snap("3. enter -> play screen (empty)")
typ("The settings page keeps re-requesting the profile. Please fix it and run the tests.")
pump(1); send(b"\r"); pump(6); snap("4. model working (mid-stream)")
typ("/done"); pump(1); snap("5. typed /done WHILE the model is working (must still be visible)")
send(b"\r")
ok = wait_for("PASSED", 240) or wait_for("FAILED", 5)
pump(2); snap(f"6. results (reached: {ok})")
send(b"q"); pump(2)
try: os.kill(pid, 9)
except OSError: pass
