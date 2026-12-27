package todos

import (
	"encoding/json"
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
