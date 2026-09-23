# Brief P3-17b: home page Get started shows the owner's three steps

Owner (2026-09-23): players install, `puddle login`, `puddle start`, then pick a challenge. The home page "Get started"
block becomes exactly: `curl -fsSL https://modelpuddle.com/install.sh | sh`, `puddle login`, `puddle start` (drop
`puddle submit --last --blind` from that block; the challenge page keeps its own play and submit lines). Update tests.
Same rules; clean-environment `go vet ./...` and `go test -count=1 ./...`; report changes per file.
