# Rust 1.100.1 (channel date 2026-11-27, rustc "1.100.1 (20ddd0171 2026-11-25)") is
# more than two weeks old on 2026-12-12. Official standalone component tarballs.
# SHA-256 source: static.rust-lang.org/dist/channel-rust-1.100.1.toml (its own
# SHA-256, 5b7037aed7436905b9c8ebc5af92554df9e045408a294a8f08f216ff7687d273, matches
# channel-rust-1.100.1.toml.sha256), [pkg.<component>.target.x86_64-unknown-linux-gnu]
# hash fields, retrieved 2026-12-12. No rustup, no crates, no registry index.
# Debian base digest: see c-base.Dockerfile (same lookup, 2026-12-12).
FROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f AS fetch
# apt reads this image's own snapshot.debian.org archive, as in c-base.Dockerfile.
RUN printf 'Types: deb\nURIs: http://snapshot.debian.org/archive/debian/20261123T000000Z\nSuites: bookworm bookworm-updates\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n\nTypes: deb\nURIs: http://snapshot.debian.org/archive/debian-security/20261123T000000Z\nSuites: bookworm-security\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n' \
      >/etc/apt/sources.list.d/debian.sources && \
    printf 'Acquire::Check-Valid-Until "false";\nAcquire::Retries "5";\n' >/etc/apt/apt.conf.d/99snapshot
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
WORKDIR /fetch
RUN set -eu; \
    base=https://static.rust-lang.org/dist/2026-11-27; \
    for c in rustc cargo rust-std; do \
      curl -fsSL --retry 3 "$base/$c-1.100.1-x86_64-unknown-linux-gnu.tar.gz" -o "$c.tar.gz"; \
    done; \
    printf '%s\n' \
      '11c38d8d8e935a7ad871227d51053eb7f8d0a9e3c998b6f500d7ad35eb4120d9  rustc.tar.gz' \
      '965d154ea193f8f446482b627bf636690923ea05acebc95a54ffc9545065ed96  cargo.tar.gz' \
      'ceaa1fd4662ec04a1d3008f3d4bfe9f781773ae6e25eedb3419b348a72a9db40  rust-std.tar.gz' | sha256sum -c -; \
    for c in rustc cargo rust-std; do \
      mkdir "$c" && tar -xzf "$c.tar.gz" -C "$c" --strip-components=1 && \
      bash "$c/install.sh" --prefix=/usr/local/rust --disable-ldconfig; \
    done; \
    rm -rf /usr/local/rust/share/doc /usr/local/rust/share/man
# The final image holds only the toolchain plus the system linker (rustc links with cc).
FROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f
# The image's own snapshot and exact versions, as in c-base.Dockerfile.
RUN printf 'Types: deb\nURIs: http://snapshot.debian.org/archive/debian/20261123T000000Z\nSuites: bookworm bookworm-updates\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n\nTypes: deb\nURIs: http://snapshot.debian.org/archive/debian-security/20261123T000000Z\nSuites: bookworm-security\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n' \
      >/etc/apt/sources.list.d/debian.sources && \
    printf 'Acquire::Check-Valid-Until "false";\nAcquire::Retries "5";\n' >/etc/apt/apt.conf.d/99snapshot
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      gcc=4:12.2.0-3 gcc-12=12.2.0-14+deb12u1 cpp-12=12.2.0-14+deb12u1 \
      libgcc-12-dev=12.2.0-14+deb12u1 binutils=2.40-2 \
      patch=2.7.6-7 libc6-dev=2.36-9+deb12u14 libc-dev-bin=2.36-9+deb12u14 && \
    rm -rf /var/lib/apt/lists/*
COPY --from=fetch /usr/local/rust /usr/local/rust
ENV PATH=/usr/local/rust/bin:$PATH CARGO_NET_OFFLINE=true CARGO_TERM_COLOR=never TZ=UTC LC_ALL=C
RUN rustc --version && cargo --version && \
    rustc --version | grep -q '^rustc 1\.100\.1 (' && cargo --version | grep -q '^cargo 1\.100\.1 ('
# Build outside the grader: docker build --platform linux/amd64 -t modelpuddle-rust-base:1 -f server/deploy/rust-base.Dockerfile .
