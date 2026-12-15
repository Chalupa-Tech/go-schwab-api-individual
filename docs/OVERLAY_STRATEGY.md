# Overlay-First Strategy

## Purpose
The Charles Schwab Trader API OpenAPI specification contains critical schema errors and type mismatches that prevent the generation of a functional Go SDK. To address this without manually patching generated code (which is brittle and hard to maintain), we use an **Overlay-First Strategy**.

This strategy involves applying a standard `openapi-overlay.yaml` to the upstream `openapi.yaml` before code generation. This ensures that:
1.  The upstream spec generally remains the source of truth.
2.  Our fixes are explicit, versioned, and reproducible.
3.  We can easily audit what we have changed.

## Workflow
Generation is one script, `scripts/generate.sh`, run from a clean tree:

1.  **Merge**: `speakeasy merge` joins `docs/account-access.openapispec.json` and `docs/market-data.openapispec.json`.
2.  **Overlay**: `speakeasy overlay apply` applies `openapi-overlay.yaml`.
3.  **Generate**: `speakeasy generate sdk -l go -o .` with `.speakeasy/gen.yaml`, which sets the package (`schwab`), the class (`SDK`) and the module path so the output matches the committed code.
4.  **Put back** what the generator leaves out: the `initHooks(h)` call in `internal/hooks/hooks.go` (SDK hooks are a Business-plan feature; without the call no hook in `internal/hooks` is registered, and `TestNewRegistersBodyLimit` fails) and the repo's own `go.mod`/`go.sum`.

The Speakeasy CLI is pinned at 1.696.0 (generator 2.799.0), the version that reproduces the committed code; the script refuses another.
After it runs, `git diff` should touch only the types the overlay changed. A diff anywhere else means the generator changed, not the overlay: stop and look before committing.
Generation needs a Speakeasy login (`speakeasy auth login`); a key unused for 30 days is revoked and has to be created again.

`liveshape_test.go` decodes recorded live responses (`testdata/live`, public market data only) into the SDK's types, encodes them again and fails on any path that is dropped, invented or retyped beyond the list of known gaps beside each body.

## Patch Catalog
The following table lists the patches currently applied in `openapi-overlay.yaml`.

| Patch ID | Target Component | Issue Description | Fix Applied |
| :--- | :--- | :--- | :--- |
| **1** | `OptionDeliverables` | `deliverableUnits` is defined as wrong type/missing format. | Enforced `type: number`, `format: double`. |
| **2** | `OptionContractObject` | `OptionContract` is a massive union but needs a base object definition. | Created a concrete `OptionContractObject` schema with all fields. |
| **3** | `OptionContract` | `OptionContract` was not correctly defining its polymorphic nature. | Converted to `oneOf` targeting `OptionContractObject` (single) vs Array of Objects. |
| **4-5** | `Servers` & Paths | Incorrect base URLs for Market Data vs Trader API. | Defined explicit servers and routed `/quotes`, `/chains`, etc., to `marketdata/v1`. |
| **6** | `Future` / `Index` | Circular dependency in `allOf` references causing panic. | Replaced circular `$ref` with strict `#/components/schemas/TransactionBaseInstrument`. |
| **7** | `AccountEquity/MutualFund` | Go struct naming collision. | Added `_type` discriminator property to force unique struct generation. |
| **8** | `isInCall` | Fields defined as `string` or `number` but behave as `boolean`. | Forced `type: boolean` on `Margin` and `Cash` balance objects. |
| **2** (rev. phase 42) | `OptionContractObject` | Patch 2 named the contract's prices `bidPrice`, `askPrice`, `lastPrice`, `markPrice` and its flags `isInTheMoney`, `isMini`, `isNonStandard`, `isPennyPilot`; the live response sends `bid`, `ask`, `last`, `mark`, `inTheMoney`, `mini`, `nonStandard`, `pennyPilot`, so the SDK left them nil (D1). | Schwab's names; added `bidAskSize`, `extrinsicValue`, `exerciseType`, `high52Week`, `low52Week`, `breakEven`, `ssid`. |
| **9** | `OptionChain` | The live chain sends fields the spec omits, among them `isChainTruncated`. | Added `numberOfContracts`, `isChainTruncated`, `dividendYield`, `assetMainType`, `assetSubType`, `ethOptionEligible`, `hasBinaryOptions`. |
| **10** | `CandleList.previousCloseDate` | Sent in exponent form (`1.7968824E12`), which does not decode into `int64`, so the whole price history failed (D3). | `type: number`, `format: double`. |

## Adding a New Patch
To fix a new issue:
1.  Identify the JSONPath to the problematic node in `openapi.yaml`.
2.  Create a new entry in `openapi-overlay.yaml` under `actions`.
3.  Run the generation script (or `speakeasy overlay apply` manually) to verify the `openapi-modified.yaml` output.
4.  Regenerate the SDK and test.

### Example
```yaml
  - target: $.components.schemas.SomeBrokenField.type
    update: boolean
```
