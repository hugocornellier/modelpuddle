#!/bin/sh
# publish-decompile-001.sh: copy the challenge to the droplet, publish it (builds the grading
# image), run the droplet self-test on it, and check the live listing. Run after the server
# that knows decompile challenges is deployed (ops/ship-decompile.sh).
set -eu
HOST=deploy@146.190.218.146
REPO=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
ADMIN=/usr/local/lib/modelpuddle/admin.sh
echo "== 0/3 Decompile base image (outside the grader sandbox, which has no network)"
scp -q "$REPO/server/deploy/decompile-base.Dockerfile" "$HOST:/tmp/decompile-base.Dockerfile"
ssh "$HOST" 'sudo docker build -q -t modelpuddle-decompile-base:1 -f /tmp/decompile-base.Dockerfile /tmp >/dev/null && sudo docker image inspect -f "base image {{.Id}}" modelpuddle-decompile-base:1'
echo "== 1/3 Publish decompile-001"
COPYFILE_DISABLE=1 tar -C "$REPO/challenges" --no-mac-metadata --no-xattrs --exclude='.DS_Store' --exclude='._*' --exclude='__pycache__' --exclude='*.pyc' -czf - decompile-001 | ssh "$HOST" 'set -e
rm -rf /tmp/decompile-001 && tar -C /tmp -xzf -
sudo rm -rf /var/lib/modelpuddle/import/decompile-001
sudo mv /tmp/decompile-001 /var/lib/modelpuddle/import/
sudo chown -R modelpuddle:modelpuddle /var/lib/modelpuddle/import/decompile-001
sudo chmod -R g+rwX /var/lib/modelpuddle/import/decompile-001'
ssh "$HOST" "sudo $ADMIN grader publish /var/lib/modelpuddle/import/decompile-001"
echo "== 2/3 Droplet self-test (decompile-001)"
ssh "$HOST" "sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/decompile-001" 2>&1 | tail -3
echo "== 3/3 Live checks"
curl -s 'https://modelpuddle.com/api/challenges?kinds=all' | python3 -c 'import json,sys; [print(" ", c["id"], c["kind"], c["context_window"], c["node_version"] or "-") for c in json.load(sys.stdin)["challenges"]]'
printf '  /c/decompile-001: '; curl -s https://modelpuddle.com/c/decompile-001 | grep -o "<h1>[^<]*</h1>\|<dt>Context window</dt><dd>[^<]*</dd>" | tr '\n' ' '; echo
