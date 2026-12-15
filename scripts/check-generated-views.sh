#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

before_go=$(sha256sum app_gothic.go | cut -d' ' -f1)
before_js=$(sha256sum app_gothic.js | cut -d' ' -f1)

go generate ./...

after_go=$(sha256sum app_gothic.go | cut -d' ' -f1)
after_js=$(sha256sum app_gothic.js | cut -d' ' -f1)

if [ "$before_go" != "$after_go" ] || [ "$before_js" != "$after_js" ]; then
    echo "generated view artifacts were out of date" >&2
    echo "run make generate and commit app_gothic.go and app_gothic.js" >&2
    exit 1
fi

if ! command -v node >/dev/null 2>&1; then
    echo "node is required to check app_gothic.js" >&2
    exit 1
fi

node --check app_gothic.js

if grep -nE '(^|[^A-Za-z0-9_.$])(app|fmt|strconv|time|strings|json)\.[A-Z]' app_gothic.js; then
    echo "generated JavaScript contains Go package expressions; move helpers into app view models or RPC procedures" >&2
    exit 1
fi
