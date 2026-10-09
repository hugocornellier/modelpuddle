# Base image for decompile challenge grading: Python 3, the pinned Unicorn emulator, g++ and
# patch. Built on the droplet outside the grader's sandbox (which has no network), tagged
# modelpuddle-decompile-base:1; challenge images build FROM it without pulling.
FROM python:3.12-slim
RUN apt-get update && apt-get install -y --no-install-recommends g++ patch && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir unicorn==2.1.4
