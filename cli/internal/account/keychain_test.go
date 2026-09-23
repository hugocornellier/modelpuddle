package account

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestSecuritySetUsesInteractiveStdin(t *testing.T) {
	const server = "https://example.invalid"
	const token = "pud_privateTESTvalue123"
	called := false
	runner := func(args []string, input io.Reader) error {
		called = true
		if !reflect.DeepEqual(args, []string{"-i"}) {
			t.Errorf("unexpected security argv: %v", args)
		}
		for _, arg := range args {
			if strings.Contains(arg, token) {
				t.Fatal("token appeared in argv")
			}
		}
		body, err := io.ReadAll(input)
		if err != nil {
			t.Fatal(err)
		}
		want := "add-generic-password -U -s modelpuddle -a " + server + " -w " + token + "\n"
		if string(body) != want {
			t.Error("unexpected interactive command")
		}
		return nil
	}
	if err := setWithRunner(server, token, runner); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("security runner was not called")
	}

	secretError := errors.New("security failed: " + token)
	err := setWithRunner(server, token, func([]string, io.Reader) error { return secretError })
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("runner error leaked token: %v", err)
	}
}

func TestSecuritySetRejectsUnsafeValues(t *testing.T) {
	unsafe := []string{"", "has space", "has\ttab", "has\nnewline", "has\rreturn", "has\x00nul", "has'quote", "has\"quote", "has\\slash", "has\u00a0space"}
	for _, value := range unsafe {
		for _, tc := range []struct{ server, token string }{
			{value, "pud_safe"},
			{"https://example.invalid", value},
		} {
			called := false
			err := setWithRunner(tc.server, tc.token, func([]string, io.Reader) error { called = true; return nil })
			if err == nil || called || strings.Contains(err.Error(), value) && value != "" {
				t.Errorf("unsafe value %q accepted or leaked: called=%v err=%v", value, called, err)
			}
		}
	}
}
