# CPython 3.12.12 was released 2025-10-09, more than two weeks before P4-03.
# Docker Hub registry API lookup (2026-11-22): GET auth.docker.io/token with
# service=registry.docker.io&scope=repository:library/python:pull, then bearer GET
# registry-1.docker.io/v2/library/python/manifests/3.12.12-slim with OCI index Accept.
# Select platform linux/amd64; GET that manifest and SHA-256 its response bytes.
# This is the platform manifest digest, not the multi-platform index digest.
FROM python:3.12.12-slim@sha256:42f1689d6d6b906c7e829f9d9ec38491550344ac9adc01e464ff9a08df1ffb48
# apt's patch is the sole unpinned input. It only applies the submitted diff with
# --fuzz=0 --batch; it is never imported or called by Python tests and cannot
# affect their verdict beyond patch application. No pip packages are installed.
# Build once outside grading: docker build --platform linux/amd64 -t modelpuddle-python-base:1 -f server/deploy/python-base.Dockerfile .
RUN apt-get update && apt-get install -y --no-install-recommends patch && rm -rf /var/lib/apt/lists/*
