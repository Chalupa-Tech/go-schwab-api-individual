#!/usr/bin/env bash
# Regenerate the client (schwab.gen.go) from Schwab's two saved specs and
# openapi-overlay.yaml.
#
#   scripts/generate.sh
#
# Steps: merge the two specs (internal/specmerge), generate Go with
# oapi-codegen into a copy of the repo (oapi-codegen.yaml, which applies the
# overlay), build and test the copy, and only then copy the result over the
# checkout. No account, login or network service is involved beyond the Go
# module proxy for a first download.
#
# The checkout must be clean (committed) when it starts, and must not change
# while it runs: every input is read from the copy, and the script refuses to
# copy back over a checkout that changed. A failure before the copy-back
# leaves the checkout as it was; a failure during it is undone with
# `git checkout -- . && git clean -fd`, which the script prints, because the
# tree it started from is the last commit.
#
# The generator is oapi-codegen, pinned in tools/go.mod (a module of its own,
# so the SDK's go.mod carries none of its dependencies). Change the version
# there with `go -C tools get -tool github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@vX`,
# then run this script and read the diff.
#
# Read `git diff` afterwards: a change outside the types the overlay patched
# means the generator changed, not the overlay.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

if [[ -n "$(git status --porcelain)" ]]; then
	echo "the checkout has uncommitted changes; commit or set them aside first" >&2
	exit 1
fi
start="$(git rev-parse HEAD)"

work="$(mktemp -d "${TMPDIR:-/tmp}/generate.XXXXXX")"
publishing=0
finish() {
	status=$?
	rm -rf "$work"
	if [[ $status != 0 && $publishing == 1 ]]; then
		echo "the copy-back failed part way; restore the checkout with: git checkout -- . && git clean -fd" >&2
	fi
}
trap finish EXIT
tree="$work/tree"
rsync -a --exclude .git --exclude .claude ./ "$tree/"

(
	cd "$tree"
	# The gate must not be bent by the caller's environment: GOFLAGS such as
	# -run=^$ would make go test pass while running nothing.
	export GOFLAGS= GOENV=off
	# tools/ runs under its own go directive: `go -C` switches to that Go
	# version where a -modfile run would not.
	go -C tools build -o "$work/oapi-codegen" github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen
	go run ./internal/specmerge -o "$work/merged.json" docs/account-access.openapispec.json docs/market-data.openapispec.json
	"$work/oapi-codegen" -config oapi-codegen.yaml "$work/merged.json"

	unformatted="$(gofmt -l . | grep -v '^vendor/' || true)"
	[[ -z "$unformatted" ]] || { echo "gofmt reports: $unformatted" >&2; exit 1; }
	go mod tidy
	go build ./...
	go vet ./...
	go test -count=1 -v ./... >"$work/test.log" 2>&1 || { tail -n 60 "$work/test.log" >&2; exit 1; }
	# The tests that guard the read-only rule, the recorded shapes and the
	# transport must report a pass by name, so none can pass by not running.
	for name in TestOnlyReadOperations TestNoWriteOperationInGeneratedCode TestResponsesSurviveTheClient \
		TestOptionContractKeepsEveryContractAndPrice TestOptionContractSingleObjectShape \
		TestTransportBoundsTheBody TestTransportAcceptsOffsetWithoutColon; do
		grep -q -- "^--- PASS: $name " "$work/test.log" || { echo "$name did not report a pass; nothing copied back" >&2; exit 1; }
	done
)

# The copy holds the checkout plus the generator's changes: mirror it back,
# deletions included, leaving .git and .claude alone.
if [[ "$(git rev-parse HEAD)" != "$start" || -n "$(git status --porcelain)" ]]; then
	echo "the checkout changed while the client was generated; nothing copied back" >&2
	exit 1
fi
publishing=1
rsync -a --checksum --delete --exclude .git --exclude .claude "$tree/" ./
publishing=0
echo "generated; review git diff"
