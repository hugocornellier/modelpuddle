// Package download starts HTTP downloads that end when they stall, not after a
// fixed total time, so a large file on a slow but moving connection completes.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// StallTimeout ends a download that receives no bytes for this long. It is
// Ollama's value for model pulls (server/download.go downloadStallTimeout).
var StallTimeout = 30 * time.Second

// ErrStalled is wrapped by the error a stalled download returns.
var ErrStalled = errors.New("download stalled")

// Client has connect, TLS handshake and response header timeouts but no total
// timeout; Get bounds the body by StallTimeout instead.
func Client() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: transport}
}

// Get sends a GET with client. The request, and later the body, is canceled
// once StallTimeout passes with no response or no new body bytes. The caller
// closes the body.
func Get(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	stall := StallTimeout
	ctx, cancel := context.WithCancelCause(ctx)
	cause := fmt.Errorf("%w: no data received for %s", ErrStalled, stall)
	timer := time.AfterFunc(stall, func() { cancel(cause) })
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err == nil {
		var resp *http.Response
		if resp, err = client.Do(req); err == nil {
			resp.Body = &body{ReadCloser: resp.Body, ctx: ctx, cancel: cancel, timer: timer, stall: stall}
			return resp, nil
		}
	}
	timer.Stop()
	if errors.Is(context.Cause(ctx), ErrStalled) {
		err = context.Cause(ctx)
	}
	cancel(nil)
	return nil, err
}

type body struct {
	io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
	stall  time.Duration
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.timer.Reset(b.stall)
	}
	if err != nil && err != io.EOF && errors.Is(context.Cause(b.ctx), ErrStalled) {
		err = context.Cause(b.ctx)
	}
	return n, err
}

func (b *body) Close() error {
	b.timer.Stop()
	b.cancel(nil)
	return b.ReadCloser.Close()
}
