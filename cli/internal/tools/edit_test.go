package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func editFixture(t *testing.T, content string) (Runner, string) {
	t.Helper()
	r := fixture(t)
	path := filepath.Join(r.Workspace, "src", "a.ts")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return r, path
}

func editText(t *testing.T, r Runner, old, replacement string) (Result, error) {
	t.Helper()
	return r.Call(context.Background(), "edit_file", map[string]any{
		"path": "src/a.ts", "old_text": old, "new_text": replacement,
	})
}

func requireFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("file = %q, want %q", got, want)
	}
}

func TestEditForgivesReadFileSeparatorSpaceIncludingBlankLine(t *testing.T) {
	file := "function useProfile() {\n  useEffect(() => {\n    let cancelled = false;\n\n    fetchProfile();\n  }, [options]);\n}\n"
	r, path := editFixture(t, file)
	old := "   useEffect(() => {\n     let cancelled = false;\n \n     fetchProfile();\n   }, [options]);"
	replacement := "   useEffect(() => {\n     let cancelled = false;\n \n     fetchProfile();\n   }, [userId]);"
	res, err := editText(t, r, old, replacement)
	if err != nil || !res.Edited || !strings.Contains(res.Output, "removing one leading space from each line") {
		t.Fatalf("forgiving edit: %+v, %v", res, err)
	}
	requireFile(t, path, strings.Replace(file, "[options]", "[userId]", 1))
}

func TestEditForgivesReadFileLineNumbers(t *testing.T) {
	r, path := editFixture(t, "one\n  target\n\nlast\n")
	res, err := editText(t, r, "2:   target\n3: \n4: last", "2:   revised\n3: \n4: last")
	if err != nil || !res.Edited || !strings.Contains(res.Output, "removing read_file line numbers") {
		t.Fatalf("numbered edit: %+v, %v", res, err)
	}
	requireFile(t, path, "one\n  revised\n\nlast\n")
}

func TestEditRefusesAmbiguousForgivingMatch(t *testing.T) {
	file := "target\nx\ntarget\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, " target", " revised")
	if err == nil || !strings.Contains(err.Error(), "2 times") || !strings.Contains(err.Error(), "more surrounding lines") {
		t.Fatalf("ambiguous fallback: %v", err)
	}
	requireFile(t, path, file)
}

func TestEditLeavesUnshapedNewTextAlone(t *testing.T) {
	r, path := editFixture(t, "  target\n")
	res, err := editText(t, r, "   target", "replacement")
	if err != nil || !res.Edited {
		t.Fatalf("edit: %+v, %v", res, err)
	}
	requireFile(t, path, "replacement\n")
}

func TestNumberedEditLeavesUnnumberedNewTextAlone(t *testing.T) {
	r, path := editFixture(t, "target\n")
	res, err := editText(t, r, "1: target", "replacement")
	if err != nil || !res.Edited {
		t.Fatalf("numbered edit: %+v, %v", res, err)
	}
	requireFile(t, path, "replacement\n")
}

func TestEditExactMatchWinsOverForgivingMatch(t *testing.T) {
	r, path := editFixture(t, "  target\n   target\n")
	res, err := editText(t, r, "   target", "   changed")
	if err != nil || res.Output != "1 edit" {
		t.Fatalf("exact edit: %+v, %v", res, err)
	}
	requireFile(t, path, "  target\n   changed\n")
}

func TestEditNearMissShowsVerbatimRegion(t *testing.T) {
	file := "  first\n    second\n  third\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "  first\n   second\n  third", "replacement")
	if err == nil || !strings.Contains(err.Error(), "file line 2") || !strings.Contains(err.Error(), "file: \"    second\"") || !strings.Contains(err.Error(), "old_text: \"   second\"") || !strings.Contains(err.Error(), "space after ':'") {
		t.Fatalf("near-miss error: %v", err)
	}
	requireFile(t, path, file)
}

func challengeProfile(t *testing.T) (string, []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "challenges", "abc-001", "repo", "src", "useProfile.ts"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	return content, strings.Split(strings.TrimSuffix(content, "\n"), "\n")
}

func profileEffectLines(t *testing.T, lines []string) (int, int) {
	t.Helper()
	start, end := -1, -1
	for i, line := range lines {
		if line == "  useEffect(() => {" {
			start = i
		}
		if line == "  }, [options]);" {
			end = i
		}
	}
	if start < 0 || end <= start {
		t.Fatal("challenge effect block not found")
	}
	return start, end
}

func TestEditFirstLineOnlyFromChallenge(t *testing.T) {
	file, lines := challengeProfile(t)
	start, end := profileEffectLines(t, lines)
	r, path := editFixture(t, file)
	oldLines := append([]string(nil), lines[start:end+1]...)
	oldLines[0] = " " + oldLines[0]
	newLines := append([]string(nil), oldLines...)
	newLines[len(newLines)-1] = "  }, [userId]);"
	res, err := editText(t, r, strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"))
	if err != nil || !strings.Contains(res.Output, "ignoring the first line's indentation") {
		t.Fatalf("first-line edit: %+v, %v", res, err)
	}
	requireFile(t, path, strings.Replace(file, "  }, [options]);", "  }, [userId]);", 1))
}

func TestEditPinpointsChallengeDivergence(t *testing.T) {
	file, lines := challengeProfile(t)
	start, _ := profileEffectLines(t, lines)
	r, path := editFixture(t, file)
	divergence := -1
	for i := start; i < len(lines); i++ {
		if lines[i] == "      });" {
			divergence = i + 1
			break
		}
	}
	if divergence < 0 || divergence >= len(lines) {
		t.Fatal("challenge divergence point not found")
	}
	oldLines := append([]string(nil), lines[start:divergence]...)
	for i := range oldLines {
		oldLines[i] = " " + oldLines[i]
	}
	oldLines = append(oldLines, "   }, [userId]);")
	_, err := editText(t, r, strings.Join(oldLines, "\n"), "replacement")
	wantRange := "matches file lines " + strconv.Itoa(start+1) + "-" + strconv.Itoa(divergence) + ", then differs at file line " + strconv.Itoa(divergence+1)
	if err == nil || !strings.Contains(err.Error(), wantRange) || !strings.Contains(err.Error(), "file: \"\"") || !strings.Contains(err.Error(), "old_text: \"   }, [userId]);\"") || !strings.Contains(err.Error(), "removing one extra leading space") {
		t.Fatalf("divergence hint: %v", err)
	}
	requireFile(t, path, file)
}

func TestEditPinpointsMixedNumberedLines(t *testing.T) {
	file := "alpha\nbeta\ngamma\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "1: alpha\nbeta\nwrong", "replacement")
	if err == nil || !strings.Contains(err.Error(), "file line 3") || !strings.Contains(err.Error(), "file: \"gamma\"") || !strings.Contains(err.Error(), "old_text: \"wrong\"") || !strings.Contains(err.Error(), "removing read_file line numbers") {
		t.Fatalf("mixed numbered hint: %v", err)
	}
	requireFile(t, path, file)
}

func TestEditPinpointsMixedShapeLiveFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "p2-08d-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var modelEdit struct {
		Path    string `json:"path"`
		OldText string `json:"old_text"`
		NewText string `json:"new_text"`
	}
	if err := json.Unmarshal(data, &modelEdit); err != nil {
		t.Fatal(err)
	}
	if modelEdit.Path != "src/useProfile.ts" {
		t.Fatalf("fixture path = %q", modelEdit.Path)
	}
	file, lines := challengeProfile(t)
	r, path := editFixture(t, file)
	firstDifferent := -1
	for i := 0; i+1 < len(lines); i++ {
		if lines[i] == "      .finally(() => {" && lines[i+1] == "        if (!cancelled) {" {
			firstDifferent = i + 1
			break
		}
	}
	if firstDifferent < 0 {
		t.Fatal("challenge's finally guard not found")
	}
	oldLines := strings.Split(modelEdit.OldText, "\n")
	oldDifference := -1
	for i := 0; i+1 < len(oldLines); i++ {
		if strings.TrimSpace(oldLines[i]) == ".finally(() => {" {
			oldDifference = i + 1
			break
		}
	}
	if oldDifference < 0 {
		t.Fatal("fixture's finally block not found")
	}
	_, err = editText(t, r, modelEdit.OldText, modelEdit.NewText)
	if err == nil || !strings.Contains(err.Error(), "file line "+strconv.Itoa(firstDifferent+1)) || !strings.Contains(err.Error(), "file: "+fmt.Sprintf("%q", lines[firstDifferent])) || !strings.Contains(err.Error(), "old_text: "+fmt.Sprintf("%q", oldLines[oldDifference])) || !strings.Contains(err.Error(), "removing one extra leading space") {
		t.Fatalf("mixed-shape hint: %v", err)
	}
	t.Log(err)
	requireFile(t, path, file)
}

func TestEditFirstLineFallbackRefusesTwoMatches(t *testing.T) {
	file := "  target\nnext\n  target\nnext\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "   target\nnext", "   changed\nnext")
	if err == nil || !strings.Contains(err.Error(), "2 times") || !strings.Contains(err.Error(), "first line's indentation") {
		t.Fatalf("ambiguous first-line edit: %v", err)
	}
	requireFile(t, path, file)
}

func TestEditFirstLineLeavesUnshapedNewTextAlone(t *testing.T) {
	r, path := editFixture(t, "  target\nnext\n")
	res, err := editText(t, r, "   target\nnext", "replacement\nnext")
	if err != nil || !strings.Contains(res.Output, "first line's indentation") {
		t.Fatalf("first-line edit: %+v, %v", res, err)
	}
	requireFile(t, path, "  replacement\nnext\n")
}

func TestEditFirstLineRefusesMidLineMatch(t *testing.T) {
	file := "  total_count++;\n}\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "  count++;\n}", "  changed++;\n}")
	if err == nil || !strings.Contains(err.Error(), "file line 1") || !strings.Contains(err.Error(), "file: \"  total_count++;\"") || !strings.Contains(err.Error(), "old_text: \"  count++;\"") {
		t.Fatalf("mid-line match: %v", err)
	}
	requireFile(t, path, file)
}

func TestEditFirstLineSingleLineAfterIndent(t *testing.T) {
	r, path := editFixture(t, "  count++;\n")
	res, err := editText(t, r, "    count++;", "    changed++;")
	if err != nil || !strings.Contains(res.Output, "first line's indentation") {
		t.Fatalf("single-line edit: %+v, %v", res, err)
	}
	requireFile(t, path, "  changed++;\n")
}

func TestEditFirstLineUsesValidOccurrenceAfterMidLineMatch(t *testing.T) {
	r, path := editFixture(t, "  total_count++;\n  count++;\n")
	res, err := editText(t, r, "    count++;", "    changed++;")
	if err != nil || !strings.Contains(res.Output, "first line's indentation") {
		t.Fatalf("valid later edit: %+v, %v", res, err)
	}
	requireFile(t, path, "  total_count++;\n  changed++;\n")
}

func TestEditDoesNotForgiveMixedExtraSpace(t *testing.T) {
	file := "  first\nsecond\n  third\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "   first\nsecond\n   third", "replacement")
	if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times") {
		t.Fatalf("mixed indentation: %v", err)
	}
	requireFile(t, path, file)
}

func TestEditErrorStaysWithinConfiguredCap(t *testing.T) {
	r, _ := editFixture(t, "  first\n    second\n")
	r.Config.ToolOutputByteCaps["error"] = 80
	_, err := editText(t, r, "   first\n    different", "replacement")
	if err == nil {
		t.Fatal("expected near-miss error")
	}
	result := r.ErrorResult(err)
	if len(result.Output) != 80 || !result.Truncated {
		t.Fatalf("error cap: %+v", result)
	}
}

func TestEditDoesNotUseEmptyFallbackMatch(t *testing.T) {
	for _, old := range []string{" ", "1: "} {
		t.Run(old, func(t *testing.T) {
			r, path := editFixture(t, "")
			_, err := editText(t, r, old, "new text")
			if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times") {
				t.Fatalf("empty fallback match: %v", err)
			}
			requireFile(t, path, "")
		})
	}
}

// old_text whose every non-empty line starts with read_file's "N: " line number, and that
// matches 0 times even without them, is told the numbers are not part of the file. The error
// does not say whether the text would match without them, and the file is left alone.
func TestEditNoMatchSaysLineNumbersAreNotInTheFile(t *testing.T) {
	file := "one\n  target\n\nlast\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "12:   tarjet\n\n13: lost", "12:   revised\n13: last")
	sentence := `Every line of your old_text starts with a line number like "12: ": those numbers come from read_file's display and are not part of the file.`
	if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times") || !strings.Contains(err.Error(), sentence) {
		t.Fatalf("numbered miss: %v", err)
	}
	requireFile(t, path, file)
	// Only some lines numbered: no sentence.
	_, err = editText(t, r, "12:   tarjet\nlost", "x")
	if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times") || strings.Contains(err.Error(), "Every line of your old_text") {
		t.Fatalf("partly numbered miss: %v", err)
	}
	// Unnumbered old_text: no sentence.
	_, err = editText(t, r, "tarjet", "x")
	if err == nil || strings.Contains(err.Error(), "Every line of your old_text") {
		t.Fatalf("plain miss: %v", err)
	}
}

// A file whose own lines start with digits and a colon (YAML "10: x") may hold that text,
// so a miss there does not say the numbers come from read_file.
func TestEditNoMatchKeepsDigitColonFileTextAlone(t *testing.T) {
	file := "codes:\n  10: ten\n  20: twenty\n10: top\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "10: tin\n20: twinty", "10: x")
	if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times") || strings.Contains(err.Error(), "Every line of your old_text") {
		t.Fatalf("yaml miss: %v", err)
	}
	requireFile(t, path, file)
}
