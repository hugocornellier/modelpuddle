package agent

import (
	"errors"
	"testing"

	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/tools"
)

func repeatAgent(t *testing.T, version string) *Agent {
	t.Helper()
	cfg, err := harness.Load(version)
	if err != nil {
		t.Fatal(err)
	}
	return &Agent{Config: cfg}
}

// The repeated-failure notice comes on the Count-th identical failure in a row, once per
// streak; a success, a different call or a different error starts a new streak.
func TestRepeatFailureStreaks(t *testing.T) {
	a := repeatAgent(t, "0.3.1-dev")
	rule := a.Config.Bench.RepeatFailure
	missing := &tools.KindError{Kind: tools.KindMissingArg, Arg: "new_text", Err: errors.New("missing new_text")}
	noMatch := tools.Kinded(tools.KindNoMatch, errors.New("old_text not found"))
	argsA := map[string]any{"path": "a.ts", "old_text": "x"}
	argsB := map[string]any{"path": "a.ts", "old_text": "y"}
	type step struct {
		args   map[string]any
		output string
		err    error
		want   string
	}
	withArg := rule.Text("new_text")
	plain := rule.Text("")
	for name, steps := range map[string][]step{
		"third in a row names the argument, once per streak": {
			{argsA, "missing new_text", missing, ""}, {argsA, "missing new_text", missing, ""}, {argsA, "missing new_text", missing, withArg},
			{argsA, "missing new_text", missing, ""}, {argsA, "missing new_text", missing, ""}, {argsA, "missing new_text", missing, ""},
		},
		"success resets": {
			{argsA, "e", noMatch, ""}, {argsA, "e", noMatch, ""}, {argsA, "ok", nil, ""},
			{argsA, "e", noMatch, ""}, {argsA, "e", noMatch, ""}, {argsA, "e", noMatch, plain},
		},
		"a different call resets": {
			{argsA, "e", noMatch, ""}, {argsA, "e", noMatch, ""}, {argsB, "e", noMatch, ""},
			{argsA, "e", noMatch, ""}, {argsA, "e", noMatch, ""}, {argsA, "e", noMatch, plain},
		},
		"a different error resets": {
			{argsA, "e1", noMatch, ""}, {argsA, "e1", noMatch, ""}, {argsA, "e2", noMatch, ""},
			{argsA, "e2", noMatch, ""}, {argsA, "e2", noMatch, plain},
		},
		"the model case: two calls alternating never streak": {
			{argsA, "missing new_text", missing, ""}, {argsB, "missing new_text", missing, ""},
			{argsA, "missing new_text", missing, ""}, {argsB, "missing new_text", missing, ""},
		},
		"timeouts, test errors and env errors never count": {
			{argsA, "t", tools.Kinded(tools.KindTimeout, errors.New("t")), ""}, {argsA, "t", tools.Kinded(tools.KindTimeout, errors.New("t")), ""},
			{argsA, "t", tools.Kinded(tools.KindTimeout, errors.New("t")), ""}, {argsA, "t", tools.Kinded(tools.KindEnv, errors.New("t")), ""},
			{argsA, "t", tools.Kinded(tools.KindTestError, errors.New("t")), ""}, {argsA, "t", tools.Kinded(tools.KindTestError, errors.New("t")), ""},
		},
		"an excluded kind breaks a streak": {
			{argsA, "e", noMatch, ""}, {argsA, "e", noMatch, ""}, {argsA, "e", tools.Kinded(tools.KindTimeout, errors.New("t")), ""},
			{argsA, "e", noMatch, ""}, {argsA, "e", noMatch, ""}, {argsA, "e", noMatch, plain},
		},
	} {
		a.failStreak = repeatStreak{}
		for i, s := range steps {
			if got := a.repeatFailure("edit_file", s.args, s.output, s.err); got != s.want {
				t.Fatalf("%s: step %d: notice %q, want %q", name, i+1, got, s.want)
			}
		}
	}
	if withArg == plain || withArg != "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call and include the new_text argument." {
		t.Fatalf("notices: %q %q", withArg, plain)
	}
}

// Harnesses before 0.3.1-dev have no repeat rule: their runs never get the notice.
func TestRepeatFailureOffBefore031(t *testing.T) {
	missing := &tools.KindError{Kind: tools.KindMissingArg, Arg: "new_text", Err: errors.New("missing new_text")}
	for _, v := range []string{"0.3.0-dev", "0.2.5-dev", "0.1.2-dev"} {
		a := repeatAgent(t, v)
		for i := 0; i < 6; i++ {
			if got := a.repeatFailure("edit_file", map[string]any{"path": "a"}, "missing new_text", missing); got != "" {
				t.Fatalf("%s: notice %q", v, got)
			}
		}
	}
}

// The streak key is the trace's own record read back: nested argument objects in any key
// order, a number written as 1.0 or 1, and invalid UTF-8 in the output give the key the
// server derives from the trace line.
func TestRepeatStreakKeyIsCanonical(t *testing.T) {
	ordered := map[string]any{"path": map[string]any{"b": 1.0, "a": "x"}}
	if RepeatStreakKey("edit_file", ordered, "error: bad \xff byte") != "edit_file\x00"+`{"path":{"a":"x","b":1}}`+"\x00"+"\"error: bad � byte\"" {
		t.Fatalf("key: %q", RepeatStreakKey("edit_file", ordered, "error: bad \xff byte"))
	}
	if RepeatStreakKey("x", nil, "") != "x\x00null\x00\"\"" {
		t.Fatalf("nil args: %q", RepeatStreakKey("x", nil, ""))
	}
}
