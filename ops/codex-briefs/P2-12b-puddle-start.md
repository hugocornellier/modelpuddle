# Brief P2-12b: `puddle start`

Owner (2026-09-23): players "install puddle, puddle login, puddle start and then select a challenge", and "make
'puddle' equivalent to 'puddle start'". Add `puddle start` (same flags as plain `puddle`: `--server`, and the
development-only `--challenges`), behaving exactly like plain `puddle`. Usage text and README list `puddle start` first as
the way to play and say plain `puddle` does the same. Tests: both forms reach the same code path with the same flags;
unknown flags after `start` are refused like today. Same rules as P2-12; clean-environment `go vet ./...` and
`go test -count=1 ./...`; report changes per file.
