// Package account connects local runs to a ModelPuddle server.
package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const DefaultServer = "https://modelpuddle.com"

var ErrNotSignedIn = errors.New("not signed in; run puddle login")
var ErrRevoked = errors.New("connection revoked; run puddle login again")
var ErrCancelled = errors.New("login cancelled")

// Identity is the account returned by GET /api/me.
type Identity struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Keychain stores one token per server origin. Implementations must never log tokens.
type Keychain interface {
	Get(server string) (string, error)
	Set(server, token string) error
	Delete(server string) error
}

// Client allows the CLI and tests to supply their own keychain and HTTP transport.
type Client struct {
	Keychain     Keychain
	HTTPClient   *http.Client
	OpenBrowser  func(string) error
	Output       io.Writer
	PollInterval time.Duration
}

// LoginOptions configures the top-level Login call. Zero fields use production defaults.
type LoginOptions struct {
	Server      string
	Keychain    Keychain
	HTTPClient  *http.Client
	OpenBrowser func(string) error
	Output      io.Writer
}

// ResolveServer applies --server, PUDDLE_SERVER, then the production default.
func ResolveServer(explicit string) (string, error) {
	if explicit == "" {
		explicit = os.Getenv("PUDDLE_SERVER")
	}
	if explicit == "" {
		explicit = DefaultServer
	}
	u, err := url.Parse(explicit)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("invalid server URL: use an http(s) origin without path")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// ServerBanner is empty for production and a visible DEV label otherwise.
func ServerBanner(server string) string {
	if server == DefaultServer {
		return ""
	}
	u, err := url.Parse(server)
	if err != nil {
		return "DEV " + server
	}
	return "DEV " + u.Host
}

// Login runs the five-minute loopback browser authorization flow.
func Login(ctx context.Context, opts LoginOptions) (Identity, error) {
	return (&Client{Keychain: opts.Keychain, HTTPClient: opts.HTTPClient, OpenBrowser: opts.OpenBrowser, Output: opts.Output}).Login(ctx, opts.Server)
}

// Logout removes this server's token from the platform keychain.
func Logout(server string) error { return (&Client{}).Logout(server) }

// WhoAmI fetches the current identity with the stored token.
func WhoAmI(ctx context.Context, server string) (Identity, error) {
	return (&Client{}).WhoAmI(ctx, server)
}

func (c *Client) keychain() Keychain {
	if c.Keychain != nil {
		return c.Keychain
	}
	return SecurityKeychain{}
}
func (c *Client) httpClient() *http.Client {
	if c.HTTPClient == nil {
		return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	copy := *c.HTTPClient
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}
func (c *Client) output() io.Writer {
	if c.Output != nil {
		return c.Output
	}
	return os.Stdout
}

func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func deviceLabel() string {
	s, err := os.Hostname()
	if err != nil || s == "" {
		return "puddle-cli"
	}
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 100 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "puddle-cli"
	}
	return b.String()
}
func browserOpen(link string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.Command(name, link).Start()
}

type callbackResult struct{ code, problem string }

func (c *Client) Login(ctx context.Context, server string) (Identity, error) {
	server, err := ResolveServer(server)
	if err != nil {
		return Identity{}, err
	}
	if runtime.GOOS != "darwin" && c.Keychain == nil {
		return Identity{}, ErrLinuxKeychain
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return Identity{}, fmt.Errorf("listen for login callback: %w", err)
	}
	defer listener.Close()
	state, err := randomURLSafe(32)
	if err != nil {
		return Identity{}, err
	}
	verifier, err := randomURLSafe(32)
	if err != nil {
		return Identity{}, err
	}
	hash := sha256.Sum256([]byte(verifier))
	port := listener.Addr().(*net.TCPAddr).Port
	link, err := url.Parse(server + "/cli/connect")
	if err != nil {
		return Identity{}, err
	}
	q := link.Query()
	q.Set("port", fmt.Sprint(port))
	q.Set("state", state)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(hash[:]))
	q.Set("label", deviceLabel())
	link.RawQuery = q.Encode()
	result := make(chan callbackResult, 1)
	handler := http.NewServeMux()
	handler.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(state)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, "Invalid login state. You can close this tab.")
			return
		}
		res := callbackResult{code: r.URL.Query().Get("code"), problem: r.URL.Query().Get("error")}
		if res.problem == "" && res.code == "" {
			res.problem = "missing authorization code"
		}
		io.WriteString(w, "<!doctype html><title>ModelPuddle</title><p>You can close this tab.</p>")
		select {
		case result <- res:
		default:
		}
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(listener)
	defer srv.Close()
	if banner := ServerBanner(server); banner != "" {
		fmt.Fprintln(c.output(), banner)
	}
	fmt.Fprintln(c.output(), "Open this URL to sign in:", link.String())
	opener := c.OpenBrowser
	if opener == nil {
		opener = browserOpen
	}
	_ = opener(link.String()) // The printed URL is the fallback.
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var response callbackResult
	select {
	case response = <-result:
	case <-waitCtx.Done():
		return Identity{}, fmt.Errorf("login callback: %w", waitCtx.Err())
	}
	if response.problem == "access_denied" {
		return Identity{}, ErrCancelled
	}
	if response.problem != "" {
		return Identity{}, fmt.Errorf("login callback: %s", response.problem)
	}
	requestBody, _ := json.Marshal(map[string]string{"code": response.code, "code_verifier": verifier})
	var tokenResponse struct {
		Token     string `json:"token"`
		TokenType string `json:"token_type"`
	}
	if err := c.request(ctx, server, http.MethodPost, "/api/cli/token", "", "application/json", strings.NewReader(string(requestBody)), &tokenResponse); err != nil {
		return Identity{}, err
	}
	if tokenResponse.Token == "" || tokenResponse.TokenType != "Bearer" {
		return Identity{}, errors.New("token exchange returned an invalid response")
	}
	if err := c.keychain().Set(server, tokenResponse.Token); err != nil {
		return Identity{}, fmt.Errorf("store login in keychain: %w", err)
	}
	identity, err := c.WhoAmI(ctx, server)
	if err != nil {
		return Identity{}, err
	}
	fmt.Fprintf(c.output(), "Signed in to %s as %s (%s)\n", server, identity.Name, identity.Email)
	return identity, nil
}

func (c *Client) Logout(server string) error {
	server, err := ResolveServer(server)
	if err != nil {
		return err
	}
	if err := c.keychain().Delete(server); err != nil {
		return err
	}
	fmt.Fprintf(c.output(), "Signed out of %s. You can revoke this connection at %s/settings/cli.\n", server, server)
	return nil
}

func (c *Client) WhoAmI(ctx context.Context, server string) (Identity, error) {
	server, err := ResolveServer(server)
	if err != nil {
		return Identity{}, err
	}
	token, err := c.keychain().Get(server)
	if err != nil {
		return Identity{}, err
	}
	if token == "" {
		return Identity{}, ErrNotSignedIn
	}
	var id Identity
	if err := c.request(ctx, server, http.MethodGet, "/api/me", token, "", nil, &id); err != nil {
		return Identity{}, err
	}
	return id, nil
}

type apiError struct {
	Error struct{ Code, Message string } `json:"error"`
}

// ServerError is a non-2xx answer from the server, with its error code when it sent one.
type ServerError struct {
	Status        int
	Code, Message string
}

func (e *ServerError) Error() string {
	switch {
	case e.Message != "":
		return fmt.Sprintf("server rejected request (%s): %s", e.Code, e.Message)
	case e.Code != "":
		return fmt.Sprintf("server rejected request: %s", e.Code)
	}
	return fmt.Sprintf("server returned HTTP %d", e.Status)
}

func (c *Client) request(ctx context.Context, server, method, path, token, contentType string, body io.Reader, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, server+path, body)
	if err != nil {
		return fmt.Errorf("make server request: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("network failure: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read server response: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrRevoked
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem apiError
		_ = json.Unmarshal(data, &problem)
		message := problem.Error.Message
		if token != "" {
			message = strings.ReplaceAll(message, token, "[redacted]")
		}
		return &ServerError{Status: resp.StatusCode, Code: problem.Error.Code, Message: message}
	}
	if result != nil && json.Unmarshal(data, result) != nil {
		return errors.New("invalid server response")
	}
	return nil
}
