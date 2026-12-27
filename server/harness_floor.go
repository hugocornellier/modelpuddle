package main

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The harness floor (PUDDLE_BENCH_MIN_HARNESS) is the oldest bench harness whose runs the
// boards, Score and the profile stats count. Unset, they count every harness, as before the
// setting. Older runs stay on their run pages, which say they are not counted.
//
// PUDDLE_BENCH_MIN_HARNESS_MODE picks how:
//   - strict (the default): only runs at the floor or newer count.
//   - switch: the switch-over while models are being rerun on the floor harness. A model's
//     runs on one challenge and prompt (a cell) count the newer harness once it has as many
//     graded runs as the older ones there, up to switchRuns (a sweep's --runs 3), and the
//     older runs until then. A cell never mixes the two, so it is never counted twice, and
//     it is never empty while a rerun is under way. A model first benched at the floor counts
//     at once. When every model has been rerun, switch and strict give the same boards.
var benchFloor, benchFloorMode string

const switchRuns = 3

// setBenchFloor checks and sets the harness floor; an empty version clears it.
func setBenchFloor(version, mode string) error {
	if mode == "" {
		mode = "strict"
	}
	if mode != "strict" && mode != "switch" {
		return fmt.Errorf("PUDDLE_BENCH_MIN_HARNESS_MODE must be strict or switch, not %q", mode)
	}
	if version != "" {
		if _, ok := benchHarnesses[version]; !ok {
			return fmt.Errorf("PUDDLE_BENCH_MIN_HARNESS %q is not a benchmark harness the server knows", version)
		}
	}
	benchFloor, benchFloorMode = version, mode
	return nil
}

// floorHarnesses lists, as SQL, the known bench harnesses at the floor or newer. The server
// takes bench runs from known harnesses only, and the versions are its own constants.
func floorHarnesses() string {
	var in []string
	for version := range benchHarnesses {
		if !versionLess(version, benchFloor) {
			in = append(in, "'"+version+"'")
		}
	}
	sort.Strings(in)
	return "(" + strings.Join(in, ",") + ")"
}

// The harness ceiling (PUDDLE_BENCH_MAX_HARNESS, unset by default) is the newest bench harness
// whose runs the boards count. It is for collecting a new harness's runs before the boards
// switch to it: the server takes and grades the newer runs, their run pages say they are held
// back, and nothing on the boards changes (a held-back run never replaces an older run of its
// seed). Switching is then one step: raise the floor to the new harness and unset the ceiling.
var benchCeiling string

// setBenchCeiling checks and sets the harness ceiling; an empty version clears it. It may not
// be below the floor or the v2 floor (setBenchFloor and setV2Floor first), or a board would
// count nothing.
func setBenchCeiling(version string) error {
	if version != "" {
		if _, ok := benchHarnesses[version]; !ok {
			return fmt.Errorf("PUDDLE_BENCH_MAX_HARNESS %q is not a benchmark harness the server knows", version)
		}
		if benchFloor != "" && versionLess(version, benchFloor) {
			return fmt.Errorf("PUDDLE_BENCH_MAX_HARNESS %s is below PUDDLE_BENCH_MIN_HARNESS %s", version, benchFloor)
		}
		if v2Floor != "" && versionLess(version, v2Floor) {
			return fmt.Errorf("PUDDLE_BENCH_MAX_HARNESS %s is below PUDDLE_V2_MIN_HARNESS %s", version, v2Floor)
		}
	}
	benchCeiling = version
	return nil
}

// ceilingCond is the SQL condition that alias is on the ceiling harness or older, or "" with
// no ceiling. The versions are the server's own constants.
func ceilingCond(alias string) string {
	if benchCeiling == "" {
		return ""
	}
	var in []string
	for version := range benchHarnesses {
		if !versionLess(benchCeiling, version) {
			in = append(in, "'"+version+"'")
		}
	}
	sort.Strings(in)
	return alias + ".harness_version IN (" + strings.Join(in, ",") + ")"
}

// The seed limit (PUDDLE_BENCH_MAX_SEED, unset by default) is the highest seed whose runs the
// boards, Score and the profile stats count: with 3, a model's seeds 1, 2 and 3 of a challenge
// count and its seeds 4 and up do not, on every harness. It keeps every model at the same
// number of runs per challenge once the benchmark runs fewer seeds than it used to. Runs of a
// higher seed are still taken and graded, and their run pages say they are not counted. Unset
// (0), every seed counts.
var benchMaxSeed int

// setBenchMaxSeed checks and sets the seed limit; an empty value clears it.
func setBenchMaxSeed(value string) error {
	if value == "" {
		benchMaxSeed = 0
		return nil
	}
	n, e := strconv.Atoi(value)
	if e != nil || n < 1 {
		return fmt.Errorf("PUDDLE_BENCH_MAX_SEED must be a whole number from 1 up, not %q", value)
	}
	benchMaxSeed = n
	return nil
}

// seedCond is the SQL condition that alias is a run of a seed the boards count, or "" with no
// seed limit.
func seedCond(alias string) string {
	if benchMaxSeed == 0 {
		return ""
	}
	return fmt.Sprintf("%s.seed<=%d", alias, benchMaxSeed)
}

// The time-all-seeds setting (PUDDLE_BENCH_TIME_ALL_SEEDS, off by default) lets the timing
// use the runs of seeds above the seed limit too: the quiet solved runs of seeds 4 and up
// (with a limit of 3) count for the typical time, the Fastest boards and speed ratings and the
// challenge cards' Fastest figure, while solving and every other stat still count only seeds up
// to the limit. Such a time counts only for a model with a counted solve (a seed within the
// limit) on that challenge, and a failed higher-seed run stays out of everything. It does
// nothing without a seed limit.
var benchTimeAllSeeds bool

// setBenchTimeAllSeeds checks and sets the time-all-seeds setting: empty is off, 1 is on.
func setBenchTimeAllSeeds(value string) error {
	switch value {
	case "":
		benchTimeAllSeeds = false
	case "1":
		benchTimeAllSeeds = true
	default:
		return fmt.Errorf("PUDDLE_BENCH_TIME_ALL_SEEDS must be empty or 1, not %q", value)
	}
	return nil
}

// timeAllSeeds is whether the timing counts the quiet solved runs of seeds above the limit.
func timeAllSeeds() bool {
	return benchTimeAllSeeds && benchMaxSeed > 0
}

// timedSeedCond is the SQL condition, over the runs r, that replaces seedCond("r") where a
// quiet solved time is read with timeAllSeeds on: a seed within the limit, or a higher seed's
// run that is passed, quiet and has a measured time (quietTime), of a model with a counted
// solve on the challenge: a passed run of the same model, reasoning effort level, challenge
// and prompt that harnessCounted counts (so a seed within the limit).
func timedSeedCond() string {
	guard := "EXISTS(SELECT 1 FROM runs seed_solve WHERE seed_solve.track='benchmark' AND seed_solve.status='passed' AND seed_solve.challenge_id=r.challenge_id AND seed_solve.model_name=r.model_name AND COALESCE(seed_solve.think_effort,'')=COALESCE(r.think_effort,'') AND seed_solve.preset_id=r.preset_id AND seed_solve.preset_sha256=r.preset_sha256" + harnessCounted("seed_solve") + ")"
	return fmt.Sprintf("(r.seed<=%[1]d OR (r.seed>%[1]d AND r.status='passed'%[2]s AND %[3]s))", benchMaxSeed, quietTime, guard)
}

// timedRuns is where, a condition over the runs r that holds harnessCounted("r"), for a query
// that reads a quiet solved time: with timeAllSeeds on, its seed limit is lifted for the quiet
// solved runs timedSeedCond keeps; otherwise where as it is. Every query that reads such a
// time from runs r also keeps only passed runs with quietTime, or (the model page and /bench)
// takes nothing but the time from a run above the limit (aboveSeedLimit).
func timedRuns(where string) string {
	if !timeAllSeeds() {
		return where
	}
	return strings.ReplaceAll(where, andCond(seedCond("r")), " AND "+timedSeedCond())
}

// aboveSeedLimit is whether a run of seed counts only for its time (timedRuns let it in).
func aboveSeedLimit(seed sql.NullInt64) bool {
	return timeAllSeeds() && seed.Valid && seed.Int64 > int64(benchMaxSeed)
}

// harnessCounted is the SQL condition (with a leading AND, or empty with no floor, no v2
// floor, no ceiling and no seed limit) for the bench runs alias the harness floors and ceiling
// and the seed limit let the boards count.
//
// With a floor set, one seed of a cell is counted once, on its newest harness: a graded run
// is left out when the same model ran the same seed of the same challenge and prompt again,
// graded, on a newer harness (newerSeedRun), at the same reasoning effort level (each level is
// a cell of its own, so a run at another level never replaces a default-level seed). A rerun on
// a new harness therefore replaces the
// old run seed by seed: never both, and never a hole while the rerun is under way. In switch
// mode the newest run is picked on each side of the floor, and the switch picks the side.
//
// The v2 floor (PUDDLE_V2_MIN_HARNESS) adds, for the v2 challenges outside the qualifying
// round, that only runs on it or newer count there.
func harnessCounted(alias string) string {
	var c string
	if benchFloor != "" {
		newer := alias + ".harness_version IN " + floorHarnesses()
		if benchFloorMode == "strict" {
			c = " AND " + newer
		} else {
			// A cell counts its newer runs (1) or its older ones (0), each side counted with
			// one run per seed.
			cell := fmt.Sprintf("(SELECT COALESCE(sum(q.harness_version IN %[2]s)>=max(1,min(%[3]d,sum(q.harness_version NOT IN %[2]s))),0) FROM runs q WHERE q.track='benchmark' AND q.status IN ('passed','failed') AND q.challenge_id=%[1]s.challenge_id AND q.model_name=%[1]s.model_name AND COALESCE(q.think_effort,'')=COALESCE(%[1]s.think_effort,'') AND q.preset_id=%[1]s.preset_id AND q.preset_sha256=%[1]s.preset_sha256 AND NOT %[4]s%[5]s)", alias, floorHarnesses(), switchRuns, newerSeedRun("q"), andCond(ceilingCond("q")))
			c = " AND (" + newer + ")=" + cell
		}
		c += " AND NOT " + newerSeedRun(alias)
	}
	if cond := v2FloorCond(alias); cond != "" {
		c += " AND " + cond
	}
	return c + andCond(ceilingCond(alias)) + andCond(seedCond(alias))
}

// andCond is cond with a leading AND, or "".
func andCond(cond string) string {
	if cond == "" {
		return ""
	}
	return " AND " + cond
}

// harnessRank is the SQL rank of the harness in column col among the bench harnesses the
// server knows, oldest 1, unknown 0. Version strings do not sort as text (0.2.10 after 0.2.9).
func harnessRank(col string) string {
	versions := make([]string, 0, len(benchHarnesses))
	for version := range benchHarnesses {
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool { return versionLess(versions[i], versions[j]) })
	var b strings.Builder
	b.WriteString("(CASE " + col)
	for i, version := range versions {
		fmt.Fprintf(&b, " WHEN '%s' THEN %d", version, i+1)
	}
	b.WriteString(" ELSE 0 END)")
	return b.String()
}

// newerSeedRun is the SQL condition that alias has a graded successor: a graded bench run of
// the same model, challenge, prompt (id and text) and seed on a newer harness, on the same
// side of the floor in switch mode.
func newerSeedRun(alias string) string {
	side := ""
	if benchFloorMode == "switch" {
		side = fmt.Sprintf(" AND (seed_rerun.harness_version IN %[2]s)=(%[1]s.harness_version IN %[2]s)", alias, floorHarnesses())
	}
	return fmt.Sprintf("EXISTS(SELECT 1 FROM runs seed_rerun WHERE %s)", sameSeedNewer("seed_rerun", alias)+side)
}

// sameSeedNewer is the SQL condition that the runs alias n is a graded bench run of the same
// model, reasoning effort level, challenge, prompt and seed as alias r, on a newer harness (at
// most the ceiling: a held-back run replaces nothing).
func sameSeedNewer(n, r string) string {
	return fmt.Sprintf("%[1]s.track='benchmark' AND %[1]s.status IN ('passed','failed') AND %[1]s.challenge_id=%[2]s.challenge_id AND %[1]s.model_name=%[2]s.model_name AND COALESCE(%[1]s.think_effort,'')=COALESCE(%[2]s.think_effort,'') AND %[1]s.preset_id=%[2]s.preset_id AND %[1]s.preset_sha256=%[2]s.preset_sha256 AND %[1]s.seed IS %[2]s.seed AND %[3]s>%[4]s", n, r, harnessRank(n+".harness_version"), harnessRank(r+".harness_version")) + andCond(ceilingCond(n))
}

// The v2 floor (PUDDLE_V2_MIN_HARNESS, unset by default) is the oldest bench harness whose runs
// count on the v2 challenges outside the qualifying round. The qualifying challenges keep the
// global floor. It is for after a rerun of the v2 challenges on a new harness: set to that
// harness, it drops the older runs there that newerSeedRun still counts for a model or seed
// not rerun yet (such a model is then in progress on v2 again).
var v2Floor string

// setV2Floor checks and sets the v2 floor; it needs the v2 rounds (setV2Rounds first).
func setV2Floor(version string) error {
	if version == "" {
		v2Floor = ""
		return nil
	}
	if _, ok := benchHarnesses[version]; !ok {
		return fmt.Errorf("PUDDLE_V2_MIN_HARNESS %q is not a benchmark harness the server knows", version)
	}
	if !v2On() {
		return fmt.Errorf("PUDDLE_V2_MIN_HARNESS needs PUDDLE_V2_QUALIFYING")
	}
	v2Floor = version
	return nil
}

// v2FloorCond is the SQL condition that alias is on a qualifying challenge or on the v2 floor
// harness or newer, or "" with no v2 floor. The challenge ids passed safeID and the versions
// are the server's own constants.
func v2FloorCond(alias string) string {
	if v2Floor == "" || !v2On() {
		return ""
	}
	var in []string
	for version := range benchHarnesses {
		if !versionLess(version, v2Floor) {
			in = append(in, "'"+version+"'")
		}
	}
	sort.Strings(in)
	return "(" + alias + ".challenge_id IN ('" + strings.Join(v2Config.Qualifying, "','") + "') OR " + alias + ".harness_version IN (" + strings.Join(in, ",") + "))"
}

// harnessNote says why the harness floors or the seed limit leave a graded bench run out of
// the boards, or "" when it counts.
func (a *app) harnessNote(id, harness string) (string, error) {
	if benchFloor == "" && v2Floor == "" && benchCeiling == "" && benchMaxSeed == 0 {
		return "", nil
	}
	var counted bool
	if e := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM runs r WHERE r.id=?"+harnessCounted("r")+")", id).Scan(&counted); e != nil || counted {
		return "", e
	}
	if benchMaxSeed > 0 {
		var seed sql.NullInt64
		if e := a.db.QueryRow("SELECT seed FROM runs WHERE id=?", id).Scan(&seed); e != nil {
			return "", e
		}
		if seed.Valid && seed.Int64 > int64(benchMaxSeed) {
			if timeAllSeeds() {
				// A quiet solved run whose model has a counted solve on the challenge: its time
				// counts (timedRuns).
				var timed bool
				if e := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM runs r WHERE r.id=?"+timedRuns(harnessCounted("r"))+")", id).Scan(&timed); e != nil {
					return "", e
				}
				if timed {
					return fmt.Sprintf("counts for speed only: seed %d; solving counts seeds up to %d of each challenge", seed.Int64, benchMaxSeed), nil
				}
			}
			return fmt.Sprintf("not counted: seed %d; the boards count seeds up to %d of each challenge", seed.Int64, benchMaxSeed), nil
		}
	}
	if benchCeiling != "" && versionLess(benchCeiling, harness) {
		return fmt.Sprintf("not counted yet: harness %s runs are held back until the boards switch to it; they count harness %s and older", harness, benchCeiling), nil
	}
	if benchFloor != "" && versionLess(harness, benchFloor) {
		return fmt.Sprintf("not counted: older harness (%s); the boards count harness %s and newer", harness, benchFloor), nil
	}
	if v2Floor != "" && versionLess(harness, v2Floor) {
		var passes bool // a qualifying challenge, which the v2 floor leaves alone
		if e := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM runs r WHERE r.id=? AND "+v2FloorCond("r")+")", id).Scan(&passes); e != nil {
			return "", e
		}
		if !passes {
			return fmt.Sprintf("not counted: older harness (%s); the v2 challenges count harness %s and newer", harness, v2Floor), nil
		}
	}
	if benchFloor != "" {
		// The newest counted run of the same seed on a newer harness, if any.
		var newest string
		e := a.db.QueryRow("SELECT n.harness_version FROM runs r JOIN runs n ON "+sameSeedNewer("n", "r")+harnessCounted("n")+" WHERE r.id=? ORDER BY "+harnessRank("n.harness_version")+" DESC LIMIT 1", id).Scan(&newest)
		if e == nil {
			return fmt.Sprintf("not counted: this seed was run again on harness %s, and the boards count that run instead", newest), nil
		}
		if e != sql.ErrNoRows {
			return "", e
		}
	}
	return fmt.Sprintf("not counted yet: this model's older-harness runs on this challenge count until it has as many harness %s runs, up to %d", benchFloor, switchRuns), nil
}
