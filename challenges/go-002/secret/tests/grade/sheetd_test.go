package sheetd

import (
	"fmt"
	"testing"
)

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

// readAll reads every cell of the sheet and returns how many formulas that computed.
func readAll(w *Workbook) int {
	before := w.Stats().Evaluations
	w.Cells()
	return w.Stats().Evaluations - before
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

func TestEveryCellOfRange(t *testing.T) {
	w := New()
	grid := map[string]int{}
	for i, addr := range []string{"A1", "B1", "C1", "A2", "B2", "C2", "A3", "B3", "C3"} {
		grid[addr] = i + 1
		set(t, w, addr, fmt.Sprint(i+1))
	}
	for i, addr := range []string{"A5", "B5", "C5", "D5"} {
		grid[addr] = i + 1
		set(t, w, addr, fmt.Sprint(i+1))
	}
	set(t, w, "E1", "=SUM(A1:C3)")
	set(t, w, "E2", "=AVERAGE(B1:C2)")
	set(t, w, "E3", "=SUM(C3:A1)")
	set(t, w, "E4", "=SUM(A3:C1)")
	set(t, w, "E5", "=SUM(A5:D5)")
	set(t, w, "E6", "=SUM(D5:A5)")
	check := func() {
		t.Helper()
		total := 0
		for _, addr := range []string{"A1", "B1", "C1", "A2", "B2", "C2", "A3", "B3", "C3"} {
			total += grid[addr]
		}
		want(t, w, "E1", fmt.Sprint(total))
		want(t, w, "E3", fmt.Sprint(total))
		want(t, w, "E4", fmt.Sprint(total))
		want(t, w, "E2", fmt.Sprint((grid["B1"]+grid["C1"]+grid["B2"]+grid["C2"])/4))
		want(t, w, "E5", fmt.Sprint(grid["A5"]+grid["B5"]+grid["C5"]+grid["D5"]))
		want(t, w, "E6", fmt.Sprint(grid["A5"]+grid["B5"]+grid["C5"]+grid["D5"]))
	}
	check()
	// Every cell of each range in turn, corners and interior alike.
	for _, addr := range []string{"B2", "C2", "A2", "B1", "B3", "A1", "C1", "A3", "C3", "B5", "C5", "A5", "D5"} {
		grid[addr] += 100
		set(t, w, addr, fmt.Sprint(grid[addr]))
		check()
	}
}

func TestDollarReferences(t *testing.T) {
	w := build(t, "A2", "3", "B1", "4",
		"C1", "=$B$1*A2", "C2", "=$B1+1", "C3", "=B$1+1")
	want(t, w, "C1", "12")
	want(t, w, "C2", "5")
	want(t, w, "C3", "5")
	set(t, w, "B1", "5")
	want(t, w, "C1", "15")
	want(t, w, "C2", "6")
	want(t, w, "C3", "6")
	set(t, w, "A2", "10")
	want(t, w, "C1", "50")
}

func TestDollarRangeCorners(t *testing.T) {
	w := build(t, "A1", "1", "A2", "2", "A3", "3", "B1", "10", "B2", "20", "B3", "30",
		"D1", "=SUM($A$1:A3)", "D2", "=SUM(A$1:$B3)", "D3", "=SUM($A1:B$2)")
	values := func(d1, d2, d3 string) {
		t.Helper()
		want(t, w, "D1", d1)
		want(t, w, "D2", d2)
		want(t, w, "D3", d3)
	}
	values("6", "66", "33")
	set(t, w, "A2", "5")
	values("9", "69", "36")
	set(t, w, "A1", "0")
	values("8", "68", "35")
	set(t, w, "B2", "0")
	values("8", "48", "15")
	set(t, w, "A3", "7")
	values("12", "52", "15")
}

func TestChainedFormulas(t *testing.T) {
	w := build(t, "A1", "1", "A2", "2", "A3", "3",
		"B1", "=A1*10", "B2", "=$A$2*10", "B3", "=A$3*10",
		"D1", "=MAX(B1:B3)", "E1", "=D1+1", "F1", `=SUMIF(B1:B3,">15")`, "G1", `=E1&" / "&F1`,
		"H1", "=-A1", "H2", "=A2%", "H3", "=MAX(5,B3)")
	want(t, w, "G1", "31 / 50")
	want(t, w, "H1", "-1")
	want(t, w, "H2", "0.02")
	want(t, w, "H3", "30")
	set(t, w, "A2", "9")
	want(t, w, "D1", "90")
	want(t, w, "G1", "91 / 120")
	want(t, w, "H2", "0.09")
	set(t, w, "A3", "0.5")
	want(t, w, "E1", "91")
	want(t, w, "G1", "91 / 90")
	want(t, w, "H3", "5")
	set(t, w, "A1", "20")
	want(t, w, "E1", "201")
	want(t, w, "G1", "201 / 290")
	want(t, w, "H1", "-20")
}

func TestOnlyAffectedFormulasRecomputed(t *testing.T) {
	w := build(t, "A1", "10", "A2", "20", "A3", "30",
		"B1", "=SUM(A1:A3)", "C1", "=B1*2", "D1", "=$A$1+1",
		"X1", "7", "Y1", "=X1*3", "Z1", "=SUM(X1:X2)", "W1", "=6*7")
	readAll(w)
	step := func(addr, input string, computed int, checks ...string) {
		t.Helper()
		set(t, w, addr, input)
		if n := readAll(w); n != computed {
			t.Fatalf("after setting %s to %s, reading the sheet computed %d formulas, want %d", addr, input, n, computed)
		}
		for i := 0; i < len(checks); i += 2 {
			want(t, w, checks[i], checks[i+1])
		}
		if n := readAll(w); n != 0 {
			t.Fatalf("after setting %s, reading the sheet again computed %d formulas, want 0", addr, n)
		}
	}
	step("A2", "25", 2, "B1", "65", "C1", "130", "D1", "11", "Z1", "7")
	step("A1", "11", 3, "B1", "66", "C1", "132", "D1", "12")
	step("X2", "1", 1, "Z1", "8", "Y1", "21")
	step("Q9", "5", 0, "W1", "42")
	step("A13", "5", 0, "A3", "30", "B1", "66")
	step("X1", "8", 2, "Y1", "24", "Z1", "9", "C1", "132")
	// Y1 no longer uses X1 once it is rewritten.
	step("Y1", "=X2*3", 1, "Y1", "3")
	step("X1", "9", 1, "Z1", "10", "Y1", "3")
	step("D1", "", 0, "D1", "")
	step("A1", "12", 2, "B1", "67", "C1", "134")
}

func TestReadingAgainComputesNothing(t *testing.T) {
	w := build(t, "A1", "2", "A2", "3", "B1", "=SUM(A1:A2)", "B2", "=$B$1*B1",
		"C1", "=AVERAGE(A1:B2)", "C2", "=IF(C1>3,\"high\",\"low\")")
	readAll(w)
	for round := 0; round < 3; round++ {
		if n := readAll(w); n != 0 {
			t.Fatalf("round %d: reading the sheet again computed %d formulas, want 0", round, n)
		}
		for _, addr := range []string{"B1", "B2", "C1", "C2"} {
			before := w.Stats().Evaluations
			w.Value(addr)
			if n := w.Stats().Evaluations - before; n != 0 {
				t.Fatalf("reading %s again computed %d formulas, want 0", addr, n)
			}
		}
	}
	want(t, w, "B2", "25")
	want(t, w, "C2", "high")
}

func TestCyclesStillReported(t *testing.T) {
	w := build(t, "A1", "=B1+1", "B1", "=A1+1", "C1", "=A1*2", "D1", "=D1+1",
		"E1", "=SUM(E2:E3)", "E3", "=E1")
	for _, addr := range []string{"A1", "B1", "C1", "D1", "E1", "E3"} {
		want(t, w, addr, "#CYCLE!")
	}
	set(t, w, "B1", "5")
	want(t, w, "A1", "6")
	want(t, w, "C1", "12")
	want(t, w, "D1", "#CYCLE!")
	set(t, w, "E3", "4")
	set(t, w, "E2", "1")
	want(t, w, "E1", "5")
}
