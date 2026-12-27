# go-002 hidden test trace

Every hidden test in `secret/tests/grade/jobq_test.go`, each check in it,
and the ticket sentence (`description.md`) it enforces. Nothing is checked
that the ticket does not state. Behaviour the untouched code already gets
right (claim order, the failure backoff `10s*2<=5m` the rig configures,
heartbeats extending a lease by its timeout, journal replay of submit,
claim, heartbeat, complete and fail) is used as given, never re-specified.

Ticket sentences, numbered:

- T1 "A timed-out attempt should count like a failed one: the job waits the same backoff a failed attempt gets before it can be claimed again,"
- T2 "and once it has used max_attempts (timeouts and failures together) it is dead with last_error \"lease expired\"."
- T3 "Once a lease has timed out, every report that quotes it must be refused with ErrLeaseLost (409 over HTTP) and leave the job as it was, whether or not another worker has claimed the job since."
- T4 "The new worker's reports must work as normal."
- T5 "A restart must not disturb workers: leases from before it keep working, and no lease may be mixed up with another one." (the j1/j3 example above it is the symptom)
- T6 "A report only ever changes the job it names; a report that quotes another job's lease is refused with ErrLeaseLost."
- T7 "After a restart jobqd rebuilds every job from its journal, and each job must come back exactly as it was before the restart, timed-out leases still refused."

Rig: fake clock from 2026-03-02 09:00 UTC, journal in a bytes.Buffer,
every job `Timeout: 30s`. `timeOut(n)` advances 31s and reaps, expecting n
expired leases. `refused(id, task)` sends heartbeat, fail and complete
quoting the task's lease and checks all three return ErrLeaseLost and that
`Jobs()` is identical before and after (T3 "leave the job as it was", T6).
`restart()` opens a new broker from a copy of the journal bytes (T7). No
check falls on an exact lease or backoff instant: every wait is at least
1s short of or past the boundary, so `<` versus `<=` is never tested.

| Hidden test | Public | What it checks | Ticket |
| --- | --- | --- | --- |
| TestTimeoutBacksOffLikeFailure | no | after timeouts 1, 2 and 3 the job is not claimable 1s before the failure backoff (10s, 20s, 40s) and is claimable 1s after it; attempts count 1 to 4 | T1 |
| TestTimeoutsUseUpAttempts | no | max_attempts 3, three timeouts: dead after 3 attempts with last_error "lease expired"; an hour later it is never handed out again, a new job is | T2 |
| TestTimeoutsAndFailuresShareAttempts | no | max 2: a failure then a timeout is dead with "lease expired"; a timeout then a failure is dead with the failure's error | T1, T2 |
| TestTimedOutLeaseRefusedAfterReclaim | no | after a timeout and a re-claim by w2, the old lease's heartbeat, fail and complete are refused and change nothing; the job is not claimable by a third worker; w2's heartbeat and complete work and a reap 20s later leaves w2's lease alone; the result is w2's; the old lease is still refused once the job is done | T3, T4 |
| TestLateFailDoesNotRunJobTwice | no | the old worker's late fail after the re-claim is refused, and the job is not handed to a third worker 25s later; w2 completes with no last_error | T3, T4 |
| TestTimedOutLeaseRefusedBeforeReclaim | no | refused while the job is still pending in its backoff; the job stays pending; the next claim and complete work | T3, T4 |
| TestTimedOutLeaseRefusedWhenDead | no | max 1: the timeout kills the job, and the old lease is refused and changes nothing | T2, T3 |
| TestTimedOutLeaseIs409OverHTTP | no | POST heartbeat, complete and fail with the old token after a re-claim give 409; the job stays running on attempt 2 | T3 |
| TestOnlyTimedOutLeasesRefused | no | three leases, one heartbeated and one claimed later: one reap expires only the first; it is refused, the other two heartbeat and complete normally | T3, T4 |
| TestRestartKeepsLeasesApart | no | two leases from before a restart and two after: every heartbeat and complete lands on its own job with its own result; j3 stays running when j1 completes | T5 |
| TestTwoRestartsKeepLeasesApart | no | two claims before each of three restarts: completing each lease in turn finishes its own job and leaves every later one running | T5 |
| TestRestartKeepsRetriedLeasesApart | no | before a restart one job runs, one fails and is claimed again, one completes (4 leases, 3 jobs, 2 running); after it a new claim's lease is apart from both running ones and every complete lands on its own job | T5 |
| TestReportForOtherJobRefused | no | heartbeat, fail and complete naming j2 with j1's lease, and the reverse, are refused and change neither job; the right reports then work | T6, T4 |
| TestReportForOtherJobIs409OverHTTP | no | POST /jobs/j2/complete with j1's token gives 409 and both jobs stay running | T6 |
| TestRestartAfterTimeout | no | a timed-out job restarted: pending after 1 attempt, the old lease refused, the backoff the same (not claimable 5s in, claimable 11s in); after a second restart the old lease is still refused and the new one completes | T1, T7, T3 |
| TestRestartAfterTimeoutsKillJob | no | a job killed by two timeouts is identical (state, attempts, last_error "lease expired", history) after a restart and never handed out again | T2, T7 |

Public tests (`tests/public/jobq_test.go`), for reference: a run to
completion with a heartbeat, a failed attempt backing off and dying, a
restart with a running worker that completes before any new claim, and one
late complete after a timeout and re-claim (the only one the stub fails).

Not checked, because the ticket does not ask for it: Stats counters, the
HTTP shape of non-error answers, the worker runner, cancel, the journal's
text, token format, and what happens exactly at a deadline instant.
