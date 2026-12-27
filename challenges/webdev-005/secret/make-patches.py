"""Generates every webdev-005 patch fixture from the snippets below.

Run with `python3 -I secret/make-patches.py`; it rewrites secret/*.patch from repo/src.
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile

CHALLENGE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TIMELINE = "src/history/timeline.ts"
SESSION = "src/session/session.ts"

# --- timeline.ts: the step filed on the opposite list -----------------------

PUSH_OLD = """    target.push({
      splice: again,
      cursors,
      kind: step.kind,
      time: step.time,
    });
"""


def push_with(cursors: str) -> str:
    return PUSH_OLD.replace("      cursors,\n", f"      cursors: {cursors},\n")


PUSH_FIX = push_with("step.cursors.carry(again, 1)")
PUSH_FORWARD = push_with("step.cursors.carry(step.splice, 1)")
PUSH_LEAN_BACK = push_with("step.cursors.carry(again, -1)")
PUSH_UNCARRIED = push_with("step.cursors")
PUSH_MAIN_ONLY = push_with("step.cursors.onlyMain().carry(again, 1)")
PUSH_CHANGE_END = """    const changed = again.regions();
    target.push({
      splice: again,
      cursors: CursorSet.single(changed[changed.length - 1].newTo),
      kind: step.kind,
      time: step.time,
    });
"""

IMPORT_OLD = 'import type { CursorSet } from "../cursor/cursor";\n'
IMPORT_CURSOR_SET = 'import { CursorSet } from "../cursor/cursor";\n'
IMPORT_CURSOR = 'import { Cursor, type CursorSet } from "../cursor/cursor";\n'

# alt: carry with a helper of its own over the changed regions
PUSH_OWN_HELPER = push_with("carryOver(step.cursors, again)")
OWN_HELPER_FN = '''
function carryOver(cursors: CursorSet, splice: Splice): CursorSet {
  const regions = splice.regions();
  const move = (offset: number): number => {
    let shift = 0;
    for (const region of regions) {
      if (offset < region.from || (offset === region.from && region.to > region.from)) {
        break;
      }
      if (offset < region.to) {
        return region.newTo;
      }
      shift = region.newTo - region.to;
    }
    return offset + shift;
  };
  return cursors.map((cursor) => new Cursor(move(cursor.anchor), move(cursor.head)));
}
'''
TIMELINE_TAIL_OLD = """    return { text: restored, cursors: step.cursors.clamp(restored.length), splice: step.splice };
  }
}
"""

# alt: file the cursors as they are and carry them when the step is taken
STEP_FIELDS_OLD = """  readonly kind: EditKind;
  /** Clock time of the last edit in the step, in milliseconds. */
  readonly time: number;
}

/** A recorded edit, as the session reports it. */
"""
STEP_FIELDS_CARRIED = """  readonly kind: EditKind;
  /** Clock time of the last edit in the step, in milliseconds. */
  readonly time: number;
  /** True when `cursors` are in the text before the step and move with it. */
  readonly carried?: boolean;
}

/** A recorded edit, as the session reports it. */
"""
TAKE_OLD = """    const restored = step.splice.applyTo(text);
    const again = step.splice.reverse(text);
    target.push({
      splice: again,
      cursors,
      kind: step.kind,
      time: step.time,
    });
    this.joinable = false;
    return { text: restored, cursors: step.cursors.clamp(restored.length), splice: step.splice };
"""
TAKE_CARRIED = """    const restored = step.splice.applyTo(text);
    const shown = step.carried === true ? step.cursors.carry(step.splice, 1) : step.cursors;
    target.push({
      splice: step.splice.reverse(text),
      cursors: shown,
      kind: step.kind,
      time: step.time,
      carried: true,
    });
    this.joinable = false;
    return { text: restored, cursors: shown.clamp(restored.length), splice: step.splice };
"""

# alt: the session corrects the newest opposite step after each undo and redo
CLEAR_OLD = """  /** Forgets every step, for example after the note is reloaded. */
"""
SET_NEWEST = """  /** Replaces the cursors of the newest step on the undo or redo list. */
  setNewestCursors(list: "undo" | "redo", cursors: CursorSet): void {
    const steps = list === "undo" ? this.undoSteps : this.redoSteps;
    const last = steps[steps.length - 1];
    if (last !== undefined) {
      steps[steps.length - 1] = { ...last, cursors };
    }
  }

""" + CLEAR_OLD


def session_pop(name: str, other: str) -> tuple[str, str]:
    old = f"""  {name}(): boolean {{
    const restored = this.timeline.{name}(this.textBuffer, this.cursorSet);
    if (restored === null) {{
      return false;
    }}
    this.textBuffer = restored.text;
    this.cursorSet = restored.cursors;
"""
    new = f"""  {name}(): boolean {{
    const before = this.textBuffer;
    const restored = this.timeline.{name}(this.textBuffer, this.cursorSet);
    if (restored === null) {{
      return false;
    }}
    this.textBuffer = restored.text;
    this.cursorSet = restored.cursors;
    this.timeline.setNewestCursors("{other}", restored.cursors.carry(restored.splice.reverse(before), 1));
"""
    return old, new


UNDO_OLD, UNDO_SESSION = session_pop("undo", "redo")
REDO_OLD, REDO_SESSION = session_pop("redo", "undo")

# invalid: remember the cursors right after each edit and show those on redo
STEP_FIELDS_AFTER = """  readonly kind: EditKind;
  /** Clock time of the last edit in the step, in milliseconds. */
  readonly time: number;
  /** The cursors just after the edit, shown again when it is redone. */
  readonly after?: CursorSet;
}

/** A recorded edit, as the session reports it. */
"""
RECORD_FIELDS_OLD = """  /** The cursors just before the edit. */
  readonly cursorsBefore: CursorSet;
"""
RECORD_FIELDS_AFTER = RECORD_FIELDS_OLD + """  readonly cursorsAfter?: CursorSet;
"""
JOIN_OLD = """        kind: last.kind,
        time: edit.time,
      };
"""
JOIN_AFTER = """        kind: last.kind,
        time: edit.time,
        after: edit.cursorsAfter,
      };
"""
PUSH_RECORD_OLD = "      this.undoSteps.push({ splice: back, cursors: edit.cursorsBefore, kind: edit.kind, time: edit.time });\n"
PUSH_RECORD_AFTER = (
    "      this.undoSteps.push({\n"
    "        splice: back,\n"
    "        cursors: edit.cursorsBefore,\n"
    "        kind: edit.kind,\n"
    "        time: edit.time,\n"
    "        after: edit.cursorsAfter,\n"
    "      });\n"
)
PUSH_AFTER = """    target.push({
      splice: again,
      cursors: step.after ?? cursors,
      kind: step.kind,
      time: step.time,
      after: step.cursors,
    });
"""
SESSION_RECORD_OLD = """        cursorsBefore,
        kind: request.kind ?? "other",
"""
SESSION_RECORD_AFTER = """        cursorsBefore,
        cursorsAfter: this.cursorSet,
        kind: request.kind ?? "other",
"""

FIX = [(TIMELINE, PUSH_OLD, PUSH_FIX)]

PATCHES = {
    "secret/solution.patch": FIX,
    "secret/alt-fixes/carry-when-taken.patch": [
        (TIMELINE, STEP_FIELDS_OLD, STEP_FIELDS_CARRIED),
        (TIMELINE, TAKE_OLD, TAKE_CARRIED),
    ],
    "secret/alt-fixes/own-carry-helper.patch": [
        (TIMELINE, IMPORT_OLD, IMPORT_CURSOR),
        (TIMELINE, PUSH_OLD, PUSH_OWN_HELPER),
        (TIMELINE, TIMELINE_TAIL_OLD, TIMELINE_TAIL_OLD + OWN_HELPER_FN),
    ],
    "secret/alt-fixes/session-sets-cursors.patch": [
        (TIMELINE, CLEAR_OLD, SET_NEWEST),
        (SESSION, UNDO_OLD, UNDO_SESSION),
        (SESSION, REDO_OLD, REDO_SESSION),
    ],
    "secret/invalid-fixes/forward-splice.patch": [(TIMELINE, PUSH_OLD, PUSH_FORWARD)],
    "secret/invalid-fixes/lean-back.patch": [(TIMELINE, PUSH_OLD, PUSH_LEAN_BACK)],
    "secret/invalid-fixes/saved-cursors-uncarried.patch": [(TIMELINE, PUSH_OLD, PUSH_UNCARRIED)],
    "secret/invalid-fixes/main-cursor-only.patch": [(TIMELINE, PUSH_OLD, PUSH_MAIN_ONLY)],
    "secret/invalid-fixes/end-of-change.patch": [
        (TIMELINE, IMPORT_OLD, IMPORT_CURSOR_SET),
        (TIMELINE, PUSH_OLD, PUSH_CHANGE_END),
    ],
    "secret/invalid-fixes/cursors-after-edit.patch": [
        (TIMELINE, STEP_FIELDS_OLD, STEP_FIELDS_AFTER),
        (TIMELINE, RECORD_FIELDS_OLD, RECORD_FIELDS_AFTER),
        (TIMELINE, JOIN_OLD, JOIN_AFTER),
        (TIMELINE, PUSH_RECORD_OLD, PUSH_RECORD_AFTER),
        (TIMELINE, PUSH_OLD, PUSH_AFTER),
        (SESSION, SESSION_RECORD_OLD, SESSION_RECORD_AFTER),
    ],
}


def build(out: str, edits) -> None:
    work = tempfile.mkdtemp()
    for side in ("a", "b"):
        shutil.copytree(os.path.join(CHALLENGE, "repo", "src"), os.path.join(work, side, "src"))
    for rel, old, new in edits:
        path = os.path.join(work, "b", rel)
        text = open(path).read()
        if text.count(old) != 1:
            sys.exit(f"{out}: snippet not found exactly once in {rel}:\n{old}")
        open(path, "w").write(text.replace(old, new))
    diff = subprocess.run(["diff", "-ruN", "a", "b"], cwd=work, capture_output=True, text=True).stdout
    diff = re.sub(r"^diff -ruN .*\n", "", diff, flags=re.M)
    diff = re.sub(r"^((?:---|\+\+\+) \S+)\t.*$", r"\1", diff, flags=re.M)
    if not diff:
        sys.exit(f"{out}: empty diff")
    target = os.path.join(CHALLENGE, out)
    os.makedirs(os.path.dirname(target), exist_ok=True)
    open(target, "w").write(diff)
    shutil.rmtree(work)
    print(f"{out}: {diff.count(chr(10))} lines")


for out, edits in PATCHES.items():
    build(out, edits)
