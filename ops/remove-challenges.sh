#!/bin/sh
# remove-challenges.sh <challenge-id>... [--yes]: removes published challenges entirely, with
# every run and file (owner's decision, 2026-12-13: webdev-002, c-001 and decompile-002). Run from the Mac
# after `sh ops/deploy-server.sh` has deployed a server that has `admin remove-challenges`.
#
# Without --yes: with both services stopped it backs up the database, every file the removal
# deletes (files.tgz), the grading images (images.tar.gz) and /etc/modelpuddle/env, prints the
# dry run of `admin remove-challenges`, and starts the services again. Nothing changes.
#
# With --yes it then removes, but only when the dry run plans exactly EXPECT runs (the "Total:"
# line of the dry run; there is no default, so read the dry run first). Then it checks the
# database (integrity, foreign keys, no rows left for the ids, every other challenge's run
# count as in the backup), takes the ids out of the PUDDLE_V2_* lists in /etc/modelpuddle/env
# (the server ignores removed ids there anyway, and logs each one), starts the services and
# runs the self-test. A failure at any step starts the services and changes nothing more.
# Running it again for the same ids deletes nothing.
#
# Restore: stop both services; delete /var/lib/modelpuddle/modelpuddle.sqlite*; copy
# $BACKUP/modelpuddle.sqlite* back (cp -p keeps the owner); `tar -C /var/lib/modelpuddle -xzf
# $BACKUP/files.tgz` (as root it keeps the owners); `gunzip -c $BACKUP/images.tar.gz | docker
# load`; `cp -p $BACKUP/env /etc/modelpuddle/env`; start both services. Any run uploaded after
# the backup is lost by a restore.
set -eu
HOST=deploy@146.190.218.146
IDS=
YES=
for a in "$@"; do
  case "$a" in
    --yes) YES=--yes ;;
    *)
      if ! printf '%s\n' "$a" | grep -Eq '^[a-z0-9][a-z0-9-]{0,63}$'; then
        echo "not a challenge id: $a" >&2
        exit 2
      fi
      IDS="$IDS $a" ;;
  esac
done
IDS=${IDS# }
EXPECT=${EXPECT:-}
if [ -z "$IDS" ] || { [ -n "$YES" ] && ! printf '%s\n' "$EXPECT" | grep -Eq '^[0-9]+$'; }; then
  echo "usage: sh ops/remove-challenges.sh <challenge-id>...            (dry run)" >&2
  echo "       EXPECT=<runs> sh ops/remove-challenges.sh <challenge-id>... --yes" >&2
  exit 2
fi
ssh -o ConnectTimeout=15 "$HOST" "IDS='$IDS' YES='$YES' EXPECT='$EXPECT'; "'set -eu
ADMIN=/usr/local/lib/modelpuddle/admin.sh
DATA=/var/lib/modelpuddle
trap "sudo systemctl start modelpuddle modelpuddle-grader" EXIT
sudo systemctl stop modelpuddle modelpuddle-grader
D=/var/backups/modelpuddle/$(date -u +%Y%m%dT%H%M%SZ)-pre-remove
sudo mkdir -m 0700 "$D"
sudo sh -c "cp -p $DATA/modelpuddle.sqlite* $D/"
sudo cp -p /etc/modelpuddle/env "$D/env"
sudo python3 - "$D" $IDS <<PY
import json, os, re, sqlite3, sys
d, ids = sys.argv[1], sys.argv[2:]
data = "/var/lib/modelpuddle"
c = sqlite3.connect("file:" + os.path.join(d, "modelpuddle.sqlite") + "?mode=ro", uri=True)
ok = c.execute("pragma integrity_check").fetchone()[0]
names, images = [], []
for i in ids:
    runs = [r[0] for r in c.execute("select id from runs where challenge_id=?", (i,))]
    names += ["runs/" + r for r in runs if os.path.isdir(os.path.join(data, "runs", r))]
    for sub, keep in (("challenges", lambda n: n == i),
                      ("bundles", lambda n: re.fullmatch(re.escape(i) + r"-[0-9a-f]{16}\.tar\.gz", n)),
                      ("import", lambda n: n in (i, i + "-runner"))):
        p = os.path.join(data, sub)
        if os.path.isdir(p):
            names += [sub + "/" + n for n in sorted(os.listdir(p)) if keep(n)]
counts = dict(c.execute("select challenge_id, count(*) from runs group by challenge_id"))
open(os.path.join(d, "files.list"), "w").write("".join(n + "\n" for n in names))
json.dump(counts, open(os.path.join(d, "counts.json"), "w"), sort_keys=True)
print("backup integrity:", ok, "| runs of", " ".join(ids) + ":", sum(counts.get(i, 0) for i in ids), "| paths to archive:", len(names))
sys.exit(0 if ok == "ok" else 1)
PY
if sudo test -s "$D/files.list"; then
  sudo tar -C "$DATA" -czf "$D/files.tgz" -T "$D/files.list"
fi
IMAGES=
for i in $IDS; do
  IMAGES="$IMAGES $(sudo docker image ls --format "{{.Repository}}:{{.Tag}}" "modelpuddle-challenge-$i" | tr "\n" " ")"
done
if [ -n "$(echo $IMAGES)" ]; then
  sudo sh -c "docker save $IMAGES | gzip -1 >$D/images.tar.gz"
  echo "images saved:$IMAGES"
fi
echo "BACKUP=$D ($(sudo du -sh "$D" | cut -f1))"
sudo sh -c "$ADMIN grader remove-challenges $IDS </dev/null >$D/dry-run.txt 2>&1" || { sudo cat "$D/dry-run.txt"; exit 1; }
sudo cat "$D/dry-run.txt"
if [ "$YES" != --yes ]; then
  exit 0
fi
N=$(sudo sed -n "s/^Total: \([0-9]*\) runs,.*/\1/p" "$D/dry-run.txt")
if [ "$N" != "$EXPECT" ]; then
  echo "dry run plans $N runs, not $EXPECT: nothing deleted" >&2
  exit 1
fi
sudo sh -c "$ADMIN grader remove-challenges $IDS --yes </dev/null >$D/real-run.txt 2>&1" || { sudo cat "$D/real-run.txt"; exit 1; }
sudo cat "$D/real-run.txt"
T=$(mktemp -d); sudo sh -c "cp $DATA/modelpuddle.sqlite* $D/counts.json $T/"; sudo chown -R deploy "$T"
python3 - "$T" $IDS <<PY
import json, os, sqlite3, sys
t, ids = sys.argv[1], sys.argv[2:]
c = sqlite3.connect(os.path.join(t, "modelpuddle.sqlite"))
ok = c.execute("pragma integrity_check").fetchone()[0]
fk = c.execute("pragma foreign_key_check").fetchall()
left = sum(c.execute("select (select count(*) from runs where challenge_id=?)+(select count(*) from challenge_tags where challenge_id=?)+(select count(*) from challenge_aliases where old_id=? or new_id=?)+(select count(*) from challenges where id=?)", (i,) * 5).fetchone()[0] for i in ids)
gone = c.execute("select count(*) from removed_challenges where id in (%s)" % ",".join("?" * len(ids)), ids).fetchone()[0]
before = {k: v for k, v in json.load(open(os.path.join(t, "counts.json"))).items() if k not in ids}
after = dict(c.execute("select challenge_id, count(*) from runs group by challenge_id"))
print("integrity:", ok, "| foreign key violations:", len(fk), "| rows left for the ids:", left, "| removed_challenges rows:", gone,
      "| other challenges unchanged:", before == after, "| runs:", sum(after.values()))
sys.exit(0 if ok == "ok" and not fk and left == 0 and gone == len(ids) and before == after else 1)
PY
rm -f "$T"/modelpuddle.sqlite* "$T/counts.json"; rmdir "$T"
sudo python3 - /etc/modelpuddle/env $IDS <<PY
import re, sys
path, ids = sys.argv[1], set(sys.argv[2:])
lines = open(path).read().split("\n")
out = []
for line in lines:
    m = re.fullmatch(r"(PUDDLE_V2_(?:QUALIFYING|CHALLENGES|EXTRA)=)(.*)", line)
    if m:
        kept = [x for x in m.group(2).split(",") if x.strip() not in ids]
        new = m.group(1) + ",".join(kept)
        if new != line:
            print("env:", line, "->", new)
        line = new
    out.append(line)
if out != lines:
    open(path, "w").write("\n".join(out))
else:
    print("env: no PUDDLE_V2_* list names the ids")
PY
sudo systemctl start modelpuddle modelpuddle-grader
trap - EXIT
sleep 2
systemctl is-active modelpuddle modelpuddle-grader
sudo journalctl -u modelpuddle --since "-1 min" --no-pager | grep -E "removed challenge|PUDDLE_V2" || true
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/webdev-001 2>&1 | tail -3'
