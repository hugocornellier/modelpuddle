// Command gatewayd runs the rate limiting gateway in front of one upstream.
//
//	gatewayd -config limits.json -upstream http://127.0.0.1:9000 -listen :8080
//
// The debug endpoint is served only on -debug-listen, never on the public
// listener.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	gateway "example.com/gateway/src"
)

func main() {
	configPath := flag.String("config", "limits.json", "JSON config file")
	upstream := flag.String("upstream", "", "upstream base URL, like http://127.0.0.1:9000")
	listen := flag.String("listen", ":8080", "public listen address")
	debugListen := flag.String("debug-listen", "127.0.0.1:8081", "listen address for "+gateway.DebugPath+" (empty to disable)")
	sweep := flag.Duration("sweep", time.Minute, "how often to drop full buckets")
	flag.Parse()

	data, err := os.ReadFile(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := gateway.ParseConfig(data)
	if err != nil {
		log.Fatal(err)
	}
	target, err := url.Parse(*upstream)
	if err != nil || target.Scheme == "" || target.Host == "" {
		log.Fatalf("-upstream %q: want an absolute URL", *upstream)
	}
	if *sweep <= 0 {
		log.Fatal("-sweep must be positive")
	}
	gw, err := gateway.New(gateway.Options{Config: cfg, Upstream: httputil.NewSingleHostReverseProxy(target)})
	if err != nil {
		log.Fatal(err)
	}

	public := &http.Server{Addr: *listen, Handler: hideDebug(gw), ReadHeaderTimeout: 10 * time.Second}
	servers := []*http.Server{public}
	if *debugListen != "" {
		servers = append(servers, &http.Server{Addr: *debugListen, Handler: gw, ReadHeaderTimeout: 10 * time.Second})
	}
	for _, s := range servers {
		go func(s *http.Server) {
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}(s)
	}
	log.Printf("gatewayd: %d rules, listening on %s, upstream %s", len(cfg.Rules), *listen, target)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(*sweep)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if n := gw.Sweep(); n > 0 {
				log.Printf("gatewayd: swept %d full buckets, %d live", n, gw.Buckets())
			}
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			for _, s := range servers {
				_ = s.Shutdown(shutdown)
			}
			cancel()
			return
		}
	}
}

// hideDebug answers 404 for the debug path on the public listener.
func hideDebug(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == gateway.DebugPath {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
