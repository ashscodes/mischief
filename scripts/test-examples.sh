#!/bin/sh
# Run the documented tests against the checkout or a published version.
set -eu

repo=$(cd "$(dirname "$0")/.." && pwd)
module=github.com/ashscodes/mischief
mode=${1:-local}
case "$mode" in
    local|v[0-9]*.[0-9]*.[0-9]*) ;;
    *) echo "Expected local or a version tag such as v0.1.0" >&2; exit 1 ;;
esac

work=$(mktemp -d)
cleanup() {
    # Go makes downloaded module directories read-only.
    if [ -d "$work/modcache" ]; then
        chmod -R u+w "$work/modcache"
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

consumer="$work/consumer"
mkdir "$consumer"
printf 'Testing examples in %s\n' "$consumer"

# Only complete Go files start with the consumer package declaration.
awk -v out="$consumer" '
    $0 == "```go" { start = 1; next }
    start {
        start = 0
        if ($0 == "package users_test") {
            n++
            file = out "/example" n "_test.go"
            copying = 1
        }
    }
    copying && $0 == "```" { close(file); copying = 0; next }
    copying { print > file }
    END {
        if (copying || n < 6) {
            print "Expected at least six complete Go examples, found " (n - copying)
            exit 1
        }
    }
' "$repo/README.md" "$repo/docs/examples.md" >&2

cd "$consumer"
export GOWORK=off
go mod init example.com/users

if [ "$mode" = local ]; then
    go mod edit -replace="$module=$repo"
else
    export GOMODCACHE="$work/modcache"
    go get "$module@$mode"
fi

go mod tidy
go list -m all
if [ "$mode" != local ]; then
    actual=$(go list -m -f '{{.Version}} {{if .Replace}}replaced{{else}}published{{end}}' "$module")
    if [ "$actual" != "$mode published" ]; then
        echo "Expected $module@$mode without a replacement, got $actual" >&2
        exit 1
    fi
fi

go test -v -count=1 ./...
