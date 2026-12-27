# Brief P2-06a2: keep the token out of the process list

Review of the account package: approved (tests pass; 127.0.0.1-only listener; constant-time
state check; clean wiring README). One fix.

`keychain.go:32` passes the token as a command-line argument (`security add-generic-password ...
-w <token>`). While that command runs, any local process can read the token from the process
list. Your own comment on line 31 notes it.

Fix: pipe the command into `security`'s interactive mode on stdin, so the secret never appears
in argv. The reviewer verified this works on this machine with a dummy entry:

    printf 'add-generic-password -U -s modelpuddle-selftest -a https://example.invalid -w pud_dummyTESTvalue123\n' | /usr/bin/security -i
    /usr/bin/security find-generic-password -s modelpuddle-selftest -a https://example.invalid -w   -> pud_dummyTESTvalue123

Requirements: write `add-generic-password -U -s modelpuddle -a <server> -w <token>` to the stdin
of `/usr/bin/security -i`; before doing so, reject any server or token containing whitespace,
quotes, backslashes or control characters (so nothing can break out of the command line); never
include the token in errors or logs. Add a test proving the token is not in the command's
arguments (inject the command runner) and that unsafe values are rejected. Same sandbox, only
this directory. Report: the diff and the test output.
