#!/bin/sh
# ship-decompile.sh: deploy HEAD's server, rename abc-001 to webdev-001, publish
# decompile-001, self-test, live checks. Run from the Mac: sh ops/ship-decompile.sh
set -eu
HOST=deploy@146.190.218.146
REPO=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
COMMIT=$(git -C "$REPO" rev-parse --short HEAD)
ADMIN=/usr/local/lib/modelpuddle/admin.sh
echo "== 1/6 Database backup"
ssh -o ConnectTimeout=15 "$HOST" 'set -e
trap "sudo systemctl start modelpuddle modelpuddle-grader" EXIT
D=/var/backups/modelpuddle/$(date -u +%Y%m%dT%H%M%SZ)-pre-decompile
sudo systemctl stop modelpuddle modelpuddle-grader
sudo install -d -m 0700 "$D"
sudo sh -c "cp -p /var/lib/modelpuddle/modelpuddle.sqlite* $D/"
sudo systemctl start modelpuddle modelpuddle-grader
T=$(mktemp -d); sudo sh -c "cp $D/modelpuddle.sqlite* $T/"; sudo chown -R deploy "$T"
python3 - "$T/modelpuddle.sqlite" <<PY
import sqlite3, sys
c = sqlite3.connect(sys.argv[1]); ok = c.execute("pragma integrity_check").fetchone()[0]
print("integrity:", ok, "| runs:", c.execute("select count(*) from runs").fetchone()[0], "| users:", c.execute("select count(*) from users").fetchone()[0])
sys.exit(0 if ok == "ok" else 1)
PY
rm -f "$T"/modelpuddle.sqlite*; rmdir "$T"; echo "BACKUP=$D"'
echo "== 2/6 Deploy $COMMIT from a clean checkout"
W=$(mktemp -d /tmp/mp-ship.XXXXXX)
git -C "$REPO" worktree add -q --detach "$W/src" HEAD
(cd "$W/src/server" && sh deploy/deploy.sh 2>&1 | tail -2)
git -C "$REPO" worktree remove --force "$W/src"
rmdir "$W"
echo "== 3/6 Rename abc-001 -> webdev-001 (dry run, then apply)"
ssh "$HOST" "sudo $ADMIN grader rename-challenge abc-001 webdev-001 && sudo $ADMIN grader rename-challenge abc-001 webdev-001 --yes"
echo "== 4/6 Publish decompile-001"
COPYFILE_DISABLE=1 tar -C "$REPO/challenges" --no-mac-metadata --no-xattrs --exclude='.DS_Store' --exclude='._*' -czf - decompile-001 | ssh "$HOST" 'set -e
rm -rf /tmp/decompile-001 && tar -C /tmp -xzf -
sudo rm -rf /var/lib/modelpuddle/import/decompile-001
sudo mv /tmp/decompile-001 /var/lib/modelpuddle/import/
sudo chown -R modelpuddle:modelpuddle /var/lib/modelpuddle/import/decompile-001
sudo chmod -R g+rwX /var/lib/modelpuddle/import/decompile-001'
ssh "$HOST" "sudo $ADMIN grader publish /var/lib/modelpuddle/import/decompile-001"
echo "== 5/6 Droplet self-tests (webdev-001, decompile-001)"
for id in webdev-001 decompile-001; do
  ssh "$HOST" "sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/$id" 2>&1 | tail -3
done
echo "== 6/6 Live checks"
curl -s 'https://modelpuddle.com/api/challenges?kinds=all' | python3 -c 'import json,sys; [print(" ", c["id"], c["kind"], c["context_window"], c["node_version"] or "-") for c in json.load(sys.stdin)["challenges"]]'
curl -s -o /dev/null -w "  /c/abc-001 -> %{http_code} %{redirect_url}\n" https://modelpuddle.com/c/abc-001
for id in webdev-001 decompile-001; do printf '  /c/%s: ' "$id"; curl -s "https://modelpuddle.com/c/$id" | grep -o "<h1>[^<]*</h1>" | head -1; done
