package work

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
)

type Session struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Directory string    `json:"directory"`
	Model     string    `json:"model"`
	// Messages is the conversation as the model sees it: after a compaction, with old tool
	// results stubbed or older messages replaced by a summary (compact.go).
	Messages []api.Message `json:"messages"`
	// History is the whole conversation as it happened, kept from the first compaction on so
	// that compacting never destroys anything: nil until then, when Messages is the whole
	// conversation. Every message added to Messages after that is added here too.
	History []api.Message `json:"history,omitempty"`
	// Compactions records each compaction, in order.
	Compactions []CompactionRecord `json:"compactions,omitempty"`
	// Context is the last counted reply, for the estimate of how full the window is; nil
	// before the first one (and in session files from before compaction).
	Context *compaction.Counts `json:"context,omitempty"`
}

// CompactionRecord is one compaction of a session's conversation.
type CompactionRecord struct {
	// At is the length of History when it happened: the compaction came after History[:At].
	At   int       `json:"at"`
	Time time.Time `json:"time"`
	// Trigger is "threshold" (the window reached ThresholdPercent before a request) or
	// "context_full" (the engine refused the prompt as too long, or a reply filled the window).
	Trigger string `json:"trigger"`
	// Step is how room was made: "elide" (old tool results stubbed), "summarize" (older
	// messages replaced by a summary) or "elide_all" (every tool result before the last reply
	// stubbed, after the summary failed).
	Step         string `json:"step"`
	TokensBefore int    `json:"tokens_before"`
	TokensAfter  int    `json:"tokens_after_est"`
	// The rest is an edit job's only: the files whose contents it gave again and those it only
	// named, and whether it carried over the end of a long reply and a reminder.
	Given      []string `json:"given,omitempty"`
	LeftOut    []string `json:"left_out,omitempty"`
	Shortened  []string `json:"shortened,omitempty"` // those of Given that are not whole
	Conclusion bool     `json:"conclusion,omitempty"`
	Reminder   bool     `json:"reminder,omitempty"`
}

// add appends m to the conversation, and to History once there is one.
func (s *Session) add(m api.Message) {
	s.Messages = append(s.Messages, m)
	if s.History != nil {
		s.History = append(s.History, m)
	}
}

// Transcript is the whole conversation as it happened, for showing it to the user: History
// once the session has been compacted, else Messages.
func (s *Session) Transcript() []api.Message {
	if s.History != nil {
		return s.History
	}
	return s.Messages
}

// ContextUsed is the estimate of how many tokens of the window the conversation fills, from
// the last counted reply; 0 when there is none yet.
func (s *Session) ContextUsed() int {
	if s.Context == nil {
		return 0
	}
	return s.Context.Now(s.Messages, toolsBytes())
}

var validID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[0-9a-f]{8}$`)

func sessionDir(home string) string { return filepath.Join(home, "work", "sessions") }

func NewSession(home, directory, model string) (*Session, error) {
	var random [4]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	s := &Session{ID: now.Format("20060102T150405") + "-" + hex.EncodeToString(random[:]), CreatedAt: now, UpdatedAt: now, Directory: directory, Model: model}
	return s, Save(home, s)
}

func Save(home string, s *Session) error {
	if s == nil || !validID.MatchString(s.ID) {
		return errors.New("invalid work session ID")
	}
	dir := sessionDir(home)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	s.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, s.ID+".json"))
}

func Load(home, id string) (*Session, error) {
	if !validID.MatchString(id) {
		return nil, errors.New("invalid work session ID")
	}
	b, err := os.ReadFile(filepath.Join(sessionDir(home), id+".json"))
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.ID != id || s.Directory == "" || s.Model == "" {
		return nil, fmt.Errorf("work session %s is incomplete", id)
	}
	return &s, nil
}

func List(home string) ([]Session, error) {
	entries, err := os.ReadDir(sessionDir(home))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sessions []Session
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		id := entry.Name()[:len(entry.Name())-5]
		s, err := Load(home, id)
		if err == nil {
			sessions = append(sessions, *s)
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt) })
	return sessions, nil
}
