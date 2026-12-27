#!/bin/sh
# Ship P3-17 (commit 1c56e92: public challenge bundles, Get started steps) to production. The owner runs it:
#   sh ~/modelpuddle/ops/ship-p317.sh
# 1 verified DB backup (site down about 5 s; services restart even if a step fails), 2 deploy that exact commit from a
# clean checkout, 3 droplet self-test, 4 build the public challenge bundles, 5 check the live endpoints.
# Stops at the first failure.
set -eu
COMMIT=1c56e92
HOST=deploy@146.190.218.146
REPO=$(CDPATH= cd "$(dirname "$0")/.." && pwd)

echo "== 1/5 Database backup"
ssh -o ConnectTimeout=10 "$HOST" 'set -e
trap "sudo systemctl start modelpuddle modelpuddle-grader" EXIT
D=/var/backups/modelpuddle/$(date -u +%Y%m%dT%H%M%SZ)-pre-p317
sudo systemctl stop modelpuddle modelpuddle-grader
sudo install -d -m 0700 "$D"
sudo sh -c "cp -p /var/lib/modelpuddle/modelpuddle.sqlite* $D/"
sudo systemctl start modelpuddle modelpuddle-grader
T=$(mktemp -d)
sudo sh -c "cp $D/modelpuddle.sqlite* $T/"
sudo chown -R deploy "$T"
python3 - "$T/modelpuddle.sqlite" <<PY
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
ok = c.execute("pragma integrity_check").fetchone()[0]
print("integrity:", ok, "| runs:", c.execute("select count(*) from runs").fetchone()[0], "| users:", c.execute("select count(*) from users").fetchone()[0])
sys.exit(0 if ok == "ok" else 1)
PY
rm -f "$T"/modelpuddle.sqlite*
rmdir "$T"
echo "BACKUP=$D"'

echo "== 2/5 Deploy $COMMIT from a clean checkout"
W=$(mktemp -d /tmp/mp-ship.XXXXXX)
git -C "$REPO" worktree add -q --detach "$W/src" "$COMMIT"
(cd "$W/src/server" && sh deploy/deploy.sh)
git -C "$REPO" worktree remove --force "$W/src"
rmdir "$W"

echo "== 3/5 Droplet self-test"
ssh "$HOST" 'sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/abc-001'

echo "== 4/5 Public challenge bundles (dry run, then apply)"
ssh "$HOST" 'sudo /usr/local/lib/modelpuddle/admin.sh grader build-bundles && sudo /usr/local/lib/modelpuddle/admin.sh grader build-bundles --yes'

echo "== 5/5 Live checks"
python3 - <<'PY'
import hashlib, io, json, re, sys, tarfile, urllib.request
base = "https://modelpuddle.com"
catalog = json.load(urllib.request.urlopen(base + "/api/challenges", timeout=15))
for c in catalog["challenges"]:
    body = urllib.request.urlopen(base + c["bundle"], timeout=30).read()
    modes = {m.name: m.mode for m in tarfile.open(fileobj=io.BytesIO(body), mode="r:gz").getmembers()}
    unexpected = [n for n in modes if re.search(r"(?i)readme|verify|secret|solution|\.patch$", n)]
    sha_ok = hashlib.sha256(body).hexdigest() == c["sha256"]
    print(c["id"], "sha256 ok" if sha_ok else "SHA256 MISMATCH", "| entries:", len(modes),
          "| runner mode:", oct(modes.get("scripts/run-tests.sh", 0)), "| unexpected:", unexpected or "none")
    if not sha_ok or unexpected or modes.get("scripts/run-tests.sh") != 0o755:
        sys.exit(1)
home = urllib.request.urlopen(base + "/", timeout=15).read().decode()
print("home page shows `puddle start`:", "$ puddle start" in home)
PY
echo "SHIPPED $COMMIT"
