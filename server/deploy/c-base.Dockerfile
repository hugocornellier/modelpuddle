# Debian 12 (bookworm) slim, the 2026-11-23 build. Docker Hub registry API lookup
# (2026-12-12): GET auth.docker.io/token with service=registry.docker.io&scope=
# repository:library/debian:pull, then bearer GET registry-1.docker.io/v2/library/
# debian/manifests/bookworm-20261123-slim with OCI index Accept. Select linux/amd64;
# GET that manifest and SHA-256 its response bytes (same digest as bookworm-slim then).
FROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f
# apt reads the snapshot.debian.org archive this image was built from (the timestamp
# the image records in /etc/apt/sources.list.d/debian.sources), not the live mirror:
# the live bookworm-security moved libc-dev-bin past the image's libc6 2.36-9+deb12u14,
# so libc6-dev could not be installed. Every pin below is the version in that snapshot
# (apt-cache policy there, 2026-12-12); libc6-dev and libc-dev-bin match the image's libc6.
# gcc 12.2.0 is Debian 12's system compiler; make 4.3 and binutils 2.40 likewise.
RUN printf 'Types: deb\nURIs: http://snapshot.debian.org/archive/debian/20261123T000000Z\nSuites: bookworm bookworm-updates\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n\nTypes: deb\nURIs: http://snapshot.debian.org/archive/debian-security/20261123T000000Z\nSuites: bookworm-security\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n' \
      >/etc/apt/sources.list.d/debian.sources && \
    printf 'Acquire::Check-Valid-Until "false";\nAcquire::Retries "5";\n' >/etc/apt/apt.conf.d/99snapshot
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      gcc=4:12.2.0-3 gcc-12=12.2.0-14+deb12u1 cpp-12=12.2.0-14+deb12u1 \
      libgcc-12-dev=12.2.0-14+deb12u1 binutils=2.40-2 make=4.3-4.1 \
      patch=2.7.6-7 libc6-dev=2.36-9+deb12u14 libc-dev-bin=2.36-9+deb12u14 && \
    rm -rf /var/lib/apt/lists/* && \
    gcc --version | head -1 && make --version | head -1 && patch --version | head -1
ENV TZ=UTC LC_ALL=C
# Build outside the grader: docker build --platform linux/amd64 -t modelpuddle-c-base:1 -f server/deploy/c-base.Dockerfile .
