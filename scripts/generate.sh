#!/usr/bin/env bash
# Regenerate the SDK from Schwab's two saved specs and openapi-overlay.yaml.
#
#   scripts/generate.sh
#
# Steps: merge the two specs, apply the overlay, generate Go into the repo
# root with .speakeasy/gen.yaml, then undo the two things the generator does
# that this repo does not want (below). Run it from a clean tree and read
# `git diff` afterwards: a change outside the types the overlay patched means
# the generator changed, not the overlay.
#
# The Speakeasy CLI is pinned: 1.696.0 (generator 2.799.0) is the version
# that reproduces the committed code. Another version stops the script; pass
# SPEAKEASY_ANY_VERSION=1 to try one, and expect a larger diff.
#
# What the generator does that is put back here:
# - It omits `initHooks(h)` from internal/hooks/hooks.go: SDK hooks are a
#   Business-plan feature and this workspace is not on that plan. Without the
#   call the hooks in internal/hooks (the 64 MiB body limit, the time-format
#   fix) are never registered. The line is re-inserted; TestNewRegistersBodyLimit
#   fails if it is ever missing.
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

speakeasy merge -s docs/account-access.openapispec.json -s docs/market-data.openapispec.json -o "$work/merged.yaml"
speakeasy overlay apply -s "$work/merged.yaml" -o openapi-overlay.yaml >"$work/modified.yaml"

cp go.mod "$work/go.mod"
cp go.sum "$work/go.sum"
speakeasy generate sdk -s "$work/modified.yaml" -o . -l go
cp "$work/go.mod" go.mod
cp "$work/go.sum" go.sum

hooks=internal/hooks/hooks.go
if ! grep -q '^	initHooks(h)$' "$hooks"; then
	# The anchor is the end of New(): the hook lists, then `return h`.
	anchor="$(grep -c '^		afterErrorHook:    \[\]afterErrorHook{},$' "$hooks" || true)"
	if [[ "$anchor" != 1 ]]; then
		echo "$hooks: New() no longer looks as expected; put initHooks(h) back by hand and update $0" >&2
		exit 1
	fi
	awk '
		{ print }
		/^		afterErrorHook:    \[\]afterErrorHook\{\},$/ { seen = 1; next }
		seen && /^	}$/ { print ""; print "	initHooks(h)"; seen = 0 }
	' "$hooks" >"$work/hooks.go"
	mv "$work/hooks.go" "$hooks"
	grep -q '^	initHooks(h)$' "$hooks" || { echo "$hooks: initHooks(h) not inserted" >&2; exit 1; }
fi

gofmt -l . | grep -v '^vendor/' && { echo "gofmt reports the files above" >&2; exit 1; } || true
go mod tidy
go build ./...
echo "generated; review git diff"
