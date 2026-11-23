# Docker Hub registry API lookup, 2026-11-22: GET auth.docker.io/token with
# service=registry.docker.io&scope=repository:library/debian:pull, then bearer GET
# registry-1.docker.io/v2/library/debian/manifests/bookworm-slim with OCI index Accept.
# Select linux/amd64, GET its manifest, SHA-256 the response bytes:
# c67e92c8099ba22853ab4cfda7cfb494d253d6012ca82dee98ba8976772af018.
FROM scratch AS downloads
# Debian bookworm Packages.xz, retrieved 2026-11-22. Exact dependency closure:
# curl git xz-utils unzip ca-certificates patch libstdc++6.
# The headless flutter_tester ELF needs only glibc, not GTK/X11/Mesa.
# No apt dependency resolution. Each URL has its compiled SHA-256.
# ca-certificates 20230311+deb12u1
ADD --checksum=sha256:0d5f444f594e48c1e16a41d8fc628a09b24c658916a1274025c2330f2a802bed https://deb.debian.org/debian/pool/main/c/ca-certificates/ca-certificates_20230311+deb12u1_all.deb /pkgs/ca-certificates.deb
# curl 7.88.1-10+deb12u15
ADD --checksum=sha256:0dd9b6bf7a0bd11af2d68a52ec44c2a223fa7c11f9104c36ce1047e1137d4a8f https://deb.debian.org/debian/pool/main/c/curl/curl_7.88.1-10+deb12u15_amd64.deb /pkgs/curl.deb
# debconf 1.5.82
ADD --checksum=sha256:74ab14194a3762b2fc717917dcfda42929ab98e3c59295a063344dc551cd7cc8 https://deb.debian.org/debian/pool/main/d/debconf/debconf_1.5.82_all.deb /pkgs/debconf.deb
# dpkg 1.21.23
ADD --checksum=sha256:f89e9f8d1a4a50ade44be3ed59a6ec55460fce205d2f8520c5c492137c5b609b https://deb.debian.org/debian/pool/main/d/dpkg/dpkg_1.21.23_amd64.deb /pkgs/dpkg.deb
# gcc-12-base 12.2.0-14+deb12u1
ADD --checksum=sha256:1896a2aacf4ad681ff5eacc24a5b0ca4d5d9c9b9c9e4b6de5197bc1e116ea619 https://deb.debian.org/debian/pool/main/g/gcc-12/gcc-12-base_12.2.0-14+deb12u1_amd64.deb /pkgs/gcc-12-base.deb
# git 1:2.39.5-0+deb12u3
ADD --checksum=sha256:637a85ddd6247fab13bdd0592f2f39aff04ce4dbf0655d3ab553ac359a38ce6f https://deb.debian.org/debian/pool/main/g/git/git_2.39.5-0+deb12u3_amd64.deb /pkgs/git.deb
# git-man 1:2.39.5-0+deb12u3
ADD --checksum=sha256:904dbd8dbc3db34c6780fb0abfe35816d4a90a490126ef0a055a77a0c5dcab82 https://deb.debian.org/debian/pool/main/g/git/git-man_2.39.5-0+deb12u3_all.deb /pkgs/git-man.deb
# libacl1 2.3.1-3
ADD --checksum=sha256:8be9df5795114bfe90e2be3d208ef47a5edd3fc7b3e20d387a597486d444e5e2 https://deb.debian.org/debian/pool/main/a/acl/libacl1_2.3.1-3_amd64.deb /pkgs/libacl1.deb
# libbrotli1 1.0.9-2+b6
ADD --checksum=sha256:563b4caec1aa5e876bd3355b36e7a38e1484baf5a293b48d1e8bd22db786e4d7 https://deb.debian.org/debian/pool/main/b/brotli/libbrotli1_1.0.9-2+b6_amd64.deb /pkgs/libbrotli1.deb
# libbz2-1.0 1.0.8-5+b1
ADD --checksum=sha256:54149da3f44b22d523b26b692033b84503d822cc5122fed606ea69cc83ca5aeb https://deb.debian.org/debian/pool/main/b/bzip2/libbz2-1.0_1.0.8-5+b1_amd64.deb /pkgs/libbz2-1.0.deb
# libc6 2.36-9+deb12u14
ADD --checksum=sha256:ba4f88f73dbc3ae9055f3c20f4523bfdbaf1ad13ff95e258924f77d20b4fbedf https://deb.debian.org/debian/pool/main/g/glibc/libc6_2.36-9+deb12u14_amd64.deb /pkgs/libc6.deb
# libcom-err2 1.47.0-2+b2
ADD --checksum=sha256:a2bac7015e78fbc0c504df3e441f3a22292f1d2d77f9ccda760057f3690e22f2 https://deb.debian.org/debian/pool/main/e/e2fsprogs/libcom-err2_1.47.0-2+b2_amd64.deb /pkgs/libcom-err2.deb
# libcrypt1 1:4.4.33-2
ADD --checksum=sha256:f5f60a5cdfd4e4eaa9438ade5078a57741a7a78d659fcb0c701204f523e8bd29 https://deb.debian.org/debian/pool/main/libx/libxcrypt/libcrypt1_4.4.33-2_amd64.deb /pkgs/libcrypt1.deb
# libcurl3-gnutls 7.88.1-10+deb12u15
ADD --checksum=sha256:bf430ecf80f7808704e0187cddc582fd57fc98789ea356d4797651edad387ef3 https://deb.debian.org/debian/pool/main/c/curl/libcurl3-gnutls_7.88.1-10+deb12u15_amd64.deb /pkgs/libcurl3-gnutls.deb
# libcurl4 7.88.1-10+deb12u15
ADD --checksum=sha256:3042904de01f9c4fbdcf1452b8f81abedcf2b015f9b9deba109063322b5bd68b https://deb.debian.org/debian/pool/main/c/curl/libcurl4_7.88.1-10+deb12u15_amd64.deb /pkgs/libcurl4.deb
# libdb5.3 5.3.28+dfsg2-1
ADD --checksum=sha256:7dc5127b8dd0da80e992ba594954c005ae4359d839a24eb65d0d8129b5235c84 https://deb.debian.org/debian/pool/main/d/db5.3/libdb5.3_5.3.28+dfsg2-1_amd64.deb /pkgs/libdb5.3.deb
# liberror-perl 0.17029-2
ADD --checksum=sha256:5a466348531b9c38c8e5ccb18c231f27a98b9fdab61b37ea22592553de5d2ced https://deb.debian.org/debian/pool/main/libe/liberror-perl/liberror-perl_0.17029-2_all.deb /pkgs/liberror-perl.deb
# libexpat1 2.5.0-1+deb12u2
ADD --checksum=sha256:2255e62fc22a86d2c544b8a3f516da9aee19383ad5742722ab4ce7f66a30dbc8 https://deb.debian.org/debian/pool/main/e/expat/libexpat1_2.5.0-1+deb12u2_amd64.deb /pkgs/libexpat1.deb
# libffi8 3.4.4-1
ADD --checksum=sha256:6d9f6c25c30efccce6d4bceaa48ea86c329a3432abb360a141f76ac223a4c34a https://deb.debian.org/debian/pool/main/libf/libffi/libffi8_3.4.4-1_amd64.deb /pkgs/libffi8.deb
# libgcc-s1 12.2.0-14+deb12u1
ADD --checksum=sha256:3016e62cb4b7cd8038822870601f5ed131befe942774d0f745622cc77d8a88f7 https://deb.debian.org/debian/pool/main/g/gcc-12/libgcc-s1_12.2.0-14+deb12u1_amd64.deb /pkgs/libgcc-s1.deb
# libgdbm-compat4 1.23-3
ADD --checksum=sha256:4af36a590b68d415a78d9238b932b6a4579f515ec8a8016597498acff5b515a4 https://deb.debian.org/debian/pool/main/g/gdbm/libgdbm-compat4_1.23-3_amd64.deb /pkgs/libgdbm-compat4.deb
# libgdbm6 1.23-3
ADD --checksum=sha256:95fe4a1336532450e67bd067892f46eaa484139919ea8d067a9ffcbf5a4bf883 https://deb.debian.org/debian/pool/main/g/gdbm/libgdbm6_1.23-3_amd64.deb /pkgs/libgdbm6.deb
# libgmp10 2:6.2.1+dfsg1-1.1
ADD --checksum=sha256:187aedef2ed763f425c1e523753b9719677633c7eede660401739e9c893482bd https://deb.debian.org/debian/pool/main/g/gmp/libgmp10_6.2.1+dfsg1-1.1_amd64.deb /pkgs/libgmp10.deb
# libgnutls30 3.7.9-2+deb12u7
ADD --checksum=sha256:30abec8c824feb1d2d7e9000a34083cccd19d139625e1b21547e3ac53b922f8e https://deb.debian.org/debian/pool/main/g/gnutls28/libgnutls30_3.7.9-2+deb12u7_amd64.deb /pkgs/libgnutls30.deb
# libgssapi-krb5-2 1.20.1-2+deb12u5
ADD --checksum=sha256:d8b87aea91b956b416c01a28c44ff6228315ae3b73de40acddac3dc5043607d2 https://deb.debian.org/debian/pool/main/k/krb5/libgssapi-krb5-2_1.20.1-2+deb12u5_amd64.deb /pkgs/libgssapi-krb5-2.deb
# libhogweed6 3.8.1-2
ADD --checksum=sha256:ed8185c28b2cb519744a5a462dcd720d3b332c9b88a1d0002eac06dc8550cb94 https://deb.debian.org/debian/pool/main/n/nettle/libhogweed6_3.8.1-2_amd64.deb /pkgs/libhogweed6.deb
# libidn2-0 2.3.3-1+b1
ADD --checksum=sha256:d50716d5824083d667427817d506b45d3f59dc77e1ca52de000f3f62d4918afa https://deb.debian.org/debian/pool/main/libi/libidn2/libidn2-0_2.3.3-1+b1_amd64.deb /pkgs/libidn2-0.deb
# libk5crypto3 1.20.1-2+deb12u5
ADD --checksum=sha256:7b6e47d15c5c9cdcd456137533d8308aeba608a54cec73b28bd59bfc4b54cf06 https://deb.debian.org/debian/pool/main/k/krb5/libk5crypto3_1.20.1-2+deb12u5_amd64.deb /pkgs/libk5crypto3.deb
# libkeyutils1 1.6.3-2
ADD --checksum=sha256:cfac89e6a7a54ff3c6a4f843310e25efeddaa771baeae470bd98bd588c373563 https://deb.debian.org/debian/pool/main/k/keyutils/libkeyutils1_1.6.3-2_amd64.deb /pkgs/libkeyutils1.deb
# libkrb5-3 1.20.1-2+deb12u5
ADD --checksum=sha256:c90801be09701af221b54dd502a59cb378b7284ff31e480738baca317d2f7653 https://deb.debian.org/debian/pool/main/k/krb5/libkrb5-3_1.20.1-2+deb12u5_amd64.deb /pkgs/libkrb5-3.deb
# libkrb5support0 1.20.1-2+deb12u5
ADD --checksum=sha256:8b9c05f2d8d461a10d657b118f572af5bf8fd6c8f93dcef81e852c5ab0f428ab https://deb.debian.org/debian/pool/main/k/krb5/libkrb5support0_1.20.1-2+deb12u5_amd64.deb /pkgs/libkrb5support0.deb
# libldap-2.5-0 2.5.13+dfsg-5
ADD --checksum=sha256:4b6c30f6554149c594628d945edc6003f0eea8d0cc1341638c0e71375db147ed https://deb.debian.org/debian/pool/main/o/openldap/libldap-2.5-0_2.5.13+dfsg-5_amd64.deb /pkgs/libldap-2.5-0.deb
# liblzma5 5.4.1-1+deb12u1
ADD --checksum=sha256:f96d8876b53ec89d76a992bc199679b818cf518225a768954d9451fb556a4eb7 https://deb.debian.org/debian/pool/main/x/xz-utils/liblzma5_5.4.1-1+deb12u1_amd64.deb /pkgs/liblzma5.deb
# libmd0 1.0.4-2
ADD --checksum=sha256:03539fd30c509e27101d13a56e52eda9062bdf1aefe337c07ab56def25a13eab https://deb.debian.org/debian/pool/main/libm/libmd/libmd0_1.0.4-2_amd64.deb /pkgs/libmd0.deb
# libnettle8 3.8.1-2
ADD --checksum=sha256:45922e6e289ffd92f0f92d2bb9159e84236ff202d552a461bf10e5335b3f0261 https://deb.debian.org/debian/pool/main/n/nettle/libnettle8_3.8.1-2_amd64.deb /pkgs/libnettle8.deb
# libnghttp2-14 1.52.0-1+deb12u3
ADD --checksum=sha256:5a5736cee57e51c1baed869979e6ecdbc6495e939e33203d6cfe3b6e5a149e3f https://deb.debian.org/debian/pool/main/n/nghttp2/libnghttp2-14_1.52.0-1+deb12u3_amd64.deb /pkgs/libnghttp2-14.deb
# libp11-kit0 0.24.1-2
ADD --checksum=sha256:251330faddbf013f060fcdb41f4b0c037c8a6e89ba7c09b04bfcc4e3f0807b22 https://deb.debian.org/debian/pool/main/p/p11-kit/libp11-kit0_0.24.1-2_amd64.deb /pkgs/libp11-kit0.deb
# libpcre2-8-0 10.42-1
ADD --checksum=sha256:030db54f4d76cdfe2bf0e8eb5f9efea0233ab3c7aa942d672c7b63b52dbaf935 https://deb.debian.org/debian/pool/main/p/pcre2/libpcre2-8-0_10.42-1_amd64.deb /pkgs/libpcre2-8-0.deb
# libperl5.36 5.36.0-7+deb12u3
ADD --checksum=sha256:591903643119c7e1735011369287976eccab1d79b1d2f210760e2138d0a3aa46 https://deb.debian.org/debian/pool/main/p/perl/libperl5.36_5.36.0-7+deb12u3_amd64.deb /pkgs/libperl5.36.deb
# libpsl5 0.21.2-1
ADD --checksum=sha256:4f0d35610204e4e754b057748719744114621f2f6f4202d846c314860a981afb https://deb.debian.org/debian/pool/main/libp/libpsl/libpsl5_0.21.2-1_amd64.deb /pkgs/libpsl5.deb
# librtmp1 2.4+20151223.gitfa8646d.1-2+b2
ADD --checksum=sha256:e1f69020dc2c466e421ec6a58406b643be8b5c382abf0f8989011c1d3df91c87 https://deb.debian.org/debian/pool/main/r/rtmpdump/librtmp1_2.4+20151223.gitfa8646d.1-2+b2_amd64.deb /pkgs/librtmp1.deb
# libsasl2-2 2.1.28+dfsg-10
ADD --checksum=sha256:11ee190ad39f8d7af441d2c8347388b9449434c73acc67b4b372445ac4152efa https://deb.debian.org/debian/pool/main/c/cyrus-sasl2/libsasl2-2_2.1.28+dfsg-10_amd64.deb /pkgs/libsasl2-2.deb
# libsasl2-modules-db 2.1.28+dfsg-10
ADD --checksum=sha256:3ac4fd6cbe3b3b06e68d24b931bf3eb9385b42f15604a37ed25310e948ca0ee6 https://deb.debian.org/debian/pool/main/c/cyrus-sasl2/libsasl2-modules-db_2.1.28+dfsg-10_amd64.deb /pkgs/libsasl2-modules-db.deb
# libselinux1 3.4-1+b6
ADD --checksum=sha256:2b07f5287b9105f40158b56e4d70cc1652dac56a408f3507b4ab3d061eed425f https://deb.debian.org/debian/pool/main/libs/libselinux/libselinux1_3.4-1+b6_amd64.deb /pkgs/libselinux1.deb
# libssh2-1 1.10.0-3+b1
ADD --checksum=sha256:d20a3ee34fa84ad8bd381e8be6e9c2c2ea32347cff5e1169c10e978d43f54f24 https://deb.debian.org/debian/pool/main/libs/libssh2/libssh2-1_1.10.0-3+b1_amd64.deb /pkgs/libssh2-1.deb
# libssl3 3.0.20-1~deb12u2
ADD --checksum=sha256:89be24b41bff568ee6e7caf5680a3d808e80315ed92e407056ce0fa7a5bda025 https://deb.debian.org/debian/pool/main/o/openssl/libssl3_3.0.20-1~deb12u2_amd64.deb /pkgs/libssl3.deb
# libstdc++6 12.2.0-14+deb12u1
ADD --checksum=sha256:5cd3171216d4ab0fc911cfe9c35509bf2dd8f47761c43b7f6a4296701551a24d https://deb.debian.org/debian/pool/main/g/gcc-12/libstdc++6_12.2.0-14+deb12u1_amd64.deb /pkgs/libstdc++6.deb
# libtasn1-6 4.19.0-2+deb12u1
ADD --checksum=sha256:2c27c613b69be248d09432839ea3d3382f6ee27fabaa65987aa2d884cd00afda https://deb.debian.org/debian/pool/main/libt/libtasn1-6/libtasn1-6_4.19.0-2+deb12u1_amd64.deb /pkgs/libtasn1-6.deb
# libunistring2 1.0-2
ADD --checksum=sha256:d466bbfe011d764d793c1d9d777cad9c7cf65b938e11598f27408171ad95a951 https://deb.debian.org/debian/pool/main/libu/libunistring/libunistring2_1.0-2_amd64.deb /pkgs/libunistring2.deb
# libzstd1 1.5.4+dfsg2-5
ADD --checksum=sha256:6315b5ac38b724a710fb96bf1042019398cb656718b1522279a5185ed39318fa https://deb.debian.org/debian/pool/main/libz/libzstd/libzstd1_1.5.4+dfsg2-5_amd64.deb /pkgs/libzstd1.deb
# openssl 3.0.20-1~deb12u2
ADD --checksum=sha256:4d218561dc838de081de97f54584c4a29e77e26c7ed9fe3440d776d8e6071bf9 https://deb.debian.org/debian/pool/main/o/openssl/openssl_3.0.20-1~deb12u2_amd64.deb /pkgs/openssl.deb
# patch 2.7.6-7
ADD --checksum=sha256:8c6d49b771530dbe26d7bd060582dc7d2b4eeb603a20789debc1ef4bbbc4ef67 https://deb.debian.org/debian/pool/main/p/patch/patch_2.7.6-7_amd64.deb /pkgs/patch.deb
# perl 5.36.0-7+deb12u3
ADD --checksum=sha256:afa50ec7d9b1a407cd0187dae033644ef13578d4f3792435e0c41b962ffec0c4 https://deb.debian.org/debian/pool/main/p/perl/perl_5.36.0-7+deb12u3_amd64.deb /pkgs/perl.deb
# perl-base 5.36.0-7+deb12u3
ADD --checksum=sha256:8ec874926e211807cde71e1b0a2311d2534ab3539dffcb2c8553633f542efc1a https://deb.debian.org/debian/pool/main/p/perl/perl-base_5.36.0-7+deb12u3_amd64.deb /pkgs/perl-base.deb
# perl-modules-5.36 5.36.0-7+deb12u3
ADD --checksum=sha256:3d237ccb1ea32727b6573d43c67d78337aa928a81148d36cef54b369a07c240a https://deb.debian.org/debian/pool/main/p/perl/perl-modules-5.36_5.36.0-7+deb12u3_all.deb /pkgs/perl-modules-5.36.deb
# tar 1.34+dfsg-1.2+deb12u1
ADD --checksum=sha256:24fb92e98c2969171f81a8b589263d705f6b1670f95d121cd74c810d4605acc3 https://deb.debian.org/debian/pool/main/t/tar/tar_1.34+dfsg-1.2+deb12u1_amd64.deb /pkgs/tar.deb
# unzip 6.0-28
ADD --checksum=sha256:b3d9529c34382cc8d2e6cc8299a18536504edbc284b9133ffbe522704865068e https://deb.debian.org/debian/pool/main/u/unzip/unzip_6.0-28_amd64.deb /pkgs/unzip.deb
# xz-utils 5.4.1-1+deb12u1
ADD --checksum=sha256:cc6dc501e0c06be3f89e9a7f8dfd7a97f92aadfd9daa60fad19b90d6a5558b80 https://deb.debian.org/debian/pool/main/x/xz-utils/xz-utils_5.4.1-1+deb12u1_amd64.deb /pkgs/xz-utils.deb
# zlib1g 1:1.2.13.dfsg-1
ADD --checksum=sha256:d7dd1d1411fedf27f5e27650a6eff20ef294077b568f4c8c5e51466dc7c08ce4 https://deb.debian.org/debian/pool/main/z/zlib/zlib1g_1.2.13.dfsg-1_amd64.deb /pkgs/zlib1g.deb
# Official releases_linux.json: Flutter 3.47.9, Dart 3.13.7, 2026-10-29.
ADD --checksum=sha256:25ed8c3c29d51a7353f2a944310b478af8214920639524b19c50a19e6c044c5a https://storage.googleapis.com/flutter_infra_release/releases/stable/linux/flutter_linux_3.47.9-stable.tar.xz /flutter.tar.xz
FROM debian:bookworm-slim@sha256:c67e92c8099ba22853ab4cfda7cfb494d253d6012ca82dee98ba8976772af018
# Download stage is mounted, so compressed archives are not retained in layers.
RUN --mount=from=downloads,source=/pkgs,target=/pkgs DEBIAN_FRONTEND=noninteractive dpkg -i /pkgs/*.deb
ENV PATH=/opt/flutter/bin:$PATH PUB_CACHE=/opt/flutter/pub-cache FLUTTER_SUPPRESS_ANALYTICS=true CI=true TZ=UTC LC_ALL=C.UTF-8
COPY server/deploy/flutter-prepare.dart /prepare.dart
COPY challenges/flutter-001/repo/ /warm/flutter/
COPY challenges/dart-001/repo/ /warm/dart/
# Public tests only. The stub may fail assertions; require a real machine report.
COPY challenges/flutter-001/tests/public/ /warm/flutter/test/
COPY challenges/dart-001/tests/public/ /warm/dart/test/
# All SDK and cache mutations stay in this layer, including chmod for UID 10001.
# Both release archives already contain Dart, flutter_tester, ICU and SDK stamps.
RUN --mount=from=downloads,source=/flutter.tar.xz,target=/flutter.tar.xz \
    mkdir -p /opt /warm/home && tar -xJf /flutter.tar.xz -C /opt && \
    export HOME=/warm/home FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9 && \
    flutter config --no-analytics && dart --disable-analytics && flutter --version && \
    flutter precache --universal --no-linux --no-android --no-ios --no-web --no-macos --no-windows --no-fuchsia && \
    for repo in /warm/flutter /warm/dart; do \
      cd "$repo" && export HOME="$repo/.home" && mkdir -p "$HOME" && \
      flutter config --no-analytics && dart --disable-analytics && flutter pub get --enforce-lockfile && \
      dart /prepare.dart "$repo" "/opt/flutter/.pub-ready-$(basename "$repo")" && \
      (PUB_HOSTED_URL=http://127.0.0.1:9 timeout 120s flutter test --no-pub --machine --concurrency=1 --timeout=10s > /warm/events || test "$?" = 1) && \
      if [ "$repo" = /warm/flutter ]; then package=shopping_list; passed=0; else package=clip_duration; passed=1; fi && \
      dart /prepare.dart --check /warm/events "$passed" && \
      mkdir -p "/opt/flutter/puddle-build-cache/$package" && \
      cp -R "$repo/build" "/opt/flutter/puddle-build-cache/$package/" || exit 1; \
    done && \
    cd / && rm -rf /warm /prepare.dart && chmod -R a+rX /opt/flutter && chmod -R a+rwX /opt/flutter/bin/cache /opt/flutter/pub-cache
# Flutter checks git ownership when invoked by the grading UID.
RUN git config --system --add safe.directory /opt/flutter
# Expected uncompressed base: about 3.0-3.5 GB. Allow 10 GB free for build/cache.
# Owner: docker build --platform linux/amd64 -t modelpuddle-flutter-base:1 -f server/deploy/flutter-base.Dockerfile .
