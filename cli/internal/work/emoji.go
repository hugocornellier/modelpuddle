package work

import (
	"strings"
	"unicode/utf8"
)

// Small models end many replies with an emoji even when told not to, so work
// mode removes emoji from replies as they stream, and from the saved
// conversation so the model does not copy its own habit. Text symbols such as
// ✓, →, • and © stay unless an emoji variation selector follows them.

// StripEmoji removes emoji from s.
func StripEmoji(s string) string {
	var f emojiFilter
	return f.Write(s) + f.Flush()
}

// emojiFilter removes emoji from text that arrives in chunks. It holds back at
// most one character, a symbol that the next character may turn into an emoji.
type emojiFilter struct {
	partial string // an incomplete UTF-8 sequence from the end of a chunk
	pending rune   // a held symbol, or 0
	last    rune   // the last character written
	dropped bool   // the previous character was an emoji
	out     strings.Builder
}

func (f *emojiFilter) Write(chunk string) string {
	s := f.partial + chunk
	f.partial = ""
	for len(s) > 0 {
		if !utf8.FullRuneInString(s) {
			f.partial = s
			break
		}
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		f.add(r)
	}
	return f.take()
}

func (f *emojiFilter) Flush() string {
	f.release()
	f.out.WriteString(f.partial)
	f.partial = ""
	return f.take()
}

func (f *emojiFilter) take() string {
	text := f.out.String()
	f.out.Reset()
	return text
}

func (f *emojiFilter) add(r rune) {
	switch {
	case r == 0xFE0F || r == 0x20E3: // emoji presentation selector, keycap
		f.pending = 0 // the held symbol was the start of an emoji
		f.dropped = true
		return
	case r == 0x200D && f.dropped: // joins emoji, as in 👨‍💻
		return
	case emoji(r):
		f.release()
		f.dropped = true
		return
	}
	f.release()
	if r == ' ' && f.dropped && (f.last == 0 || f.last == ' ' || f.last == '\n') {
		f.dropped = false // "😊 Hello" and "Done ✅ now" keep single spaces
		return
	}
	if symbol(r) {
		f.pending = r
		return
	}
	f.emit(r)
}

func (f *emojiFilter) release() {
	if f.pending != 0 {
		f.emit(f.pending)
		f.pending = 0
	}
}

func (f *emojiFilter) emit(r rune) {
	f.out.WriteRune(r)
	f.last = r
	f.dropped = false
}

// emoji reports whether r is shown as an emoji by default.
func emoji(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF: // pictographs, emoticons, flags, skin tones
		return true
	case r >= 0xE0020 && r <= 0xE007F: // tags in subdivision flags
		return true
	}
	for _, span := range emojiPresentation {
		if r >= span[0] && r <= span[1] {
			return true
		}
	}
	return false
}

// Characters below U+1F000 with Unicode's Emoji_Presentation property.
var emojiPresentation = [][2]rune{
	{0x231A, 0x231B}, {0x23E9, 0x23EC}, {0x23F0, 0x23F0}, {0x23F3, 0x23F3}, {0x25FD, 0x25FE},
	{0x2614, 0x2615}, {0x2648, 0x2653}, {0x267F, 0x267F}, {0x2693, 0x2693}, {0x26A1, 0x26A1},
	{0x26AA, 0x26AB}, {0x26BD, 0x26BE}, {0x26C4, 0x26C5}, {0x26CE, 0x26CE}, {0x26D4, 0x26D4},
	{0x26EA, 0x26EA}, {0x26F2, 0x26F3}, {0x26F5, 0x26F5}, {0x26FA, 0x26FA}, {0x26FD, 0x26FD},
	{0x2705, 0x2705}, {0x270A, 0x270B}, {0x2728, 0x2728}, {0x274C, 0x274C}, {0x274E, 0x274E},
	{0x2753, 0x2755}, {0x2757, 0x2757}, {0x2795, 0x2797}, {0x27B0, 0x27B0}, {0x27BF, 0x27BF},
	{0x2B1B, 0x2B1C}, {0x2B50, 0x2B50}, {0x2B55, 0x2B55},
}

// symbol reports whether an emoji presentation selector or keycap after r
// would make it an emoji, as in ❤️, ☀️ or 1️⃣.
func symbol(r rune) bool {
	return r >= 0x2000 && r <= 0x2BFF || r >= '0' && r <= '9' || r == '#' || r == '*' ||
		r == 0x00A9 || r == 0x00AE || r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299
}
