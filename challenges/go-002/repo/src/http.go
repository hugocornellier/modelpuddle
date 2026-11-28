package sheetd

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"example.com/sheetd/src/cell"
	"example.com/sheetd/src/formula"
	"example.com/sheetd/src/sheet"
)

// MaxBody bounds request bodies.
const MaxBody = 4 << 20

// Handler serves the workbook:
//
//	GET    /cells               every non-empty cell
//	GET    /cells/{addr}        one cell
//	PUT    /cells/{addr}        set a cell; the body is the input text
//	DELETE /cells/{addr}        clear a cell
//	POST   /copy?from=A1&to=B2  copy a cell
//	POST   /fill?range=A1:A10   fill a range from its first cell
//	GET    /stats               counters
//	GET    /export[?values=1]   the sheet as CSV
//	POST   /import[?at=B2]      write a CSV body into the sheet
func (w *Workbook) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cells", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, http.StatusOK, w.Cells())
	})
	mux.HandleFunc("GET /cells/{addr}", func(rw http.ResponseWriter, r *http.Request) {
		addr := r.PathValue("addr")
		input, err := w.Input(addr)
		if err != nil {
			fail(rw, err)
			return
		}
		shown, _ := w.Value(addr)
		a, _ := cell.Parse(addr)
		writeJSON(rw, http.StatusOK, Cell{Addr: a.Key(), Input: input, Value: shown})
	})
	mux.HandleFunc("PUT /cells/{addr}", func(rw http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, MaxBody))
		if err != nil {
			http.Error(rw, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		input := strings.TrimRight(string(body), "\r\n")
		if err := w.Set(r.PathValue("addr"), input); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /cells/{addr}", func(rw http.ResponseWriter, r *http.Request) {
		if err := w.Set(r.PathValue("addr"), ""); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /copy", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if err := w.Copy(q.Get("from"), q.Get("to")); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /fill", func(rw http.ResponseWriter, r *http.Request) {
		if err := w.Fill(r.URL.Query().Get("range")); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /stats", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, http.StatusOK, w.Stats())
	})
	mux.HandleFunc("GET /export", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/csv; charset=utf-8")
		if err := w.ExportCSV(rw, r.URL.Query().Get("values") == "1"); err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("POST /import", func(rw http.ResponseWriter, r *http.Request) {
		at := r.URL.Query().Get("at")
		if at == "" {
			at = "A1"
		}
		if err := w.ImportCSV(http.MaxBytesReader(rw, r.Body, MaxBody), at); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	return mux
}

// fail maps user mistakes to 400 and anything else to 500.
func fail(rw http.ResponseWriter, err error) {
	var syntax *formula.SyntaxError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		http.Error(rw, "body too large", http.StatusRequestEntityTooLarge)
	case errors.Is(err, cell.ErrBadAddr), errors.As(err, &syntax), errors.Is(err, sheet.ErrTooLong):
		http.Error(rw, err.Error(), http.StatusBadRequest)
	case strings.HasPrefix(err.Error(), "csvio:"):
		http.Error(rw, err.Error(), http.StatusBadRequest)
	default:
		http.Error(rw, err.Error(), http.StatusInternalServerError)
	}
}

func writeJSON(rw http.ResponseWriter, status int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	json.NewEncoder(rw).Encode(v)
}
