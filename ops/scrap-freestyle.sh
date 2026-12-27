#!/bin/sh
# scrap-freestyle.sh [--yes]: the one-off that makes production benchmark-only (owner's
# decision, 2026-11-26). Run from the Mac after `sh ops/deploy-server.sh` has deployed the
# benchmark-only server. With both services stopped it backs up the database and every file
# the delete may remove (the freestyle run directories and the import/demo-* copies), prints
# the dry run of `admin scrap-freestyle`, and starts the services again. With --yes it then
# deletes, but only when the dry run plans exactly EXPECT freestyle runs (default 87, the
# count the owner decided on), checks the database's integrity, starts the services and runs
# the self-test. A failure at any step restarts the services and changes nothing more.
# Restore (rehearsed on a copy): stop both services, delete /var/lib/modelpuddle/modelpuddle.sqlite*,
# copy $BACKUP/modelpuddle.sqlite* back (cp -p keeps the owner), run
# `tar -C /var/lib/modelpuddle -xzf $BACKUP/files.tgz` (as root it keeps the owners), start both
# services. Any benchmark run uploaded after the backup is lost by a restore.
set -eu
HOST=deploy@146.190.218.146
YES=${1:-}
EXPECT=${EXPECT:-87}
if [ "$#" -gt 1 ] || { [ -n "$YES" ] && [ "$YES" != --yes ]; }; then
  echo "usage: [EXPECT=87] sh ops/scrap-freestyle.sh [--yes]" >&2
  exit 2
fi
ssh -o ConnectTimeout=15 "$HOST" "YES='$YES' EXPECT='$EXPECT'; "'set -eu
ADMIN=/usr/local/lib/modelpuddle/admin.sh
DATA=/var/lib/modelpuddle
trap "sudo systemctl start modelpuddle modelpuddle-grader" EXIT
sudo systemctl stop modelpuddle modelpuddle-grader
D=/var/backups/modelpuddle/$(date -u +%Y%m%dT%H%M%SZ)-pre-scrap
sudo mkdir -m 0700 "$D"
sudo sh -c "cp -p $DATA/modelpuddle.sqlite* $D/"
sudo python3 - "$D" <<PY
import os, sqlite3, sys
d = sys.argv[1]
c = sqlite3.connect(os.path.join(d, "modelpuddle.sqlite"))
ok = c.execute("pragma integrity_check").fetchone()[0]
ids = [r[0] for r in c.execute("select id from runs where track=?", ("freestyle",))]
names = ["runs/" + i for i in ids if os.path.isdir("/var/lib/modelpuddle/runs/" + i)]
if os.path.isdir("/var/lib/modelpuddle/import"):
    names += ["import/" + n for n in sorted(os.listdir("/var/lib/modelpuddle/import")) if n.startswith("demo-")]
open(os.path.join(d, "files.list"), "w").write("".join(n + "\n" for n in names))
print("backup integrity:", ok, "| freestyle runs:", len(ids), "| paths to archive:", len(names))
sys.exit(0 if ok == "ok" else 1)
PY
sudo tar -C "$DATA" -czf "$D/files.tgz" -T "$D/files.list"
echo "BACKUP=$D ($(sudo du -sh "$D" | cut -f1))"
sudo sh -c "$ADMIN web scrap-freestyle </dev/null >$D/dry-run.txt"
sudo cat "$D/dry-run.txt"
if [ "$YES" != --yes ]; then
  exit 0
fi
N=$(sudo sed -n "s/^Freestyle runs to delete: //p" "$D/dry-run.txt")
if [ "$N" != "$EXPECT" ]; then
  echo "dry run plans $N freestyle runs, not $EXPECT: nothing deleted (set EXPECT to override)" >&2
  exit 1
fi
sudo sh -c "$ADMIN web scrap-freestyle --yes </dev/null >$D/real-run.txt" || { sudo cat "$D/real-run.txt"; exit 1; }
sudo cat "$D/real-run.txt"
T=$(mktemp -d); sudo sh -c "cp $DATA/modelpuddle.sqlite* $T/"; sudo chown -R deploy "$T"
python3 - "$T/modelpuddle.sqlite" <<PY
import sqlite3, sys
c = sqlite3.connect(sys.argv[1]); ok = c.execute("pragma integrity_check").fetchone()[0]
fk = c.execute("pragma foreign_key_check").fetchall()
track = lambda t: c.execute("select count(*) from runs where track=?", (t,)).fetchone()[0]
print("integrity:", ok, "| foreign key violations:", len(fk), "| runs freestyle:", track("freestyle"),
      "benchmark:", track("benchmark"), "| users:", c.execute("select count(*) from users").fetchone()[0])
sys.exit(0 if ok == "ok" and not fk and track("freestyle") == 0 else 1)
PY
rm -f "$T"/modelpuddle.sqlite*; rmdir "$T"
sudo systemctl start modelpuddle modelpuddle-grader
trap - EXIT
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/webdev-001 2>&1 | tail -3'
