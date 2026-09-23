package update

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// Notice checks at most once per day and silently ignores network and file errors.
func (u Updater) Notice(ctx context.Context, home string) string {
	if u.checkVersion() != nil {
		return ""
	}
	now := time.Now()
	if u.Now != nil {
		now = u.Now()
	}
	stamp := filepath.Join(home, "update-check.txt")
	if b, err := os.ReadFile(stamp); err == nil {
		if last, err := time.Parse(time.RFC3339Nano, string(b)); err == nil && now.Sub(last) < 24*time.Hour && !now.Before(last) {
			return ""
		}
	}
	if os.MkdirAll(home, 0700) != nil || os.WriteFile(stamp, []byte(now.UTC().Format(time.RFC3339Nano)), 0600) != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	m, err := u.latest(ctx)
	if err != nil {
		return ""
	}
	if order, err := compare(m.Version, u.Version); err == nil && order > 0 {
		return "puddle " + m.Version + " is available. Run: puddle update"
	}
	return ""
}
