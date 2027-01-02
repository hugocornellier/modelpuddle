package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const wallEstimateTitle = "estimated from wall-clock latency; includes model load"

type inferenceTiming struct {
	MS     sql.NullInt64
	Source sql.NullString
}

func optionalNonnegative(v json.RawMessage) (int64, bool, error) {
	if len(v) == 0 || bytes.Equal(v, []byte("null")) {
		return 0, false, nil
	}
	var n int64
	if json.Unmarshal(v, &n) != nil || n < 0 {
		return 0, false, errors.New("invalid duration")
	}
	return n, true, nil
}
func addDuration(sum, n int64) (int64, error) {
	if n > math.MaxInt64-sum {
		return 0, errors.New("duration overflow")
	}
	return sum + n, nil
}

// timingFromTrace is a trace's inference time: the engine's own prompt and reply durations when
// every counted reply has them, else the wall-clock latencies. A reply that ended without counts
// (its tool call was cut off or unreadable) has no durations; newer CLIs send the time it took as
// inference_wall_ms and count it in run.end's totals.inference_ms, so it is added here too. It is
// the reply's latency_ms and nothing else, and a reply without it adds nothing, as before. The
// reply that ended a repeat_abort run carries it too, and may be the run's only reply.
func timingFromTrace(trace []byte) (inferenceTiming, error) {
	measured, wall := int64(0), int64(0)
	counted, latencies := 0, 0
	allMeasured, aborted := true, false
	for _, line := range bytes.Split(trace, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal(line, &v) != nil {
			return inferenceTiming{}, errors.New("malformed trace JSON")
		}
		if field(v, "event") != "llm.response" {
			continue
		}
		latency, hasLatency, err := optionalNonnegative(v["latency_ms"])
		if err != nil {
			return inferenceTiming{}, err
		}
		if hasLatency {
			wall, err = addDuration(wall, latency)
			if err != nil {
				return inferenceTiming{}, err
			}
			latencies++
		}
		elapsed, hasElapsed, err := optionalNonnegative(v["inference_wall_ms"])
		if err != nil {
			return inferenceTiming{}, err
		}
		if hasElapsed && (!hasLatency || elapsed != latency) {
			return inferenceTiming{}, errors.New("inference_wall_ms is not the reply's latency_ms")
		}
		_, hasIn, err := optionalNonnegative(v["prompt_eval_count"])
		if err != nil {
			return inferenceTiming{}, err
		}
		_, hasOut, err := optionalNonnegative(v["eval_count"])
		if err != nil {
			return inferenceTiming{}, err
		}
		if !hasIn || !hasOut {
			aborted = aborted || hasElapsed && string(v["repeat_abort"]) == "true"
			// elapsed is 0 when the reply has no inference_wall_ms.
			if measured, err = addDuration(measured, elapsed); err != nil {
				return inferenceTiming{}, err
			}
			continue
		}
		counted++
		prompt, hasPrompt, err := optionalNonnegative(v["prompt_eval_duration_ms"])
		if err != nil {
			return inferenceTiming{}, err
		}
		eval, hasEval, err := optionalNonnegative(v["eval_duration_ms"])
		if err != nil {
			return inferenceTiming{}, err
		}
		if !hasPrompt || !hasEval {
			allMeasured = false
			continue
		}
		measured, err = addDuration(measured, prompt)
		if err != nil {
			return inferenceTiming{}, err
		}
		measured, err = addDuration(measured, eval)
		if err != nil {
			return inferenceTiming{}, err
		}
	}
	if (counted > 0 || aborted) && allMeasured {
		return inferenceTiming{sql.NullInt64{Int64: measured, Valid: true}, sql.NullString{String: "measured", Valid: true}}, nil
	}
	if latencies > 0 {
		return inferenceTiming{sql.NullInt64{Int64: wall, Valid: true}, sql.NullString{String: "wall", Valid: true}}, nil
	}
	return inferenceTiming{}, nil
}

func replyInference(v map[string]json.RawMessage) inferenceTiming {
	prompt, hasPrompt, errPrompt := optionalNonnegative(v["prompt_eval_duration_ms"])
	eval, hasEval, errEval := optionalNonnegative(v["eval_duration_ms"])
	if errPrompt == nil && errEval == nil && hasPrompt && hasEval && prompt <= math.MaxInt64-eval {
		return inferenceTiming{sql.NullInt64{Int64: prompt + eval, Valid: true}, sql.NullString{String: "measured", Valid: true}}
	}
	latency, hasLatency, err := optionalNonnegative(v["latency_ms"])
	if err == nil && hasLatency {
		return inferenceTiming{sql.NullInt64{Int64: latency, Valid: true}, sql.NullString{String: "wall", Valid: true}}
	}
	return inferenceTiming{}
}

func displayHardware(raw json.RawMessage) sql.NullString {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return sql.NullString{}
	}
	var hardware struct {
		Chip     string  `json:"chip"`
		MemoryGB float64 `json:"memory_gb"`
	}
	if json.Unmarshal(raw, &hardware) != nil {
		return sql.NullString{}
	}
	chip := strings.TrimSpace(hardware.Chip)
	var b strings.Builder
	for _, r := range chip {
		if unicode.IsControl(r) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > 100 {
			break
		}
		b.WriteRune(r)
	}
	chip = strings.TrimSpace(b.String())
	memory := ""
	if hardware.MemoryGB > 0 && !math.IsInf(hardware.MemoryGB, 0) && !math.IsNaN(hardware.MemoryGB) && hardware.MemoryGB < 10000 {
		memory = strconv.FormatFloat(hardware.MemoryGB, 'f', -1, 64) + " GB"
	}
	value := chip
	if memory != "" {
		if value != "" {
			value += ", "
		}
		value += memory
	}
	if len(value) > 100 {
		for len(value) > 100 {
			_, size := utf8.DecodeLastRuneInString(value)
			value = value[:len(value)-size]
		}
		value = strings.TrimSpace(value)
	}
	return sql.NullString{String: value, Valid: value != ""}
}

func formatInference(ms sql.NullInt64, source sql.NullString) (string, bool) {
	if !ms.Valid {
		return "·", false
	}
	n := ms.Int64
	var value string
	if n < 60000 {
		value = fmt.Sprintf("%.1f s", float64(n)/1000)
	} else {
		seconds := n / 1000
		if n%1000 >= 500 {
			seconds++
		}
		value = fmt.Sprintf("%d m %02d s", seconds/60, seconds%60)
	}
	if source.Valid && source.String == "wall" {
		return "~" + value, true
	}
	return value, false
}
