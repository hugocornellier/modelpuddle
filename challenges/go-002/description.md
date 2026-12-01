Timed-out jobs retry forever, and stalled workers still get through.

We run jobqd with a few workers. When a worker stalls and its lease runs
out, three things go wrong.

1. The job goes straight back in line and nothing ever gives up on it. A job
with max_attempts 3 whose worker kept stalling ran 40 times, back to back.
A timed-out attempt should count like a failed one: the job waits the same
backoff a failed attempt gets before it can be claimed again, and once it
has used max_attempts (timeouts and failures together) it is dead with
last_error "lease expired".

2. The stalled worker is never told it lost the job. When it wakes up, its
heartbeat, complete and fail are all still accepted. We have seen a job
complete twice, with the second result replacing the first, and a job run
on two workers at once after the old worker reported a failure. Once a
lease has timed out, every report that quotes it must be refused with
ErrLeaseLost (409 over HTTP) and leave the job as it was, whether or not
another worker has claimed the job since. The new worker's reports must
work as normal.

3. After we restarted jobqd, a worker that had been running j1 since before
the restart finished it, and jobqd marked a different job, j3, done with
j1's result. j1 stayed running. A restart must not disturb workers: leases
from before it keep working, and no lease may be mixed up with another one.
A report only ever changes the job it names; a report that quotes another
job's lease is refused with ErrLeaseLost.

After a restart jobqd rebuilds every job from its journal, and each job must
come back exactly as it was before the restart, timed-out leases still
refused.
