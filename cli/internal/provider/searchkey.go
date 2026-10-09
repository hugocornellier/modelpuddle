package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/web"
)

// An Ollama API key is optional. Without one, work mode searches DuckDuckGo
// unless the selected Ollama is signed in to an Ollama account; with one, it
// uses Ollama's web search instead. OLLAMA_API_KEY wins over the key saved in
// the macOS Keychain.
const searchKeyAccount = "ollama-api-key"

type keyStore interface {
	Get(string) (string, error)
	Set(string, string) error
	Delete(string) error
}

var (
	searchKeys     keyStore = account.SecurityKeychain{}
	checkSearchKey          = func(ctx context.Context, key string) error {
		_, err := web.SearchDirect(ctx, key, "ollama", 1)
		return err
	}
)

// SearchKey returns the Ollama API key for web search, or "" when none is set.
func SearchKey() string {
	if key := strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")); key != "" {
		return key
	}
	key, err := searchKeys.Get(searchKeyAccount)
	if err != nil {
		return ""
	}
	return key
}

// ConfigureSearchKey checks a pasted Ollama API key with one search and saves
// it. An empty answer removes the saved key.
func ConfigureSearchKey(ctx context.Context, output io.Writer, readKey func() (string, error)) error {
	fmt.Fprint(output, "Ollama API key for web search in work mode (input hidden; Enter removes the saved key): ")
	key, err := readKey()
	if err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		err := searchKeys.Delete(searchKeyAccount)
		if err != nil && !errors.Is(err, account.ErrNotSignedIn) && !errors.Is(err, account.ErrLinuxKeychain) {
			return err
		}
		fmt.Fprintln(output, "No Ollama API key is saved.")
		return nil
	}
	if err := checkSearchKey(ctx, key); err != nil {
		return fmt.Errorf("the key was not saved: %w", err)
	}
	if err := searchKeys.Set(searchKeyAccount, key); err != nil {
		if errors.Is(err, account.ErrLinuxKeychain) {
			return errors.New("saving the key needs the macOS Keychain; on Linux, set OLLAMA_API_KEY instead")
		}
		return err
	}
	fmt.Fprintln(output, "Saved. Work mode now searches with Ollama's web search instead of DuckDuckGo.")
	return nil
}
