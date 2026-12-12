# Debian 12 (bookworm) slim, the 2026-11-23 build. Docker Hub registry API lookup
# (2026-12-12): GET auth.docker.io/token with service=registry.docker.io&scope=
# repository:library/debian:pull, then bearer GET registry-1.docker.io/v2/library/
# debian/manifests/bookworm-20261123-slim with OCI index Accept. Select linux/amd64;
# GET that manifest and SHA-256 its response bytes (same digest as bookworm-slim then).
FROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f
# Exact Debian package versions. Source: deb.debian.org/debian/dists/bookworm/main/
# binary-amd64/Packages.xz and security.debian.org/debian-security/dists/
# bookworm-security/main/binary-amd64/Packages.xz, retrieved 2026-12-12. libc6-dev
# must match the image's own libc6, so it follows that installed version exactly.
# gcc 12.2.0 is Debian 12's system compiler; make 4.3 and binutils 2.40 likewise.
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      gcc=4:12.2.0-3 gcc-12=12.2.0-14+deb12u1 cpp-12=12.2.0-14+deb12u1 \
      libgcc-12-dev=12.2.0-14+deb12u1 binutils=2.40-2 make=4.3-4.1 \
      patch=2.7.6-7+deb12u1 "libc6-dev=$(dpkg-query -W -f='${Version}' libc6)" && \
    rm -rf /var/lib/apt/lists/* && \
    gcc --version | head -1 && make --version | head -1 && patch --version | head -1
ENV TZ=UTC LC_ALL=C
# Build outside the grader: docker build --platform linux/amd64 -t modelpuddle-c-base:1 -f server/deploy/c-base.Dockerfile .
