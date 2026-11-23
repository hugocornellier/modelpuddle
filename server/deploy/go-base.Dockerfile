# Go 1.27.3 was released 2026-10-19. The newer 1.27.4 (2026-11-10)
# is less than two weeks old on 2026-11-22. Release dates: go.dev/doc/devel/release.
# Docker Hub registry API lookup (2026-11-22): GET auth.docker.io/token with
# service=registry.docker.io&scope=repository:library/golang:pull, then bearer GET
# registry-1.docker.io/v2/library/golang/manifests/1.27.3-bookworm with OCI index
# Accept. Select linux/amd64; GET its manifest and SHA-256 the response bytes.
# This pins the platform manifest, not the multi-platform index.
FROM golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871
# Install only if absent. Pin the Debian package as well as the toolchain.
# SHA-256 source: deb.debian.org/debian/dists/bookworm/main/binary-amd64/Packages.xz
# Package: patch, Version: 2.7.6-7, retrieved 2026-11-22. No apt resolution.
RUN if ! command -v patch >/dev/null 2>&1; then \
      curl -fsSL https://deb.debian.org/debian/pool/main/p/patch/patch_2.7.6-7_amd64.deb -o /tmp/patch.deb && \
      echo '8c6d49b771530dbe26d7bd060582dc7d2b4eeb603a20789debc1ef4bbbc4ef67  /tmp/patch.deb' | sha256sum -c - && \
      dpkg -i /tmp/patch.deb && rm /tmp/patch.deb; \
    fi
ENV GOTOOLCHAIN=local GOFLAGS= GOPROXY=off GOSUMDB=off GO111MODULE=on CGO_ENABLED=0 TZ=UTC LC_ALL=C.UTF-8 GOENV=off GOWORK=off
# The wrapper copies this cache into a writable per-run temporary directory.
# Build the stdlib and its test support without executing standard library tests.
RUN GOCACHE=/usr/local/go/pkg/puddle-cache go build std && \
    GOCACHE=/usr/local/go/pkg/puddle-cache go test -exec /bin/true -count=1 -timeout=30s net/http/httptest testing && \
    chmod -R a+rX /usr/local/go/pkg/puddle-cache
# Build outside the grader: docker build --platform linux/amd64 -t modelpuddle-go-base:1 -f server/deploy/go-base.Dockerfile .
