package sheetd

import "testing"

// build sets cells in order from address, input pairs.
func build(t *testing.T, pairs ...string) *Workbook {
	t.Helper()
	w := New()
	for i := 0; i < len(pairs); i += 2 {
		set(t, w, pairs[i], pairs[i+1])
	}
	return w
}

func set(t *testing.T, w *Workbook, addr, input string) {
	t.Helper()
	if err := w.Set(addr, input); err != nil {
		t.Fatalf("Set(%s, %q): %v", addr, input, err)
	}
}

func want(t *testing.T, w *Workbook, addr, expected string) {
	t.Helper()
	got, err := w.Value(addr)
	if err != nil || got != expected {
		t.Fatalf("%s = %q (%v), want %q", addr, got, err, expected)
	}
}

func TestDirectReference(t *testing.T) {
	w := build(t, "A1", "1", "B1", "=A1+1")
	want(t, w, "B1", "2")
	set(t, w, "A1", "5")
	want(t, w, "B1", "6")
}

func TestTicketExample(t *testing.T) {
	w := build(t, "A1", "10", "A2", "20", "A3", "30", "B1", "=SUM(A1:A3)", "C1", "=B1*2")
	want(t, w, "C1", "120")
	set(t, w, "A2", "25")
	want(t, w, "B1", "65")
	want(t, w, "C1", "130")
}
