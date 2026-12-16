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
# The checkout must be clean (committed) when it starts. The copy is built
# from that commit (git archive), never from the working tree, so no
# uncommitted or ignored file reaches the generator, and only the generated
# files (schwab.gen.go, go.mod, go.sum) are copied back, each with an atomic
# rename, after a last check that the checkout has not changed. A failure
# before the copy-back leaves the checkout as it was; the script names any
# file it replaced before a failed rename.
#
# The generator is oapi-codegen, pinned in tools/go.mod (a module of its own,
# so the SDK's go.mod carries none of its dependencies). Change the version
# there with `go -C tools get -tool github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@vX`,
# then run this script and read the diff.
#
# Read `git diff` afterwards: a change outside the types the overlay patched
# means the generator changed, not the overlay.
set -euo pipefail

# The gate must not be bent by the caller's environment: GOFLAGS such as
# -run=^$ would make go test pass while running nothing, and a go.work could
# replace the pinned generator or the runtime.
export GOFLAGS= GOENV=off GOWORK=off

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

outputs=(schwab.gen.go go.mod go.sum)

# Each command's status is checked: an assignment from a failed command
# fails the script under set -e, where a test of its output would not.
# clean fails the script, not only the test, when git status fails: it runs
# in a condition, where set -e does not apply.
clean() {
	local status
	status="$(git status --porcelain --untracked-files=all)" || { echo "git status failed" >&2; exit 1; }
	[[ -z "$status" ]]
}

if ! clean; then
	echo "the checkout has uncommitted changes; commit or set them aside first" >&2
	exit 1
fi
start="$(git rev-parse HEAD)"

work="$(mktemp -d "${TMPDIR:-/tmp}/generate.XXXXXX")"
trap 'rm -rf "$work"' EXIT
tree="$work/tree"
mkdir "$tree"
git archive "$start" | tar -x -C "$tree"

(
	cd "$tree"
	# The client is generated afresh: a build or test of the committed one
	# cannot pass for the new one.
	rm schwab.gen.go
	# tools/ runs under its own go directive: `go -C` switches to that Go
	# version where a -modfile run would not.
	go -C tools build -o "$work/oapi-codegen" github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen
	go run ./internal/specmerge -o "$work/merged.json" docs/account-access.openapispec.json docs/market-data.openapispec.json
	"$work/oapi-codegen" -config oapi-codegen.yaml "$work/merged.json"
	[[ -s schwab.gen.go ]] || { echo "the generator wrote no schwab.gen.go" >&2; exit 1; }

	unformatted="$(gofmt -l .)"
	[[ -z "$unformatted" ]] || { echo "gofmt reports: $unformatted" >&2; exit 1; }
	go mod tidy
	go build ./...
	go vet ./...
	# Every test each package defines (go test -list, whatever its parameter
	# is called) must report a pass in that package's own run, so none can
	# pass by not running (a rename, a skip, a build tag) or by another
	# package's test of the same name.
	packages="$(go list ./...)"
	[[ -n "$packages" ]] || { echo "no packages" >&2; exit 1; }
	total=0
	for pkg in $packages; do
		log="$work/test-$(echo "$pkg" | tr / _).log"
		go test -count=1 -v "$pkg" >"$log" 2>&1 || { tail -n 60 "$log" >&2; exit 1; }
		listed="$(go test -list '^Test' "$pkg")" || { echo "$listed" >&2; exit 1; }
		for name in $(echo "$listed" | grep -E '^Test' || true); do
			grep -q -- "^--- PASS: $name " "$log" || { echo "$pkg: $name did not report a pass; nothing copied back" >&2; exit 1; }
			total=$((total + 1))
		done
	done
	[[ "$total" -gt 0 ]] || { echo "no tests found" >&2; exit 1; }
)

head="$(git rev-parse HEAD)"
if [[ "$head" != "$start" ]] || ! clean; then
	echo "the checkout changed while the client was generated; nothing copied back" >&2
	exit 1
fi
replaced=()
for f in "${outputs[@]}"; do
	if cmp -s "$tree/$f" "$f"; then
		continue
	fi
	tmp="$(mktemp "./.$f.generate.XXXXXX")"
	cp "$tree/$f" "$tmp"
	if ! mv -f "$tmp" "$f"; then
		rm -f "$tmp"
		echo "copying $f back failed; already replaced: ${replaced[*]:-none} (git checkout -- those files to undo)" >&2
		exit 1
	fi
	replaced+=("$f")
done
echo "generated; replaced: ${replaced[*]:-nothing}; review git diff"
