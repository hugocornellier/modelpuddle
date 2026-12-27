# webdev-005 ticket-to-test trace

The ticket (`description.md`) has two paragraphs and twelve sentences. Each is quoted below by
number, then every grade test is mapped to the sentence it enforces. Tests marked
`[regression]` check behaviour the buggy editor already has; they pass on the untouched repo
(verify.sh checks this).

| # | Ticket sentence |
|---|---|
| S1 | In my notes editor, Undo and Redo sometimes put the cursor far from the text they just changed. |
| S2 | Example: the note's first line is "Call the plumber" and its second line "Buy milk". |
| S3 | I put the cursor right after "plumber" (offset 16, counting characters from the start of the note), type " today" and press Ctrl+Z: the text goes back and the cursor is at 16, fine. |
| S4 | Then I click at the very start of the note, press Ctrl+Shift+Z, and press Ctrl+Z again: the text is right, but the cursor stays at 0 instead of 16. |
| S5 | Redo has the same problem after a click. |
| S6 | Here Redo should put the cursor at 22, right after " today", and the second Ctrl+Z back at 16. |
| S7 | What I expect: the first Undo of an edit puts the cursors back where they were just before that edit. |
| S8 | Each later Redo or Undo of the same edit starts from where the previous one left the cursors and moves them with the text it changes: a cursor exactly where text is put back ends up after that text, a cursor inside or at either end of removed text ends up where that text was, and any other cursor shifts with the text around it. |
| S9 | Where I clicked or moved in between must not matter. |
| S10 | Every cursor, and each end of a selection, follows this on its own. |
| S11 | If I select a word and type over it, Undo should select the old word again and Redo the word I typed. |
| S12 | Typing several characters in a row should still undo in one step, as now, and typing after a click or a pause still starts a new step. |

(S1, S4 and S5 describe the symptom; S2, S3 and S6 give the worked example; S7 to S12 are the
requirements.)

Offsets in the tests count UTF-16 code units from the start of the note; every test text is
ASCII, so they are the character counts the ticket speaks of. Keys go through the editor's own
keymap (`press`): "Mod-z" is Ctrl+Z, "Mod-Shift-z" is Ctrl+Shift+Z, "Mod-d" selects the word
at the cursor, "Mod-Alt-ArrowDown" adds a cursor on the next line. Every key press advances the
fake clock by 100 ms, inside the 750 ms typing window, so a run of keys of one kind is one step.

## Grade tests

| File | Test | Sentence | What it checks |
|---|---|---|---|
| basics.test.ts | `[regression] undoes a run of typing as one step and redoes it` | S12 "should still undo in one step, as now", S7 | Types " and eggs" after "Buy milk"; one Ctrl+Z removes all of it with the caret back at 8; Ctrl+Shift+Z brings it back. Same as the public test. Existing behaviour. |
| undo-redo-undo.test.ts | `puts the cursor back at the removed text when undoing again after a redo` | S2, S3, S4, S6 "and the second Ctrl+Z back at 16" | The ticket's exact sequence: caret 16, type " today", Ctrl+Z (caret 16), click 0, Ctrl+Shift+Z, Ctrl+Z; caret 16. The buggy editor gives 0. Same as the public test. |
| redo-after-click.test.ts | `puts the cursor after the text a redo brings back, wherever I clicked before` | S5, S6 "Redo should put the cursor at 22", S9 | Type " today" at 16, click 0, Ctrl+Z (16), Ctrl+Shift+Z (22), Ctrl+Z (16), click 25 (in "Buy milk"), Ctrl+Shift+Z (22). The buggy editor gives 0 and 25 after the redos. |
| repeated-cycles.test.ts | `[regression] keeps the cursor at the edit through several undo and redo cycles` | S6, S7, S8 "each later Redo or Undo of the same edit" | Three Ctrl+Z / Ctrl+Shift+Z cycles of the ticket's edit with no clicks: 16 after every undo, 22 after every redo. The buggy editor passes this by luck (the cursor it keeps is the one the previous step left), so it is a regression test; a fix that moves the cursor the wrong way fails it. |
| several-cursors.test.ts | `puts every cursor back at its own edit after undo and redo` | S10 "every cursor ... follows this on its own", S7, S8 "a cursor exactly where text is put back ends up after that text", S9 | Three carets at the ends of "milk", "eggs", "bread" type " x2"; with a click at 0 before each key: Ctrl+Z gives [4, 9, 15], Ctrl+Shift+Z [7, 15, 24], Ctrl+Z [4, 9, 15]. |
| indent-before-cursor.test.ts | `moves the cursor along with text that undo and redo change before it` | S8 "any other cursor shifts with the text around it", S7, S9 | Tab indents "Buy milk" (two spaces at line start 10) with the caret at 14; clicks at 0 between keys; Ctrl+Z 14, Ctrl+Shift+Z 16, Ctrl+Z 14. A cursor put at the end of the changed text (12) fails. |
| delete-after-cursor.test.ts | `puts the cursor after text that comes back exactly where the cursor is` | S7, S8 "a cursor ... at either end of removed text ends up where that text was", "a cursor exactly where text is put back ends up after that text", S9 | Six forward Deletes at 16 remove " today"; clicks at 0 between keys; first Ctrl+Z 16 (where the caret was just before the edit, S7), Ctrl+Shift+Z 16, second Ctrl+Z 22 (S8). |
| backspace-before-cursor.test.ts | `brings the cursor back to the right place after undoing and redoing a backspace run` | S7, S8 "at either end of removed text ends up where that text was", "exactly where text is put back ends up after that text", S9 | Six Backspaces from 22 remove " today"; clicks at 0 between keys; Ctrl+Z 22, Ctrl+Shift+Z 16, Ctrl+Z 22. |
| typed-over-selection.test.ts | `selects the old word on undo and the typed word on redo after typing over a selection` | S11, S9 | "plumber" (9 to 16) selected with Mod-d and typed over with "doctor"; clicks at 0 between keys; Ctrl+Z selects 9 to 16, Ctrl+Shift+Z 9 to 15, Ctrl+Z 9 to 16, compared as [from, to] so the direction of the selection is not checked. |
| selection-at-indent.test.ts | `keeps a selection that starts where an indent comes back after the indent on redo` | S10 "each end of a selection, follows this on its own", S8 "a cursor exactly where text is put back ends up after that text", "any other cursor shifts", S7, S9 | Shift+Home from 14 selects back to the line start (anchor 14, head 10); Tab indents the line; clicks at 0 between keys; Ctrl+Z gives [14, 10], Ctrl+Shift+Z [16, 12] (the indent stays outside the selection, as the Tab itself left it), Ctrl+Z [14, 10]. |
| touching-selections.test.ts | `[regression] types over two selections that touch and undoes it in one step` | S12 "typing ... should still undo in one step, as now", S7, S10 | In "ab\ncd", Mod-Alt-ArrowDown then Shift-ArrowRight three times selects 0 to 3 and 3 to 5. Typing "xy" over both leaves text starting with "x" and no caret at 0 (the exact text is not checked: it depends on how the two carets merge); one Ctrl+Z gives back "ab\ncd" with the same two selections. Existing behaviour, kept so a change to how typing places carets inside a merged change is caught. |
| grouping.test.ts | `[regression] undoes consecutive typing as one step, and typing after a click or a pause as a new one` | S12, S7 | " list" typed at 8, click 0, "My " typed, a 5-second pause, "big " typed; three Ctrl+Z give "My Shopping list" (caret 3), "Shopping list" (caret 0), "Shopping" (caret 8), then nothing left to undo. Existing behaviour. |
| random-history.test.ts | `keeps text and cursor right over random typing, deleting, undo and redo` | S7, S8, S9 | 40 seeded sequences of 80 operations on a 30-character note of letters and line breaks: a click then a typed run of 1 to 4 letters, or 1 to 3 Deletes, or 1 to 3 Backspaces (each its own step); or Ctrl+Z / Ctrl+Shift+Z, half the time after a click somewhere random. A small model in the test keeps its own undo and redo lists of (change, caret), moves the caret by S8's three rules, and after every Ctrl+Z and Ctrl+Shift+Z compares the text, the caret, and whether more undo and redo is available (existing behaviour, which a fix must not break). |

## Public tests

| File | Test | Sentence |
|---|---|---|
| basics.test.ts | `[regression] undoes a run of typing as one step and redoes it` | S12, S7 |
| undo-redo-undo.test.ts | `puts the cursor back at the removed text when undoing again after a redo` | S2, S3, S4, S6 |

The public ticket test deliberately does not assert the caret right after the redo, so fixes
that get the undo after a redo right by accident (for example by showing, on redo, the cursors
recorded after the edit) still pass it and are caught by the grade tests.

## Behaviour the tests do not check

- Which cursor is the main one, goal columns for up and down, events sent to listeners, the
  `Note` wrapper, history depth and the `Timeline` API: only `session.text`,
  `session.cursors` (anchor and head, or from and to, of each cursor), `canUndo` and
  `canRedo` are read.
- Every test goes through `EditSession` and `press`, so a fix anywhere in `src/` (the history,
  the session, the cursor or splice code) passes.
- Selections are checked for a word typed over (S11), a Shift+Home selection before a Tab, and
  two touching selections typed over (existing behaviour only); no test checks Redo of edits
  made with several selections at once.
