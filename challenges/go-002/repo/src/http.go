package jobq

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"example.com/jobq/src/job"
)

// maxBody limits request bodies; the largest legal one is a spec with a full
// payload.
const maxBody = job.MaxPayloadLen + 4<<10

// Handler serves the broker's HTTP API:
//
//	POST   /jobs                  submit a spec, 201 {"id": ...}
//	GET    /jobs?state=pending    list jobs, optionally by state
//	GET    /jobs/{id}             one job
//	DELETE /jobs/{id}             cancel a job
//	POST   /claim                 {"worker": ...}, 200 task or 204 when idle
//	POST   /jobs/{id}/heartbeat   {"token": ...}, 200 {"expires": ...}
//	POST   /jobs/{id}/complete    {"token": ..., "result": ...}, 204
//	POST   /jobs/{id}/fail        {"token": ..., "error": ...}, 204
//	GET    /leases                held leases
//	GET    /stats                 counters
//	POST   /reap                  expire run-out leases now, {"expired": n}
//
// A report quoting a lease the job no longer runs under gets 409, and the
// worker should drop its work.
func Handler(b *Broker) http.Handler {
	s := &server{b: b}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /jobs", s.submit)
	mux.HandleFunc("GET /jobs", s.list)
	mux.HandleFunc("GET /jobs/{id}", s.get)
	mux.HandleFunc("DELETE /jobs/{id}", s.cancel)
	mux.HandleFunc("POST /claim", s.claim)
	mux.HandleFunc("POST /jobs/{id}/heartbeat", s.heartbeat)
	mux.HandleFunc("POST /jobs/{id}/complete", s.complete)
	mux.HandleFunc("POST /jobs/{id}/fail", s.fail)
	mux.HandleFunc("GET /leases", s.leases)
	mux.HandleFunc("GET /stats", s.stats)
	mux.HandleFunc("POST /reap", s.reap)
	return mux
}

type server struct{ b *Broker }

type report struct {
	Token  string `json:"token"`
	Result string `json:"result"`
	Error  string `json:"error"`
}

func (s *server) submit(w http.ResponseWriter, r *http.Request) {
	var spec job.Spec
	if !decode(w, r, &spec) {
		return
	}
	id, err := s.b.Submit(spec)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusCreated, map[string]job.ID{"id": id})
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	var states []job.State
	for _, name := range r.URL.Query()["state"] {
		st, err := job.ParseState(name)
		if err != nil {
			problem(w, http.StatusBadRequest, err.Error())
			return
		}
		states = append(states, st)
	}
	reply(w, http.StatusOK, s.b.Jobs(states...))
}

func (s *server) get(w http.ResponseWriter, r *http.Request) {
	j, err := s.b.Job(job.ID(r.PathValue("id")))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, j)
}

func (s *server) cancel(w http.ResponseWriter, r *http.Request) {
	if err := s.b.Cancel(job.ID(r.PathValue("id"))); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) claim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Worker string `json:"worker"`
	}
	if !decode(w, r, &in) {
		return
	}
	task, ok, err := s.b.Claim(in.Worker)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	reply(w, http.StatusOK, task)
}

func (s *server) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in report
	if !decode(w, r, &in) {
		return
	}
	until, err := s.b.Heartbeat(job.ID(r.PathValue("id")), in.Token)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]time.Time{"expires": until})
}

func (s *server) complete(w http.ResponseWriter, r *http.Request) {
	var in report
	if !decode(w, r, &in) {
		return
	}
	if err := s.b.Complete(job.ID(r.PathValue("id")), in.Token, in.Result); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) fail(w http.ResponseWriter, r *http.Request) {
	var in report
	if !decode(w, r, &in) {
		return
	}
	if err := s.b.Fail(job.ID(r.PathValue("id")), in.Token, in.Error); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) leases(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, s.b.Leases())
}

func (s *server) stats(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, s.b.Stats())
}

func (s *server) reap(w http.ResponseWriter, r *http.Request) {
	n, err := s.b.Reap()
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]int{"expired": n})
}

// decode reads a JSON body into v, answering 400 itself when it cannot.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		problem(w, http.StatusRequestEntityTooLarge, "request body is too large")
		return false
	}
	if err := json.Unmarshal(body, v); err != nil {
		problem(w, http.StatusBadRequest, fmt.Sprintf("bad JSON body: %v", err))
		return false
	}
	return true
}

// fail answers with the status that matches a broker error.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		problem(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrLeaseLost), errors.Is(err, ErrFinished):
		problem(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrBadRequest):
		problem(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, job.ErrInvalid):
		problem(w, http.StatusUnprocessableEntity, err.Error())
	default:
		problem(w, http.StatusInternalServerError, err.Error())
	}
}

func problem(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}
