// Package todos serves a small in-memory todo list.
package todos

import (
	"encoding/json"
	"net/http"
	"strconv"
)

type Todo struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

// NewHandler keeps the supplied items in their original order.
// GET /todos defaults to page 1 and size 10.
func NewHandler(items []Todo) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/todos" {
			http.NotFound(w, r)
			return
		}
		page, size := 1, 10
		var err error
		if value := r.URL.Query().Get("page"); value != "" {
			page, err = strconv.Atoi(value)
			if err != nil || page < 1 {
				http.Error(w, "invalid page", http.StatusBadRequest)
				return
			}
		}
		if value := r.URL.Query().Get("size"); value != "" {
			size, err = strconv.Atoi(value)
			if err != nil || size < 1 {
				http.Error(w, "invalid size", http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(pageItems(items, page, size))
	})
}

func pageItems(items []Todo, page, size int) []Todo {
	start := (page-1)*size - 1
	if start < 0 {
		start = 0
	}
	if start >= len(items) {
		return []Todo{}
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}
