# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.0] - 2026-12-15

### Fixed (market-data phase 42)

- **Option contracts keep their prices.** `OptionContractObject` now has Schwab's field names: `Bid`, `Ask`, `Last`, `Mark` (was `BidPrice`, `AskPrice`, `LastPrice`, `MarkPrice`, which no response carries, so they were always nil) and `InTheMoney`, `Mini`, `NonStandard`, `PennyPilot` (were `Is...`). Breaking for code that read the old fields.
  New contract fields: `BidAskSize`, `ExtrinsicValue`, `ExerciseType`, `High52Week`, `Low52Week`, `BreakEven`, `Ssid`.
- **Option chains** carry `NumberOfContracts`, `IsChainTruncated`, `DividendYield`, `AssetMainType`, `AssetSubType`, `EthOptionEligible`, `HasBinaryOptions`.
- **Price history with `needPreviousClose`** decodes: `CandleList.PreviousCloseDate` is a `*float64` (epoch milliseconds), since Schwab sends it in exponent form.

### Added

- `scripts/generate.sh` regenerates the SDK reproducibly: Speakeasy pinned at 1.696.0, `.speakeasy/gen.yaml` committed at the repo root, and the `initHooks(h)` call the generator omits on this plan put back (`docs/OVERLAY_STRATEGY.md`, "Workflow"). The stale `go-schwab-api-individual-go/.speakeasy` config (floating `speakeasyVersion: latest`) is removed.
- `liveshape_test.go`: recorded live market-data responses must survive the SDK's decode and re-encode, apart from a listed set of known gaps.

### Fixed (platform phase-114d)

- Every response body the SDK reads, success or error, is limited to 64 MiB (`hooks.MaxResponseBody`); a longer one fails with `ErrResponseTooLarge` and is closed, instead of being read whole into memory.
  The limit is an SDK init hook in `internal/hooks/body_limit.go`, which Speakeasy does not regenerate, wrapping whatever client `WithClient` supplies.
- `.semgrepignore` excludes the generated `internal/utils/` from the shared Semgrep rules, which `go-ci-reusable.yml` now runs: its two `io.ReadAll` calls (`readall-unbounded`) read bodies the hook bounds, and an edit there would be lost on regeneration.

### Changed (platform phase-108a)

- `.github/workflows/ci.yml` is a short caller of `chalupa-infra/.github/workflows/go-ci-reusable.yml` (Go 1.22, no secret) instead of a copied file.
  The jobs are the same plus `go test -race`, a golangci-lint job (0 findings on the current code) and a PR-title gate; the checks are now named `ci / Build & Test`, `ci / Enforce Changelog`, `ci / Lint` and `ci / Conventional PR Title`.

### Added
- **Standards**: Added `Makefile`, `.vscode/settings.json`, `PR Template`.
- **CI**: Added `.github/workflows/ci.yml` and `.revive.toml`.

### Fixed
- **CI**: Removed legacy `StartYourLab` git URL rewrite rule ([#](https://github.com/Chalupa-Tech/go-schwab-api-individual/commit/HEAD)).

## [0.1.0] - 2026-01-30
### Added
- **New SDK**: Regenerated SDK using Speakeasy to match current Schwab API spec.
- **Hooks**: Implemented `URLRewriteHook` to handle `getPriceHistory` and `getChain` URL path corrections (/trader/v1 -> /marketdata/v1).
### Added
- **Docs**: Added `docs/OVERLAY_STRATEGY.md` formalizing the spec patching process.
- **Scripts**: Added `scripts/validate_consumer.sh` for downstream integration testing.
- **CI**: Added `.github/workflows/sdk-validation.yaml` validation workflow.
- **Versioning**: Added Versioning strategy to README.

### Changed
- **Validation**: Added standardized `.agent/validate.sh` scaffolding.

### Fixed
- Fixed critical generator bug (`package undefined`).
- Fixed broken internal imports globally.
