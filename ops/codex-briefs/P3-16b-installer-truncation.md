# Brief P3-16b: a truncated install download must do nothing

Review of P3-16: routes, allowlist, installer and publisher are right. One gap: with `curl ... | sh` the shell executes
the script while it is still downloading, so a dropped connection runs a partial script. Wrap the whole installer body in
a function (e.g. `main() { ... }`) and call it only on the last line (`main "$@"`), so a truncated download defines at
most part of a function and executes nothing. Add a test: every strict prefix of `install.sh` (cut at each line
boundary), run under `sh` against the fake server in a temp HOME, installs nothing, edits no profile and prints nothing
to stdout. Keep all existing tests passing. Same rules; clean-environment `go vet ./...` and `go test -count=1 ./...`;
report changes per file.
