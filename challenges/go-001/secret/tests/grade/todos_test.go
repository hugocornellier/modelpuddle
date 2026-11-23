package todos

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func sample() []Todo {
	return []Todo{{1, "one"}, {2, "two"}, {3, "three"}, {4, "four"},
		{5, "five"}, {6, "six"}, {7, "seven"}, {8, "eight"}}
}

func requestPage(t *testing.T, query string) []Todo {
	t.Helper()
	w := httptest.NewRecorder()
	NewHandler(sample()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/todos"+query, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d: %s", query, w.Code, w.Body)
	}
	var items []Todo
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil || items == nil {
		t.Fatalf("GET %s: expected a JSON array, got %s (%v)", query, w.Body, err)
	}
	return items
}

func TestFirstPage(t *testing.T) {
	if got := requestPage(t, "?page=1&size=3"); !reflect.DeepEqual(got, sample()[:3]) {
		t.Fatalf("first page = %v, want items 1, 2, 3", got)
	}
}

func TestSecondPage(t *testing.T) {
	first := requestPage(t, "?page=1&size=3")
	second := requestPage(t, "?page=2&size=3")
	if !reflect.DeepEqual(second, sample()[3:6]) || second[0].ID == first[len(first)-1].ID {
		t.Fatalf("second page = %v, want items 4, 5, 6 without repeating item 3", second)
	}
}

func TestEveryItemOnce(t *testing.T) {
	for _, size := range []int{1, 2, 3, 4, 5, 8, 10} {
		var all []Todo
		for page := 1; page <= len(sample())/size+2; page++ {
			all = append(all, requestPage(t, fmt.Sprintf("?page=%d&size=%d", page, size))...)
		}
		if !reflect.DeepEqual(all, sample()) {
			t.Fatalf("size %d: all pages = %v, want each item exactly once", size, all)
		}
	}
}

func TestLastPartialPage(t *testing.T) {
	if got := requestPage(t, "?page=3&size=3"); !reflect.DeepEqual(got, sample()[6:]) {
		t.Fatalf("last partial page = %v, want items 7, 8", got)
	}
}

func TestPastEnd(t *testing.T) {
	for _, query := range []string{"?page=4&size=3", "?page=100&size=2"} {
		if got := requestPage(t, query); len(got) != 0 {
			t.Fatalf("past end = %v, want []", got)
		}
	}
}

func TestLargeSize(t *testing.T) {
	if got := requestPage(t, "?page=1&size=20"); !reflect.DeepEqual(got, sample()) {
		t.Fatalf("large page = %v, want all items", got)
	}
}

func TestDefaults(t *testing.T) {
	for _, query := range []string{"", "?page=1", "?size=10"} {
		if got := requestPage(t, query); !reflect.DeepEqual(got, sample()) {
			t.Fatalf("defaults for %s = %v, want all items", query, got)
		}
	}
	// More than ten items distinguishes the size default from returning all.
	items := append(sample(), Todo{9, "nine"}, Todo{10, "ten"}, Todo{11, "eleven"})
	w := httptest.NewRecorder()
	NewHandler(items).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/todos", nil))
	var got []Todo
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || !reflect.DeepEqual(got, items[:10]) {
		t.Fatalf("default size: %s (%v)", w.Body, err)
	}
}

func TestInvalidQueries(t *testing.T) {
	for _, query := range []string{"?page=0", "?page=abc", "?page=-1", "?size=0", "?size=abc"} {
		w := httptest.NewRecorder()
		NewHandler(sample()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/todos"+query, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400", query, w.Code)
		}
	}
}
