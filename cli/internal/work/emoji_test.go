package work

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var emojiCases = []struct{ in, want string }{
	{"Hello! How can I assist you today? 😊", "Hello! How can I assist you today? "},
	{"😊 Hello", "Hello"},
	{"Done ✅ now", "Done now"},
	{"I ❤️ Go", "I Go"},
	{"It is sunny ☀️.", "It is sunny ."},
	{"Press 1️⃣ then 2", "Press then 2"},
	{"👨‍💻 coder", "coder"},
	{"👍🏽 thanks", "thanks"},
	{"Made in 🇨🇦!", "Made in !"},
	{"Launch 🚀\n- 🔥 Fast\n- ⭐ Starred", "Launch \n- Fast\n- Starred"},
	{"✓ passed → next • item © 2026 ★ 3 * 4 # 5 — ok…", "✓ passed → next • item © 2026 ★ 3 * 4 # 5 — ok…"},
	{"## Steps\n1. Run `go test ./...`\n2. Done", "## Steps\n1. Run `go test ./...`\n2. Done"},
	{"क्‍ष stays joined", "क्‍ष stays joined"},
	{"", ""},
}

func TestStripEmoji(t *testing.T) {
	for _, tc := range emojiCases {
		if got := StripEmoji(tc.in); got != tc.want {
			t.Errorf("StripEmoji(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Streamed replies arrive in arbitrary pieces, even inside one character.
func TestEmojiFilterGivesTheSameTextForAnyChunking(t *testing.T) {
	for _, tc := range emojiCases {
		for size := 1; size <= 5; size++ {
			var f emojiFilter
			var got strings.Builder
			for i := 0; i < len(tc.in); i += size {
				got.WriteString(f.Write(tc.in[i:min(i+size, len(tc.in))]))
			}
			got.WriteString(f.Flush())
			if got.String() != tc.want {
				t.Errorf("%d-byte chunks of %q gave %q, want %q", size, tc.in, got.String(), tc.want)
			}
		}
	}
}

func TestWorkRepliesHaveNoEmoji(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		for _, chunk := range []string{"Hello! ", "😊", " How can I help? ", "😊"} {
			fmt.Fprintf(w, "{\"model\":\"test:latest\",\"message\":{\"role\":\"assistant\",\"content\":%q},\"done\":false}\n", chunk)
		}
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":""},"done":true}`)
	}))
	defer server.Close()
	home := t.TempDir()
	s, err := NewSession(home, t.TempDir(), "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	var shown strings.Builder
	if err := Turn(context.Background(), home, server.URL, s, "hello", Hooks{OnText: func(text string) { shown.WriteString(text) }}); err != nil {
		t.Fatal(err)
	}
	want := "Hello! How can I help? "
	if shown.String() != want {
		t.Fatalf("shown %q, want %q", shown.String(), want)
	}
	if saved := s.Messages[len(s.Messages)-1].Content; saved != want {
		t.Fatalf("saved %q, want %q", saved, want)
	}
	if !strings.Contains(s.Messages[0].Content, "Do not use emojis.") {
		t.Fatal("system prompt does not ask for no emojis")
	}
}
