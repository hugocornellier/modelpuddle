# Brief P3-06: the first real submission failed with server_error (systemd RestrictSUIDSGID)

The owner solved abc-001 locally and pressed `s`. The server answered HTTP 500 `server_error`,
logged nothing, and `/var/lib/modelpuddle/runs` was never created. The owner is waiting.

## Root cause (reproduced on the droplet)

Both units set `RestrictSUIDSGID=true`. The code asks for the setgid bit explicitly:
`runs.go:243` `os.MkdirAll(root, os.ModeSetgid|0770)`, `runs.go:253`
`os.Chmod(tmp, os.ModeSetgid|0770)`, `publish.go:175` (`copyRelease`, which the grader service also
runs through `copyInputs` for every job), `publish.go:262` and `publish.go:270`. Under that unit
setting, mkdir/chmod with S_ISGID fail with EPERM. Probe as `modelpuddle` in a transient unit
(Python `os.mkdir(path, 0o2770)`, the same syscall Go makes):

```
RestrictSUIDSGID=true  -> mkdir with setgid: Operation not permitted
   plain mkdir: OK
RestrictSUIDSGID=false -> mkdir with setgid: OK
```

`grader-selftest.sh` never saw this because it runs the binary through `sudo -u`, outside the
units' sandboxes. The grader service would have failed the same way on its first queued job.

## Required

1. **Never request special mode bits.** Remove `os.ModeSetgid` from every `Mkdir`, `MkdirAll` and
   `Chmod` in server code. The data dir is provisioned `2770` (setgid, group `modelpuddle`), so
   the kernel gives new subdirectories the setgid bit and the group by inheritance. Where a
   directory is made with `os.MkdirTemp` (always 0700) and then chmod'ed for group access, create
   it instead with `os.Mkdir(<parent>/<prefix><random>, 0770)` (retry on EEXIST), so it keeps the
   inherited bit: a chmod without S_ISGID clears it, and a chmod with it is blocked.
2. At startup, every role checks that the data dir exists, is a directory, and has the setgid
   bit; if not, exit with a clear message saying it must be provisioned `2770` (do not try to
   create or fix it).
3. A test that fails if any non-test Go file in `server/` uses `os.ModeSetgid`, `os.ModeSetuid`
   or `os.ModeSticky`, with a comment explaining `RestrictSUIDSGID`.
4. Log the underlying error to the journal for every 500 in the submission handler and for every
   grading error (never tokens, secrets or hidden test content). Responses to clients stay the same.
5. **Make `grader-selftest.sh` exercise the real sandboxes.** Run each step through `systemd-run
   --wait --pipe --quiet --collect` with the properties of the unit it belongs to, parsed from the
   INSTALLED unit file: every `Key=Value` line of its `[Service]` section except `Type`,
   `ExecStart`, `Restart` and `RestartSec` becomes `-p Key=Value`. The WAL write step runs under
   `modelpuddle.service`; WAL verify, publish and selftest run under `modelpuddle-grader.service`.
   Add a website-side step, `admin storage-probe`, that stores a probe run through the SAME
   function `POST /api/runs` uses (refactor the storage part of the handler into a function
   both call), checks the stored files, then removes what it stored; run it under
   `modelpuddle.service`. POSIX sh and stock Ubuntu 24.04 tools only.
6. Tests for 1, 2 and 4, and for the storage refactor (the handler still stores a run exactly as
   before; the probe cleans up after itself).

## Rules

No commits, never touch the server, no new dependencies. Clean-environment evidence:
`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`
`go vet ./...` and `go test ./...`. `sh -n` for the script.

## Report

Changes per file; test output; confirm that `deploy.sh` then `grader-selftest.sh
/var/lib/modelpuddle/import/abc-001` are still the only droplet steps.
