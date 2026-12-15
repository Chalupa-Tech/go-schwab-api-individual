#!/usr/bin/env bash
# Regenerate the SDK from Schwab's two saved specs and openapi-overlay.yaml.
#
#   scripts/generate.sh
#
# Steps: merge the two specs, apply the overlay, generate Go with
# .speakeasy/gen.yaml into a copy of the repo, put back the two things the
# generator does that this repo does not want (below), build and test the
# copy, and only then copy the result over the checkout. A failure at any step
# leaves the checkout as it was.
#
# Run it from a clean tree and read `git diff` afterwards: a change outside
# the types the overlay patched means the generator changed, not the overlay.
#
# The Speakeasy CLI is pinned: 1.696.0 (generator 2.799.0) is the version
# that reproduces the committed code. Another version stops the script; pass
# SPEAKEASY_ANY_VERSION=1 to try one, and expect a larger diff.
#
# What the generator does that is put back here:
# - It omits `initHooks(h)` from internal/hooks/hooks.go: SDK hooks are a
#   Business-plan feature and this workspace is not on that plan. Without the
#   call the hooks in internal/hooks (the 64 MiB body limit) are never
#   registered. The line is re-inserted, and TestNewRegistersBodyLimit must
#   pass in the copy before anything is copied back.
# - It rewrites go.mod to its own dependency list; the repo's go.mod and
#   go.sum are kept and `go mod tidy` reconciles them.
set -euo pipefail

PINNED=1.696.0
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

have="$(speakeasy --version 2>/dev/null | awk '/version/{print $3; exit}')"
if [[ "$have" != "$PINNED" && "${SPEAKEASY_ANY_VERSION:-}" != 1 ]]; then
	echo "speakeasy $have found; this repo generates with $PINNED (see the header of $0)" >&2
	exit 1
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/generate.XXXXXX")"
trap 'rm -rf "$work"' EXIT
tree="$work/tree"

# The copy is the checkout without .git; the generator records its pristine
# output in a repository of its own, so the copy gets one.
rsync -a --exclude .git --exclude .claude ./ "$tree/"
git -C "$tree" init -q
git -C "$tree" add -A
git -C "$tree" -c user.name=generate -c user.email=generate@localhost commit -qm base

speakeasy merge -s docs/account-access.openapispec.json -s docs/market-data.openapispec.json -o "$work/merged.yaml"
speakeasy overlay apply -s "$work/merged.yaml" -o openapi-overlay.yaml >"$work/modified.yaml"

(
	cd "$tree"
	# The SDK version is the one in .speakeasy/gen.yaml (set it with the
	# release). The generator bumps the patch version when gen.lock already
	# records that version as released; a lock that records another version
	# makes it use gen.yaml's as given.
	want_version="$(awk '/^  version:/{print $2; exit}' .speakeasy/gen.yaml)"
	if [[ -f .speakeasy/gen.lock ]]; then
		sed -i.bak 's/^  releaseVersion: .*/  releaseVersion: 0.0.0-regenerate/' .speakeasy/gen.lock && rm -f .speakeasy/gen.lock.bak
	fi
	speakeasy generate sdk -s "$work/modified.yaml" -o . -l go
	got_version="$(awk '/^  version:/{print $2; exit}' .speakeasy/gen.yaml)"
	[[ "$got_version" == "$want_version" ]] || { echo "the generator changed the SDK version from $want_version to $got_version" >&2; exit 1; }
	cp "$root/go.mod" go.mod
	cp "$root/go.sum" go.sum

	hooks=internal/hooks/hooks.go
	tab="$(printf '\t')"
	if ! grep -qx "${tab}initHooks(h)" "$hooks"; then
		# Insert the call before `return h` in New(), the only function that
		# builds a Hooks value; refuse when New() no longer looks like that.
		awk -v tab="$tab" '
			/^func New\(\) \*Hooks \{$/ { in_new = 1 }
			in_new && $0 == tab "return h" { print tab "initHooks(h)"; print ""; done++; in_new = 0 }
			{ print }
			END { if (done != 1) exit 1 }
		' "$hooks" >"$work/hooks.go" || {
			echo "$hooks: New() no longer ends in 'return h'; put initHooks(h) back by hand and update $0" >&2
			exit 1
		}
		mv "$work/hooks.go" "$hooks"
	fi
	[[ "$(grep -cx "${tab}initHooks(h)" "$hooks")" == 1 ]] || { echo "$hooks: initHooks(h) not inserted once" >&2; exit 1; }

	unformatted="$(gofmt -l . | grep -v '^vendor/' || true)"
	[[ -z "$unformatted" ]] || { echo "gofmt reports: $unformatted" >&2; exit 1; }
	go mod tidy
	go build ./...
	go test ./internal/hooks/
)

# The copy holds the checkout plus the generator's changes: mirror it back,
# deletions included, leaving .git and .claude alone.
rm -rf "$tree/.git"
rsync -a --delete --exclude .git --exclude .claude "$tree/" ./
echo "generated; review git diff"
