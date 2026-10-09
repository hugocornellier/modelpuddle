package provider

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/account"
)

type memoryKeys map[string]string

func (m memoryKeys) Get(name string) (string, error) {
	if key, ok := m[name]; ok {
		return key, nil
	}
	return "", account.ErrNotSignedIn
}
func (m memoryKeys) Set(name, key string) error { m[name] = key; return nil }
func (m memoryKeys) Delete(name string) error {
	if _, ok := m[name]; !ok {
		return account.ErrNotSignedIn
	}
	delete(m, name)
	return nil
}

func TestSearchKeyIsCheckedBeforeSavingAndEnvWins(t *testing.T) {
	keys := memoryKeys{}
	defer func(old keyStore, oldCheck func(context.Context, string) error) {
		searchKeys, checkSearchKey = old, oldCheck
	}(searchKeys, checkSearchKey)
	searchKeys = keys
	checkSearchKey = func(_ context.Context, key string) error {
		if key != "good-key" {
			return errors.New("Ollama rejected the API key")
		}
		return nil
	}
	t.Setenv("OLLAMA_API_KEY", "")
	answer := func(s string) func() (string, error) { return func() (string, error) { return s, nil } }
	var out bytes.Buffer
	if err := ConfigureSearchKey(context.Background(), &out, answer("bad-key\n")); err == nil || !strings.Contains(err.Error(), "not saved") || len(keys) != 0 {
		t.Fatalf("bad key: %v, saved %v", err, keys)
	}
	if err := ConfigureSearchKey(context.Background(), &out, answer("  good-key\n")); err != nil || keys[searchKeyAccount] != "good-key" || !strings.Contains(out.String(), "Saved.") {
		t.Fatalf("good key: %v, saved %v, %q", err, keys, out.String())
	}
	if got := SearchKey(); got != "good-key" {
		t.Fatalf("saved key: %q", got)
	}
	t.Setenv("OLLAMA_API_KEY", "env-key")
	if got := SearchKey(); got != "env-key" {
		t.Fatalf("OLLAMA_API_KEY did not win: %q", got)
	}
	if err := ConfigureSearchKey(context.Background(), &out, answer("\n")); err != nil || len(keys) != 0 {
		t.Fatalf("removal: %v, saved %v", err, keys)
	}
	if err := ConfigureSearchKey(context.Background(), &out, answer("")); err != nil || !strings.Contains(out.String(), "No Ollama API key is saved.") {
		t.Fatalf("removing nothing: %v, %q", err, out.String())
	}
}
