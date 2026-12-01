package worker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	jobq "example.com/jobq/src"
	"example.com/jobq/src/job"
)

// HTTPClient talks to a jobqd over its HTTP API.
type HTTPClient struct {
	Base string // e.g. "http://127.0.0.1:7420"
	HTTP *http.Client
}

func (c *HTTPClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// do sends body as JSON and decodes a JSON answer into out. It maps the
// broker's 404 and 409 answers back to its errors.
func (c *HTTPClient) do(method, path string, body, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.Base, "/")+path, rd)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 300 {
		var p struct {
			Error string `json:"error"`
		}
		json.Unmarshal(data, &p)
		switch resp.StatusCode {
		case http.StatusNotFound:
			return resp.StatusCode, fmt.Errorf("%w: %s", jobq.ErrNotFound, p.Error)
		case http.StatusConflict:
			return resp.StatusCode, fmt.Errorf("%w: %s", jobq.ErrLeaseLost, p.Error)
		}
		return resp.StatusCode, fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, p.Error)
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: bad answer: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

func jobPath(id job.ID, action string) string {
	return "/jobs/" + url.PathEscape(string(id)) + "/" + action
}

// Claim asks for a task.
func (c *HTTPClient) Claim(worker string) (jobq.Task, bool, error) {
	var t jobq.Task
	status, err := c.do(http.MethodPost, "/claim", map[string]string{"worker": worker}, &t)
	if err != nil {
		return jobq.Task{}, false, err
	}
	return t, status == http.StatusOK, nil
}

// Heartbeat renews a lease.
func (c *HTTPClient) Heartbeat(id job.ID, token string) (time.Time, error) {
	var out struct {
		Expires time.Time `json:"expires"`
	}
	_, err := c.do(http.MethodPost, jobPath(id, "heartbeat"), map[string]string{"token": token}, &out)
	return out.Expires, err
}

// Complete reports a result.
func (c *HTTPClient) Complete(id job.ID, token, result string) error {
	_, err := c.do(http.MethodPost, jobPath(id, "complete"), map[string]string{"token": token, "result": result}, nil)
	return err
}

// Fail reports a failed attempt.
func (c *HTTPClient) Fail(id job.ID, token, reason string) error {
	_, err := c.do(http.MethodPost, jobPath(id, "fail"), map[string]string{"token": token, "error": reason}, nil)
	return err
}

// Submit adds a job; it is here for the command-line client.
func (c *HTTPClient) Submit(spec job.Spec) (job.ID, error) {
	var out struct {
		ID job.ID `json:"id"`
	}
	_, err := c.do(http.MethodPost, "/jobs", spec, &out)
	return out.ID, err
}
