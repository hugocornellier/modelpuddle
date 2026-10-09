#!/bin/sh
# import-demo-runs.sh <challenge-id> <run-dir>...: copies finished local puddle runs to the
# droplet's import directory, creates a demo player (generated name) per run and submits it
# Blind through admin demo-submit; the live grader grades it like any submission.
set -eu
HOST=deploy@146.190.218.146
ADMIN=/usr/local/lib/modelpuddle/admin.sh
challenge=$1; shift
for run in "$@"; do
  id=$(basename "$run")
  name=demo-$id
  if [ ! -s "$run/trace.jsonl" ] || [ ! -s "$run/final.patch" ]; then echo "skip $run: incomplete"; continue; fi
  if ! grep -q "\"challenge_id\":\"$challenge\"" "$run/trace.jsonl"; then echo "skip $run: not $challenge"; continue; fi
  COPYFILE_DISABLE=1 tar -C "$run" --no-mac-metadata --no-xattrs -cf - trace.jsonl final.patch | ssh "$HOST" "set -e; rm -rf /tmp/$name; mkdir /tmp/$name; tar -C /tmp/$name -xf -; sudo rm -rf /var/lib/modelpuddle/import/$name; sudo mv /tmp/$name /var/lib/modelpuddle/import/; sudo chown -R modelpuddle:modelpuddle /var/lib/modelpuddle/import/$name; sudo chmod -R g+rwX /var/lib/modelpuddle/import/$name"
  player=$(ssh "$HOST" "sudo $ADMIN web demo-user create" | sed -n 's/^Display name: //p')
  if [ -z "$player" ]; then echo "no demo user created for $run" >&2; exit 1; fi
  ssh "$HOST" "sudo $ADMIN web demo-submit '$player' blind /var/lib/modelpuddle/import/$name" | sed "s/^/  $player: /"
done
