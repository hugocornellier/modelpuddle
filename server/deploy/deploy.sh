#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/modelpuddle-server .
scp bin/modelpuddle-server deploy@146.190.218.146:/tmp/modelpuddle-server.new
ssh deploy@146.190.218.146 'sudo install -o root -g root -m 0755 /tmp/modelpuddle-server.new /usr/local/bin/modelpuddle-server && sudo systemctl restart modelpuddle && sudo systemctl is-active modelpuddle'
