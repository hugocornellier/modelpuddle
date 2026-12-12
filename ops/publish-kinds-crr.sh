#!/bin/sh
# publish-kinds-crr.sh: build the c, rust and ruby base images on the droplet (outside the
# grader sandbox, which has no network), then grade each kind's smoke fixture from
# testdata/kinds with the grader's own docker run flags. Nothing is published: the smoke
# fixtures never enter the catalog, so grader-selftest.sh (which publishes) is not used here.
# The base images do not depend on the server binary; run this before or after deploying
# the server that knows these kinds. Usage: ops/publish-kinds-crr.sh [c] [rust] [ruby]
set -eu
HOST=deploy@146.190.218.146
REPO=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
kinds=${*:-c rust ruby}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for kind in $kinds; do
    case "$kind" in c|rust|ruby) ;; *) echo "unknown kind: $kind" >&2; exit 2 ;; esac
    base="modelpuddle-$kind-base:1"
    echo "== $kind 1/2 Base image $base"
    ssh "$HOST" "rm -rf /tmp/$kind-base-ctx && mkdir /tmp/$kind-base-ctx"
    scp -q "$REPO/server/deploy/$kind-base.Dockerfile" "$HOST:/tmp/$kind-base-ctx/Dockerfile"
    ssh "$HOST" "sudo docker build -q -t $base /tmp/$kind-base-ctx >/dev/null && rm -rf /tmp/$kind-base-ctx && sudo docker image inspect -f 'base image {{.Id}} {{.Size}} bytes' $base"

    echo "== $kind 2/2 Smoke grade of testdata/kinds/$kind-000 (throwaway image, nothing published)"
    fixture="$REPO/testdata/kinds/$kind-000"
    stage="$work/$kind"
    mkdir -p "$stage/ctx/challenge" "$stage/solution/public" "$stage/solution/grade" "$stage/invalid/public" "$stage/invalid/grade"
    # The same inputs the server copies into a challenge image build context.
    (cd "$fixture" && COPYFILE_DISABLE=1 tar -cf - challenge.yaml description.md scripts/run-tests.sh repo tests/public) | tar -C "$stage/ctx/challenge" -xf -
    sed "s|{base_image}|$base|" "$REPO/server/deploy/$kind.Dockerfile" >"$stage/ctx/Dockerfile"
    # The grading script is the Go raw string constant in server/<kind>_grader.go.
    sed -n "/^const ${kind}GradingScript = \`/,/\`\$/p" "$REPO/server/${kind}_grader.go" | sed '1s/^const [A-Za-z]* = `//; $s/`$//' >"$stage/grade.sh"
    cp "$fixture/secret/solution.patch" "$stage/solution/final.patch"
    cp "$(ls "$fixture"/secret/invalid-fixes/*.patch | sort | head -1)" "$stage/invalid/final.patch"
    for run in solution invalid; do
        cp -R "$fixture/tests/public/." "$stage/$run/public/"
        cp -R "$fixture/secret/tests/grade/." "$stage/$run/grade/"
    done
    COPYFILE_DISABLE=1 tar -C "$stage" --no-mac-metadata --no-xattrs -czf - . | ssh "$HOST" "set -e
rm -rf /tmp/smoke-$kind && mkdir /tmp/smoke-$kind && tar -C /tmp/smoke-$kind -xzf -
chmod -R a+rX /tmp/smoke-$kind
sudo docker build -q -t modelpuddle-smoke-$kind:test /tmp/smoke-$kind/ctx >/dev/null
for run in solution invalid; do
  printf '%s %s: ' $kind \$run
  sudo timeout 130 docker run --rm --pull never --network none --user 10001:10001 --memory 768m --cpus 1 --pids-limit 128 --cap-drop ALL --security-opt no-new-privileges --mount type=bind,src=/tmp/smoke-$kind/\$run,dst=/input,readonly --workdir /work/repo modelpuddle-smoke-$kind:test sh -c \"\$(cat /tmp/smoke-$kind/grade.sh)\" grader /input 2>/tmp/smoke-$kind/\$run.stderr | grep -o '\"num\\(Total\\|Passed\\)Tests\":[0-9]*' | tr '\\n' ' '; echo
  tail -5 /tmp/smoke-$kind/\$run.stderr
done
sudo docker image rm -f modelpuddle-smoke-$kind:test >/dev/null
rm -rf /tmp/smoke-$kind"
    echo "   want: solution public 2/2 hidden 3/3; invalid public 2/2 hidden 2/3 (numPassedTests/numTotalTests)"
done
