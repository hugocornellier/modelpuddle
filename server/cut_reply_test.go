package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cutReply is a reply the engine ended with a tool call parser error, as the CLI writes it: no
// counts, no durations, the time it took in latency_ms and, in the CLIs that count that time, in
// inference_wall_ms. extra overrides (nil deletes).
func cutReply(ms any, extra map[string]any) map[string]any {
	v := map[string]any{"event": "llm.response", "text": "I will write the whole file.", "thinking": nil, "tool_calls": nil, "prompt_eval_count": nil, "eval_count": nil, "thinking_tokens_est": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": ms, "streamed_chunks": 1, "tool_call_error": "nemochonk: the response ended inside a tool call", "inference_wall_ms": ms, "reply_cut": true}
	for k, x := range extra {
		if v[k] = x; x == nil {
			delete(v, k)
		}
	}
	return v
}

// cutBench is a 0.3.8-dev run of the opening reply (2,000 ms), late and one more reply (2 ms),
// whose run.end claims claim ms.
func cutBench(claim int, late ...map[string]any) benchOpts {
	o := benchOpts{challenge: "ruby-001", late: append(late, reply(1100, 50)), start: map[string]any{"engine_version": "0.40.26"}, end: map[string]any{"inference_ms": claim}}
	o = on036(o, 1800)
	o.harness = "0.3.8-dev"
	return o
}

// The traces the CLI wrote (branches fix/toolcall-cut-036 and fix/toolcall-cut-038, with a fake
// engine) in a run with a cut reply, an unreadable one and three counted ones of 5 ms: "fixed" is
// the CLI that leaves out the time of the first two, "fixed-time" the one that counts it.
func TestCutReplyCLITraces(t *testing.T) {
	for _, harness := range []string{"036", "038"} {
		tokens := map[string][2]int64{}
		for _, variant := range []string{"fixed", "fixed-time"} {
			b, err := os.ReadFile(filepath.Join("testdata", "cut"+harness+"-"+variant+".trace.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			var claimed, elapsed int64
			var patch string
			var lines [][]byte
			cuts, unread := 0, 0
			for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
				var v struct {
					Event   string
					Latency int64           `json:"latency_ms"`
					Wall    json.RawMessage `json:"inference_wall_ms"`
					Error   string          `json:"tool_call_error"`
					Cut     bool            `json:"reply_cut"`
					Patch   string          `json:"final_patch_sha256"`
					Totals  struct {
						Inference int64 `json:"inference_ms"`
					}
				}
				if err := json.Unmarshal(line, &v); err != nil {
					t.Fatal(err)
				}
				lines = append(lines, line)
				switch {
				case v.Event == "run.end":
					claimed, patch = v.Totals.Inference, v.Patch
				case v.Event == "llm.response" && v.Error != "":
					if v.Cut {
						cuts++
					} else {
						unread++
					}
					if (v.Wall != nil) != (variant == "fixed-time") {
						t.Fatalf("%s %s: inference_wall_ms %s", harness, variant, v.Wall)
					}
					if v.Wall != nil {
						elapsed += v.Latency
					}
				}
			}
			if cuts != 1 || unread != 1 || claimed != 15+elapsed || (variant == "fixed-time") != (elapsed > 0) {
				t.Fatalf("%s %s: %d cut, %d unreadable, claims %d ms, %d of it theirs", harness, variant, cuts, unread, claimed, elapsed)
			}
			s, err := parseTraceTrack(b, "abc-001", patch, true)
			if err != nil {
				t.Fatalf("%s %s: %v", harness, variant, err)
			}
			if s.Inference.Source.String != "measured" || s.Inference.MS.Int64 != claimed || len(s.Replies) != 3 {
				t.Fatalf("%s %s: %+v, %d counted replies", harness, variant, s.Inference, len(s.Replies))
			}
			tokens[variant] = [2]int64{s.In, s.Out}
			for _, wrong := range []int64{claimed - 1, claimed + 1, 15} {
				if wrong == claimed { // 15 is right without the two replies' time
					continue
				}
				last := bytes.Replace(lines[len(lines)-1], []byte(fmt.Sprintf(`"inference_ms":%d`, claimed)), []byte(fmt.Sprintf(`"inference_ms":%d`, wrong)), 1)
				bad := append(bytes.Join(append(append([][]byte{}, lines[:len(lines)-1]...), last), []byte("\n")), '\n')
				if _, err := parseTraceTrack(bad, "abc-001", patch, true); err == nil || err.Error() != "inconsistent inference total" {
					t.Fatalf("%s %s claiming %d for %d ms: %v", harness, variant, wrong, claimed, err)
				}
			}
		}
		if tokens["fixed"] != tokens["fixed-time"] {
			t.Fatalf("%s: tokens %v", harness, tokens)
		}
	}
}

// An uploaded run's stored time has the time of its cut replies when the CLI counted it, and is
// what it always was when it did not; the tokens are the counted replies' either way.
func TestCutReplyUploads(t *testing.T) {
	env := newBenchEnv(t)
	publishPlain(t, env, "ruby-001", "")
	noWall := map[string]any{"inference_wall_ms": nil}
	for _, tc := range []struct {
		name  string
		late  []map[string]any
		right int
		wrong []int
	}{
		{"no cut reply", nil, 2002, []int{2001, 2003}},
		{"a cut reply with its time", []map[string]any{cutReply(7300, nil)}, 9302, []int{2002, 9301, 9303, 7300}},
		{"an unreadable reply with its time", []map[string]any{cutReply(7300, map[string]any{"reply_cut": nil})}, 9302, []int{2002}},
		{"two of them", []map[string]any{cutReply(7300, nil), cutReply(400, nil)}, 9702, []int{2002, 9302}},
		{"a cut reply that took no time", []map[string]any{cutReply(0, nil)}, 2002, []int{2003}},
		{"a cut reply without its time", []map[string]any{cutReply(7300, noWall)}, 2002, []int{9302}},
		{"a cut reply with a null time", []map[string]any{cutReply(7300, map[string]any{"inference_wall_ms": json.RawMessage("null")})}, 2002, []int{9302}},
	} {
		for _, claim := range tc.wrong {
			o := cutBench(claim, tc.late...)
			status, v := env.post(env.alice, "ruby-001", benchTrace(o), o.patch, "bench", "1")
			if status != 400 || !strings.Contains(fmt.Sprint(v), "inconsistent inference total") {
				t.Fatalf("%s, claiming %d: %d %v", tc.name, claim, status, v)
			}
		}
		id := env.bench(env.alice, cutBench(tc.right, tc.late...))
		var ms, in, out, total int64
		var source string
		if err := env.db.QueryRow(`SELECT inference_ms,inference_source,tokens_in,tokens_out,tokens_total FROM runs WHERE id=?`, id).Scan(&ms, &source, &in, &out, &total); err != nil {
			t.Fatal(err)
		}
		if ms != int64(tc.right) || source != "measured" || in != 1000 || out != 150 || total != 1150 {
			t.Fatalf("%s: %d ms %s, %d in, %d out, %d tokens", tc.name, ms, source, in, out, total)
		}
		if tc.name == "a cut reply with its time" {
			// The run page: the total has the time, and the reply shows it with no tokens.
			page := env.get("/r/" + id)
			for _, want := range []string{">9.3 s<", "~7.3 s", "tokens not reported by the engine"} {
				if !strings.Contains(page, want) {
					t.Fatalf("the run page has no %q", want)
				}
			}
		}
	}
}

// inference_wall_ms is the time of the reply it is on and nothing else.
func TestCutReplyBadTimes(t *testing.T) {
	parse := func(claim int, late ...map[string]any) (score, error) {
		o := cutBench(claim, late...)
		return parseTraceTrack(benchTrace(o), "ruby-001", hash(string(o.patch)), true)
	}
	if s, err := parse(9302, cutReply(7300, nil)); err != nil || s.Inference.MS.Int64 != 9302 {
		t.Fatalf("a good time: %v %+v", err, s.Inference)
	}
	for _, raw := range []string{`-1`, `-7300`, `7300.5`, `"7300"`, `true`, `[]`, `{}`, `1e30`, `9223372036854775808`} {
		for _, claim := range []int{2002, 9302} {
			if _, err := parse(claim, cutReply(7300, map[string]any{"inference_wall_ms": json.RawMessage(raw)})); err == nil || err.Error() != "invalid duration" {
				t.Fatalf("%s, claiming %d: %v", raw, claim, err)
			}
		}
	}
	const other = "inference_wall_ms is not the reply's latency_ms"
	for _, wall := range []int{0, 1, 7299, 7301, 1 << 40} {
		if _, err := parse(2002+wall, cutReply(7300, map[string]any{"inference_wall_ms": wall})); err == nil || err.Error() != other {
			t.Fatalf("a time of %d ms for a reply of 7,300: %v", wall, err)
		}
	}
	if _, err := parse(9302, cutReply(7300, map[string]any{"latency_ms": nil})); err == nil || err.Error() != other {
		t.Fatalf("a time without a latency: %v", err)
	}
	if _, err := parse(2002, cutReply(json.RawMessage(`9223372036854775807`), nil)); err == nil || err.Error() != "duration overflow" {
		t.Fatalf("a time that overflows the sum: %v", err)
	}
}

// Only a reply without counts adds its elapsed time: a counted reply has the engine's own
// durations, and a run timed by its latencies already has every reply's.
func TestCutReplyTimeIsCountedOnce(t *testing.T) {
	counted := reply(1050, 20)
	counted["latency_ms"], counted["inference_wall_ms"] = 900, 900
	o := cutBench(2004, counted)
	s, err := parseTraceTrack(benchTrace(o), "ruby-001", hash(string(o.patch)), true)
	if err != nil || s.Inference.MS.Int64 != 2004 || s.Inference.Source.String != "measured" {
		t.Fatalf("a counted reply: %v %+v", err, s.Inference)
	}
	line := func(v map[string]any) []byte { b, _ := json.Marshal(v); return append(b, '\n') }
	unmeasured := line(map[string]any{"event": "llm.response", "prompt_eval_count": 10, "eval_count": 2, "latency_ms": 50})
	got, err := timingFromTrace(append(line(cutReply(300, nil)), unmeasured...))
	if err != nil || got.MS.Int64 != 350 || got.Source.String != "wall" {
		t.Fatalf("a run timed by its latencies: %v %+v", err, got)
	}
}
