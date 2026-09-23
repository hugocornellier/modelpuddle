# Brief P2-06c2: finish P2-06c

The reviewer verified P2-06c live: script mode 9,636 tokens; streaming reply keeps its indent;
an interrupted run is refused by `puddle submit` and by the results screen with no upload (dev
DB unchanged); an honest run still submits (CLI and TUI `s`, exactly one upload, no resubmit).
Good. Four small items remain. Same rules as P2-06c (never touch `build/puddle`, no Ollama, no
commits, clean environment).

1. **Missed from item 3:** the TUI verdict still prints `1 turns`
   (`internal/tui/view.go:327`, `"Score: ... %s turns"`). Seen live at 80x24:
   `Score: 9,636 tokens (8,433 in / 1,203 out), 1 turns`. Use `1 turn`.
2. Same class: the plain-mode status line in `internal/agent/agent.go:96` prints `| 1 turns |`.
   Use the singular for 1. Script-mode token counts must not change (the reviewer will check).
3. For a run that cannot be submitted, the results screen still ends with
   `Hidden tests run when you submit.` Drop that line for such runs.
4. `resultsView` calls `trace.CheckSubmission` on every frame, which re-reads and parses the
   whole trace file (up to 5 MiB) on each redraw, including spinner ticks. View must stay pure
   and cheap: compute it once when the run finishes (when the results screen opens) and keep the
   result on the model. Keep `submitRun`'s own check before upload.

Tests for 1 to 3; for 4, a test that the results view does not touch the trace file after the
screen opens (for example, delete or rename the trace after opening and render again).

## Report

Changes per file and clean-environment `go vet ./...` and `go test ./...` output.
