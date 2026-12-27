package inference

import "testing"

func TestFormat(t *testing.T) {
	for _, tc := range []struct {
		ms   int64
		want string
	}{{0, "0.0 s"}, {12_400, "12.4 s"}, {59_900, "59.9 s"}, {60_000, "1 m 00 s"}, {65_000, "1 m 05 s"}, {3_661_000, "61 m 01 s"}} {
		if got := Format(tc.ms); got != tc.want {
			t.Errorf("Format(%d) = %q, want %q", tc.ms, got, tc.want)
		}
	}
}
