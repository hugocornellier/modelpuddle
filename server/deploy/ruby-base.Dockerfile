# Ruby 4.0.9 (ruby-4.0.9.tar.gz dated 2026-10-23) is more than two weeks old on
# 2026-12-12. Its bundled gems include minitest 6.0.0, so no gem is installed.
# Docker Hub registry API lookup (2026-12-12): GET auth.docker.io/token with
# service=registry.docker.io&scope=repository:library/ruby:pull, then bearer GET
# registry-1.docker.io/v2/library/ruby/manifests/4.0.9-slim-bookworm with OCI index
# Accept. Select linux/amd64; GET that manifest and SHA-256 its response bytes.
# This pins the platform manifest, not the multi-platform index.
FROM ruby:4.0.9-slim-bookworm@sha256:137ba78df0816cde1a7a0e595cdb9bc91d3bfdd9259917c5edafdcc833c52f5f
# patch is the only added package. apt reads the snapshot.debian.org archive this image
# was built from (the timestamp it records in /etc/apt/sources.list.d/debian.sources), and
# patch is pinned to the version in that snapshot (apt-cache policy there, 2026-12-12).
# It only applies the submitted diff with --fuzz=0 --batch.
RUN printf 'Types: deb\nURIs: http://snapshot.debian.org/archive/debian/20261104T212339Z\nSuites: bookworm bookworm-updates\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n\nTypes: deb\nURIs: http://snapshot.debian.org/archive/debian-security/20261104T212339Z\nSuites: bookworm-security\nComponents: main\nSigned-By: /usr/share/keyrings/debian-archive-keyring.gpg\n' \
      >/etc/apt/sources.list.d/debian.sources && \
    printf 'Acquire::Check-Valid-Until "false";\nAcquire::Retries "5";\n' >/etc/apt/apt.conf.d/99snapshot
RUN apt-get update && apt-get install -y --no-install-recommends patch=2.7.6-7 && \
    rm -rf /var/lib/apt/lists/*
ENV TZ=UTC LC_ALL=C.UTF-8
RUN ruby -e 'abort "wrong Ruby" unless RUBY_VERSION == "4.0.9"; gem "minitest", "= 6.0.0"; require "minitest"; require "json"; puts RUBY_DESCRIPTION, Minitest::VERSION'
# Build outside the grader: docker build --platform linux/amd64 -t modelpuddle-ruby-base:1 -f server/deploy/ruby-base.Dockerfile .
