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
)

type Session struct {
	ID        string        `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
	Directory string        `json:"directory"`
	Model     string        `json:"model"`
	Messages  []api.Message `json:"messages"`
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
