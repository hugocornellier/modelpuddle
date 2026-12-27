#!/bin/sh
# deploy-server.sh: back up the database, deploy HEAD's server from a clean checkout, run the
# droplet self-test on webdev-001. Run from the Mac: sh ops/deploy-server.sh
set -eu
HOST=deploy@146.190.218.146
REPO=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
echo "== 1/3 Database backup"
ssh -o ConnectTimeout=15 "$HOST" 'set -e
trap "sudo systemctl start modelpuddle modelpuddle-grader" EXIT
D=/var/backups/modelpuddle/$(date -u +%Y%m%dT%H%M%SZ)-pre-deploy
sudo systemctl stop modelpuddle modelpuddle-grader
sudo install -d -m 0700 "$D"
sudo sh -c "cp -p /var/lib/modelpuddle/modelpuddle.sqlite* $D/"
sudo systemctl start modelpuddle modelpuddle-grader
T=$(mktemp -d); sudo sh -c "cp $D/modelpuddle.sqlite* $T/"; sudo chown -R deploy "$T"
python3 - "$T/modelpuddle.sqlite" <<PY
import sqlite3, sys
c = sqlite3.connect(sys.argv[1]); ok = c.execute("pragma integrity_check").fetchone()[0]
print("integrity:", ok, "| runs:", c.execute("select count(*) from runs").fetchone()[0])
sys.exit(0 if ok == "ok" else 1)
PY
rm -f "$T"/modelpuddle.sqlite*; rmdir "$T"; echo "BACKUP=$D"'
echo "== 2/3 Deploy $(git -C "$REPO" rev-parse --short HEAD)"
W=$(mktemp -d /tmp/mp-ship.XXXXXX)
git -C "$REPO" worktree add -q --detach "$W/src" HEAD
(cd "$W/src/server" && sh deploy/deploy.sh 2>&1 | tail -2)
git -C "$REPO" worktree remove --force "$W/src"
rmdir "$W"
echo "== 3/3 Droplet self-test (webdev-001)"
ssh "$HOST" "sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/webdev-001" 2>&1 | tail -3
