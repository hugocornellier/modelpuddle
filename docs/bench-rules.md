# Bench rules

The standing rules for challenges, runs and the Score. Every one of them is a decision of the owner; the date
of the decision is given with each. When a rule changes, change this file in the same commit or the same day.
The running log with the evidence behind each decision is `bench-v2/PLAN.md` in the owner's local notes.

Last updated: 2026-12-31.

## 1. What "hard" means (2026-12-13, changed 2026-12-16)

A hard challenge is a true test of what the model can work out. Its failed runs must show how far the model
got: they pass different numbers of hidden tests, from model to model and from run to run. A challenge on which
every failed run lands on the same count (all at the untouched code's count, or all on one step) tells pass
from fail and nothing more, and does not belong in the Score.

A run that ends on the time limit is no longer a reason on its own to keep a challenge out (owner, 2026-12-16).
Until then such a run counted 0 and was read as measuring the budget, not the model. With partial credit
(section 6) it counts for the hidden tests its patch passes, like any other failed run. A run that ends on the
context window or on an engine error still measures the budget, not the model.

The same goes for the labels: "easy", "medium" and "hard" are only as good as the runs behind them. A challenge
labeled easy on which a mid-board model times out is mislabeled.

## 2. Size rule: short challenges (2026-12-13)

The readable repo is every file the model can read (usually `challenges/<id>/repo`).

- Hard cap: 54,000 bytes in all (15k tokens at 3.6 bytes per token).
- Aim: 36,000 to 43,000 bytes for ordinary challenges.
- New hard challenges: about 12,000 bytes. Small and difficult, not large and slow.
- No single file over 11,000 bytes.
- No lockfiles and no generated files in the readable repo.
- Check: `bash tools/size-check.sh <repo-dir>` on a clean checkout (exit 0 inside the limits, 1 over). Put the
  output in the challenge README.

The rule applies to every challenge in the Score, not only to new ones. Challenges built before the rule have to
be measured too (this was missed for webdev-003, webdev-004 and webdev-005, see section 7).

Measured 2026-12-15 (bytes, lockfiles left out, with the lockfile in brackets where there is one):

| Challenge | Readable repo | Inside the rule |
|---|---|---|
| webdev-001 | 4,289 (+ 76,640 package-lock.json) | source yes, lockfile no |
| flutter-002 | 18,990 (+ 5,384 pubspec.lock) | source yes, lockfile no |
| ruby-001 | 30,337 | yes |
| sql-002 | 32,006 | yes |
| webdev-005 | 40,938 (+ 76,648 package-lock.json) | source yes, lockfile no |
| webdev-004 | 42,512 (+ 76,652 package-lock.json) | source yes, lockfile no |
| python-002 | 51,098 | yes |
| rust-001 | 56,716 | no, 2,716 bytes over; kept, see below |
| webdev-003 | 75,473 (+ 76,646 package-lock.json) | no |
| decompile-003 | about 10,000 | yes |
| decompile-006 | 11,580 | yes |
| rust-005 | 10,908 (+ 148 Cargo.lock) | yes |

rust-001 stays as it is, 2.7 KB over (owner, 2026-12-15). It is judged on how the other models do on it in the
0.3.2-dev re-run: if they mostly end on time rather than on wrong fixes, it goes the way of the webdev three
(section 7). The one model measured so far solved it 3 of 3, in 14 to 20 minutes.

Open: the lockfiles (traces show models list them but do not open them). The owner decides whether they get
trimmed.

## 3. Run limits: bench harness 0.3.2-dev (2026-12-14), 0.3.3-dev (2026-12-16), 0.3.4-dev (2026-12-18), 0.3.5-dev (2026-12-19), 0.3.6-dev (2026-12-20), 0.3.7-dev (2026-12-26) and 0.3.8-dev (2026-12-30)

- Run: by difficulty, the 20/30/40 minute rule (owner's yes, 2026-12-20): very easy and easy challenges 1,200 s
  (20 minutes, strict; the owner's minimum), medium 1,800 s (30 minutes), hard and very hard 2,400 s (40
  minutes). Which challenge gets which limit is fixed in the harness's table (`run_timeout_overrides`) when that
  harness version lands: 0.3.6-dev gives ruby-001 (medium) 1,800 s and decompile-003, go-003, dart-002 and go-002
  (hard) 2,400 s, and every other challenge 1,200 s; 0.3.5-dev had only the four at 2,400 s. Difficulty labels can
  shift later with results, but the table changes only with a new harness version and the owner's yes. A new
  medium challenge sets `run_timeout_seconds: 1800` in its challenge.yaml, and a new hard or very hard one
  `run_timeout_seconds: 2400`, so it needs no table entry (decompile-006 and rust-005, both hard, from 2026-12-21). Repair round: 600 s. One request: no limit of its own from
  0.3.3-dev (owner, 2026-12-16); only the run limit and the repair round's end a run. 0.3.2-dev had 800 s a
  request, which cut a model that was still writing its reply (on 2026-12-15 it cut one with about 370 s of its
  20 minutes left). Other harnesses use one budget for the whole run. No idle or first-token limit replaces it:
  the engine sends nothing while a model writes a tool call, and a healthy reply was once silent for about 330 s.
  0.3.3-dev changed in place, since no run had used it yet.
- A tool call the engine cannot read does not end the run: the model is told its call was malformed and goes on.
  From 2026-12-16 (owner's yes) this also covers the form Ollama's Qwen3-Coder parser reports as a bare "EOF" (a
  tool call block with no XML element in it, for example a call written as JSON), which until then ended the run
  as an error that was not counted: 8 of nemotron-cascade-2:30b's 120 runs, always the same three or four cells,
  so it could not be ranked. A dropped connection still ends the run as an error. Changed in place on 0.3.3-dev,
  since no run had used it yet.
- A reply cut off inside a tool call (2026-12-31) does not end the run either. The model is told that the call was
  not run, why the reply was cut when the run's own numbers show it (the reply cap or a full window), and how to
  split the work into smaller edits. The cut reply's text stays in the trace but is not sent back to the model. The
  unreadable and cut calls of Ollama's NemoChonk, Glimmer (Muse), Inkling 2 and Qwen XML parsers are covered too;
  until then they ended the run as an error that was not counted. The engine reports no counts for such a reply, so
  the time the request took counts as inference time and no tokens are added. The system prompt, tools, limits and
  settings are the same. Installed on the benchmark's 0.3.6-dev and 0.3.8-dev builds on 2026-12-31 (owner's yes)
  without a new version name, so runs of those two versions made before that day do not have it.
- A reply the engine stops for repetition ends the run, and the run is graded like one that reaches the time limit
  (rule of January 2027). Ollama stops a reply when the model writes the same token more than 100 times in a row
  ("prediction aborted, token repeat limit reached"). The run ends there with the end reason `repeat_abort`: it is
  uploaded with its time up to that point, and the hidden tests grade the patch it had. It is solved when they all
  pass; otherwise it earns the same partial credit as a timed-out run with that patch. Like a timed-out run it gets no
  repair round. Until then it ended the run as an error that was not counted and was run again. Only this exact engine
  message is treated this way; every other engine error still ends the run as an error. Nothing else changes: prompt,
  tools, sampler, limits and engine are the same, and there is no retry inside the run.
- Context window: 65,536 tokens.
- 0.3.5-dev (2026-12-19): 0.3.4-dev's settings on v0.40.22 with two changes. (1) A run limit per challenge: a
  challenge may set `run_timeout_seconds` in its challenge.yaml to 1,200, 1,800 or 2,400 (any other value is
  refused; absent or 0 means the harness's own). The run limit is that value, else the harness's entry for the
  challenge (2,400 s for decompile-003, go-003, dart-002 and go-002), else 1,200 s. run.start reports the limit
  applied, and the server computes it the same way and refuses a run that reports another. Older harnesses
  ignore the field. The repair round keeps 600 s. (2) The harness's own window is 65,536 tokens (it was 16,384,
  which webdev-001 ran at, since it sets no `context_window`), with the token cap scaled to match
  (1,600,000), so a challenge with no `context_window` runs exactly as one with 65,536 did on 0.3.4-dev. Earlier
  runs keep the window they ran with, and the model page shows each run's.
- 0.3.6-dev (2026-12-20, owner's yes to the 20/30/40 minute rule): 0.3.5-dev's settings on v0.40.22 with one
  more entry in the run limit table, ruby-001 at 1,800 s (30 minutes), the one medium challenge on the board.
  Everything else (the 64K window, the token cap, the 2,400 s of the four hard challenges, the 1,200 s of the
  rest, the repair round's 600 s) is 0.3.5-dev's. A 0.3.5-dev run of ruby-001 keeps its 1,200 s, and the server
  checks each run against its own harness's table.
- 0.3.7-dev (2026-12-26, owner's yes): 0.3.6-dev's settings on v0.40.22 with one fix. A public test run now really
  ends at its 120 s limit. Until 0.3.6-dev, a process the tests had started and left running kept `run_tests`
  waiting until that process ended, past the 120 s and even past the run limit. Now the whole process group is
  killed at the limit, and a test script that ends by itself has 2 s for its output to close, then anything it left
  running is killed. Every setting, limit and prompt is 0.3.6-dev's.
- 0.3.8-dev (2026-12-30): 0.3.7-dev's settings on Ollama v0.40.26, for models v0.40.22 cannot load (first
  NemoChonk-Nano-95B-A7B, Mistral 5 Nano). Every setting, limit and prompt is 0.3.7-dev's. Runs on v0.40.22
  stay counted, so the board holds rows from both engines; each run page names its engine.
- Reply cap: 32,768 tokens (it was 8,192, which cut long thinkers off in the middle of a reply).
- Compaction: when the conversation reaches 90% of the window, its older part is replaced by the model's own
  summary, down to about 50%, at most 4 times per run. A run no longer just ends when the window fills.
  0.3.2-dev and 0.3.3-dev first drop the oldest tool output and ask for the summary only when that is not enough.
- Compaction from 0.3.4-dev (owner, 2026-12-18): the way Claude Code does it. At 80% of the window the model is
  first asked for a summary under fixed headings (task, code findings, changes made, test results, dead ends,
  current step, next steps); no tool output is dropped before it, unless the summary request itself would not fit
  (then the oldest tool output is dropped, one result at a time, just enough). If the summary fails (cut off,
  empty or refused), the oldest tool output is dropped as before. Then one message gives the current contents of
  the files the run edited (most recently edited first) and read (most recently read first), each in full as
  read_file shows it, and the output of the last test run (marked when files were edited after it), within 25% of
  the window and with the whole conversation within 65%; files that do not fit are named so the model can read
  them again, and the older reads of the files it holds are dropped. Why: in 322 runs on 0.3.2-dev and 0.3.3-dev,
  10 compactions (9 runs, one model) wrote a summary only 5 times, the summaries were written after the tool
  output was dropped so they could not say what the files held, and after 8 of the 10 the model read the same
  files again; 8 of the 9 runs then ended on the time limit. 0.3.3-dev runs stay counted; a 0.3.4-dev rerun of a
  seed replaces the older run of that seed.
- Sampler: the model's own defaults; seed = the seed number.
- Engine: Ollama only, the pinned version, one bench at a time on the machine. 0.3.2-dev runs on v0.40.21;
  0.3.3-dev is 0.3.2-dev's settings on v0.40.22, but with no request limit (owner, 2026-12-16). 0.3.4-dev is
  0.3.3-dev's settings on v0.40.22 with the new compaction (2026-12-18), and 0.3.5-dev is 0.3.4-dev's on v0.40.22
  with the run limits and window above (2026-12-19), and 0.3.6-dev is 0.3.5-dev's on v0.40.22 with ruby-001 at
  1,800 s (2026-12-20), and 0.3.7-dev is 0.3.6-dev's on v0.40.22 with the test time limit fixed (2026-12-26).
  0.3.8-dev is 0.3.7-dev's settings on v0.40.26 (2026-12-30). The server
  refuses a run whose engine is not its harness's.
- Quiet gate: each run waits up to 3 minutes for other programs to use under 2.0 cores for one full minute; a
  wait that runs out flags the run as busy. Until 2026-12-18 the wait was 10 minutes (owner, 2026-12-18: on a
  machine that stays busy the long wait cost ten minutes a run and the run was flagged anyway; gemma4:26b's
  last 20 runs that evening waited 1 minute at most).

A change to any of these is a new harness version and means re-running the board on it.

## 4. Runs per challenge (2026-12-14)

- Board: 3 seeds (1, 2, 3) per model per challenge.
- Only seeds 1, 2 and 3 count (owner, 2026-12-16): the boards, the Score and the stats leave out every run of
  seed 4 and up, on every harness (server setting `PUDDLE_BENCH_MAX_SEED=3`). Why: the two oldest counted
  harnesses ran 5 seeds and the newer ones run 3, so a model's re-run seeds 1 to 3 were mixed with its old
  seeds 4 and 5, and models were scored on different numbers of runs. Nothing is deleted: a seed 4 or 5 run
  keeps its page, which says it is not counted.
- Times count every seed (owner, 2026-12-16): solving still counts only seeds 1, 2 and 3, but a model's quiet
  solved runs of seed 4 and up also count for its speed (typical time, Fastest boards, speed part of Score),
  and only on a challenge where it solved at least one of seeds 1, 2 and 3. A failed or busy seed 4 or 5 run
  counts for nothing. Why: a re-run on a busy machine replaces the older quiet run of the same seed, which left
  models with no time on some challenges (often their slowest), and a quiet solved run is a fair time sample
  whatever its seed. Server setting `PUDDLE_BENCH_TIME_ALL_SEEDS=1`, off by default. To review once the quiet
  rerun pass has given every model quiet times for seeds 1 to 3 on one harness (the owner decides then).
- Pilots: 5 runs per model.
- Every model gets a compute value (TFLOP): add the official parameter count before benching it.
- Every model also gets its official release date with its source (the maker's announcement or its Hugging Face
  card or repo) before it is benched (owner, 2026-12-18).

## 5. Pilot gate: before a challenge may join the Score (2026-12-13, three models since 2026-12-14, changed 2026-12-16)

Run three models 5 times each on the pilot server: the fastest and leanest model on the board, a slow long
thinker near the top, and one mid-board model. The challenge passes only when all of these hold:

- for each of the three models, at most 1 of 5 first tries ends on context or on an engine error (until
  2026-12-16 this also counted runs that ended on the time limit; the owner dropped that part, see section 1);
- the fastest model's solved runs use at most about half the budget (half the context window at the peak, half
  the run limit);
- the failed runs land on different hidden-test counts: not all on one count, and not all on the untouched
  code's count.

A gate on the fastest model alone cannot see a budget problem: decompile-003 passed such a gate on 2026-12-14
and every other model then ran out of time or context on it.

Also: `verify.sh` passes 10 of 10 alone before a challenge is trusted. A trimmed or changed challenge needs a
fresh pilot home, because the resume key does not include the challenge content.

Passing the gate makes a challenge a candidate only. The owner picks what goes on the public board.

## 6. How the Score updates

- A challenge counts in the Score only once every ranked model has its 3 runs on it (2026-12-14, ruby-001).
  Until then its runs upload and show on the challenge page but stay out of the Score. Why: on 2026-12-15 one
  model was the only one with counted runs on three extra challenges and fell from 4th to 9th for about 12
  minutes.
  Exception (owner, 2026-12-25): decompile-006 and rust-005 joined while three ranked models still had to run them;
  those three keep their Score over the other challenges until their 3 runs are in.
- Within the counted challenges, scores update as runs arrive; there is no hold (2026-12-15). When a model has
  run the same seed of the same challenge on a newer harness, the newer run replaces the older one, seed by
  seed. Models not yet re-run keep their older scores.
- Settings on the server (2026-12-15): `PUDDLE_BENCH_MIN_HARNESS=0.3.1-dev` (strict),
  `PUDDLE_V2_MIN_HARNESS=0.3.1-dev`, no `PUDDLE_BENCH_MAX_HARNESS`, `PUDDLE_V2_EXTRA=rust-001`; from 2026-12-16 also
  `PUDDLE_BENCH_MAX_SEED=3` and `PUDDLE_BENCH_TIME_ALL_SEEDS=1`; from 2026-12-25
  `PUDDLE_V2_EXTRA=rust-001,go-002,go-003,dart-002,decompile-003,ruby-001,decompile-006,rust-005`.
- Partial credit for failed runs (owner, 2026-12-16): a solved run counts 1, or 0.75 when solved after the repair
  round, as before. A graded run that did not solve its task counts 0.5 x (h - b) / (t - b), and never below 0:
  h is the hidden tests its final patch passes, t the hidden total, and b the hidden tests the challenge's
  untouched code passes (its baseline, measured with the same grader by `admin measure-baselines`, or set by
  hand with `admin set-baseline`). It counts 0 when the challenge has no baseline for its current version,
  when the run's hidden total differs from the baseline's, or when it passes no more hidden tests than the
  untouched code. The run is still a failure everywhere else: solved counts, solve rates, times, compute,
  tokens and repair statistics do not change; only the Score's base (each challenge's mean credit per run) and
  its 95% range take the credit. A solve always beats a failed run. Why: a model that gets most of the way
  deserves more than one that gets nowhere; the run is still a failure. Server setting
  `PUDDLE_BENCH_PARTIAL_CREDIT=1`, off by default. Live from 2026-12-16 (owner's yes after a before and after
  preview: no place changed, two ranked Scores rose by 3 to 4 points).
- Live rows (owner, 2026-12-18): a model named in the server setting `PUDDLE_V2_RUNNING` whose benchmark is
  still running shows on the home page, `/leaderboard` and `/leaderboard/v2` while its runs come in, marked
  "live" instead of a place, with "in progress: N of M runs" under its name. Its Score is the usual Score over
  every v2 and extra challenge it has at least one counted run on (not 3), so it moves as runs arrive, and its
  row sits where that Score would put it. It takes no place: every placed model keeps its place and Score. Once
  all its runs are in it is placed as any other model. Why: the owner wants to watch a new model's Score during
  its three hour run, not only after the last upload.

## 7. What is in and out of the Score (2026-12-15)

In:
- Qualifying: dart-001, decompile-001, flutter-001, go-001, python-001, sql-001, webdev-001.
- v2: flutter-002, python-002, sql-002.
- Extra: rust-001, go-002, go-003, dart-002, decompile-003, ruby-001, decompile-006, rust-005.
  go-002, go-003 and dart-002 came back on 2026-12-16 (owner's yes after a before and after preview): they went
  out on 2026-12-14 because most runs ended on the time limit, which counted 0 and made them an unfair
  comparison. With partial credit (section 6) those runs count for the hidden tests they pass, so the runs
  already made are scored as they are, with no new runs. They were made on harness 0.3.1-dev (15 minute limit);
  new models run them on the current harness.
  decompile-003 came in on 2026-12-16 (owner's yes after a before and after preview): every ranked model has 3
  counted runs on it (on 0.3.2-dev, or on 0.3.1-dev for the one model not yet re-run), only the top two solve it
  at all (2 of 3 runs each), and the failed runs land on 3 to 10 of its 12 hidden tests, which is the spread
  section 1 asks for. It went out on 2026-12-14 for runs that ended on the time limit.
  ruby-001 came in on 2026-12-18 (owner's yes after a before and after preview): eleven of the twelve ranked
  models have 3 counted runs on it. Three solve it on every run, five on 2 of 3, one on 1 of 3 and three on
  none, and most failed runs are wrong fixes, not time endings. The twelfth model's runs on it were made at
  another reasoning effort level than the one its row is scored at, so it does not count for that model until
  its 3 runs at that level are in (queued the same day).
  decompile-006 and rust-005 came in on 2026-12-25 (owner's decision, the exception in section 6), which took a
  full set of counted runs from 48 to 54 per model (18 challenges, 3 seeds each). Their pilots are below.

Out, still published, runs kept:
- webdev-003, webdev-004, webdev-005 (2026-12-15): the one model that ran them (mid-board, 3 seeds each) ended
  8 of 9 runs on the time limit and handed in no wrong fix, so they failed section 1 and the gate of section 5
  as those stood then. webdev-003 is also over the size cap. Not run any more.

Built for the board (2026-12-21), in the Score since 2026-12-25: decompile-006 (hard, 40 minute limit). Its 40 minute pilot:
muse-glimmer-1.5:30b 3 of 3 (all after the repair round), qwen4:35b-a3b 2 of 3, gemma4:31b 0 of 3 (18, 21 and 23
of its 30 hidden tests, all at the limit), so not all three solve it 3 of 3 as they do decompile-003. It
joined the Extra list on 2026-12-25 (section 6).

Built for the board (2026-12-21), in the Score since 2026-12-25: rust-005 (hard, 40 minute limit). Built as very hard; its 40
minute pilot (2026-12-20 to 21, three seeds each): muse-glimmer-1.5:30b solved 2 of 2 graded runs on the first try
(33 and 40 minutes; its third run ended on an engine error and was not graded), qwen4:35b-a3b 1 of 3 (after the
repair round; the others 5 and 19 of its 28 hidden tests), gemma4:31b 0 of 3 (20, 17 and 13 of 28). One model
solves it, so the pilot did not confirm very hard, and the owner put it on the site as hard on 2026-12-21. It
joined the Extra list on 2026-12-25 (section 6).

Built, waiting for the pilot gate on 0.3.2-dev: decompile-005, python-006, go-006, dart-006.

## 8. Who decides

Only the owner decides: what goes on or off the public board, any change to the Score's settings, permanent
removal of a challenge (`admin remove-challenges`), and deleting or stripping stored runs. Taking a challenge out
of the Score keeps its runs and its page; permanent removal does not, and has not been approved for any
challenge.
