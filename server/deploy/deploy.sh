#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/modelpuddle-server .
scp bin/modelpuddle-server deploy@146.190.218.146:/tmp/modelpuddle-server.new
scp deploy/modelpuddle.service deploy@146.190.218.146:/tmp/modelpuddle.service.new
scp deploy/modelpuddle-grader.service deploy@146.190.218.146:/tmp/modelpuddle-grader.service.new
scp deploy/grader-selftest.sh deploy@146.190.218.146:/tmp/grader-selftest.sh.new
scp deploy/admin.sh deploy@146.190.218.146:/tmp/admin.sh.new
scp deploy/unit-run.sh deploy@146.190.218.146:/tmp/unit-run.sh.new
ssh deploy@146.190.218.146 '
    sudo install -o root -g root -m 0755 /tmp/modelpuddle-server.new /usr/local/bin/modelpuddle-server.next &&
    sudo mv -T /usr/local/bin/modelpuddle-server.next /usr/local/bin/modelpuddle-server &&
    sudo install -o root -g root -m 0644 /tmp/modelpuddle.service.new /etc/systemd/system/modelpuddle.service &&
    sudo install -o root -g root -m 0644 /tmp/modelpuddle-grader.service.new /etc/systemd/system/modelpuddle-grader.service &&
    sudo install -o root -g root -m 0755 -D /tmp/grader-selftest.sh.new /usr/local/lib/modelpuddle/grader-selftest.sh &&
    sudo install -o root -g root -m 0755 -D /tmp/admin.sh.new /usr/local/lib/modelpuddle/admin.sh &&
    sudo install -o root -g root -m 0644 -D /tmp/unit-run.sh.new /usr/local/lib/modelpuddle/unit-run.sh &&
    sudo systemctl daemon-reload &&
    sudo systemctl enable modelpuddle-grader &&
    sudo systemctl restart modelpuddle &&
    sudo systemctl restart modelpuddle-grader &&
    sudo systemctl is-active modelpuddle modelpuddle-grader
'
