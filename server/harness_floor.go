package main

import (
	"fmt"
	"sort"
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

// harnessCounted is the SQL condition (with a leading AND, or empty with no floor) for the
// bench runs alias the harness floor lets the boards count.
func harnessCounted(alias string) string {
	if benchFloor == "" {
		return ""
	}
	newer := alias + ".harness_version IN " + floorHarnesses()
	if benchFloorMode == "strict" {
		return " AND " + newer
	}
	// A cell counts its newer runs (1) or its older ones (0).
	cell := fmt.Sprintf("(SELECT COALESCE(sum(q.harness_version IN %[2]s)>=max(1,min(%[3]d,sum(q.harness_version NOT IN %[2]s))),0) FROM runs q WHERE q.track='benchmark' AND q.status IN ('passed','failed') AND q.challenge_id=%[1]s.challenge_id AND q.model_name=%[1]s.model_name AND q.preset_id=%[1]s.preset_id AND q.preset_sha256=%[1]s.preset_sha256)", alias, floorHarnesses(), switchRuns)
	return " AND (" + newer + ")=" + cell
}

// harnessNote says why the harness floor leaves a graded bench run out of the boards, or ""
// when it counts.
func (a *app) harnessNote(id, harness string) (string, error) {
	if benchFloor == "" {
		return "", nil
	}
	var counted bool
	if e := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM runs r WHERE r.id=?"+harnessCounted("r")+")", id).Scan(&counted); e != nil || counted {
		return "", e
	}
	if versionLess(harness, benchFloor) {
		return fmt.Sprintf("not counted: older harness (%s); the boards count harness %s and newer", harness, benchFloor), nil
	}
	return fmt.Sprintf("not counted yet: this model's older-harness runs on this challenge count until it has as many harness %s runs, up to %d", benchFloor, switchRuns), nil
}
