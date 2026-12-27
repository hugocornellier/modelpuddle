# Applied on the droplet on 2026-12-01, offline (--network none), on top of the image publish built.
# modelpuddle-flutter-base:1 only holds pub-ready markers for flutter-001 and dart-001's manifests.
# dart-002's lock is identical to dart-001's, so its packages are already cached; only the
# root package name differs (daybook), and the runner matches the full pubspec text.
# docker tag IMAGE IMAGE-orig && docker build --network none --build-arg IMAGE=IMAGE-orig -t IMAGE -f this .
ARG IMAGE
FROM ${IMAGE}
USER root
COPY flutter-prepare.dart /prepare.dart
RUN cp -R /work/repo /tmp/prep && export HOME=/tmp/prep-home && mkdir -p "$HOME" && cd /tmp/prep && \
    flutter config --no-analytics && dart --disable-analytics && \
    flutter pub get --offline --enforce-lockfile && \
    dart /prepare.dart /tmp/prep /opt/flutter/.pub-ready-daybook && \
    cd / && rm -rf /tmp/prep /tmp/prep-home /prepare.dart && chmod a+r /opt/flutter/.pub-ready-daybook && \
    chmod -R a+rwX /opt/flutter/bin/cache /opt/flutter/pub-cache
USER 10001:10001
WORKDIR /work/repo
