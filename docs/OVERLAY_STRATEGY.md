# Overlay-First Strategy

## Purpose

Schwab's two OpenAPI specs do not match what the live API sends: fields are missing or misnamed, types are wrong, and two responses have another shape.
We never edit the saved specs or the generated code.
Every fix is an action in `openapi-overlay.yaml`, applied before generation, so the specs stay Schwab's, the fixes are explicit and reviewable, and regeneration reproduces the committed client.

## Where the specs come from

`docs/account-access.openapispec.json` and `docs/market-data.openapispec.json` are Schwab's own, from the developer portal (it needs the operator's login).
On the portal, each API product's specification page loads its spec as one JSON request to the API gateway, named after the product ("Retail Trader API Production", "Market Data Production").
That response wraps the spec in an object whose `specification` field holds it as a string, beside the app's real key and secret: save only `specification`, and delete the downloaded response.
Checked 2026-12-16: both saved specs equal the portal's (`TraderApi-Prod_05-11-2024.yaml`, `TraderApi-MDIS-03-21-2024(4).json`).

## Workflow

Generation is one script, `scripts/generate.sh`, run from a clean tree; it needs no account or login.

1. **Merge.** `internal/specmerge` joins the two specs. Each names one server, `https://api.schwabapi.com` plus a base path (`/trader/v1`, `/marketdata/v1`); the merged spec has the host as its server and every path prefixed with its own base path, so one client reaches both APIs and no operation can go to the other's. A component both specs define differently stops the merge, except in the members `sameMeaning` lists (the correlation-id header's wording, example and `required`; the portal's `client_id` in the oauth URL). It also refuses a key given twice, content after a document, two paths that are one route, a tag defined twice differently, a `$ref` outside `#/components/` or an `operationRef`, and a PATCH, HEAD, OPTIONS or TRACE operation (action 0 removes only POST, PUT and DELETE).
2. **Generate.** oapi-codegen, pinned in `tools/go.mod` (v2.9.0), reads `oapi-codegen.yaml`: it applies `openapi-overlay.yaml` to the merged spec, keeps the 19 operations listed there, and writes `schwab.gen.go`. Every OpenAPI `number` is a `float64` (`type-mapping`), never the generator's default `float32`.
3. **Test in the copy.** The copy is built from the commit (`git archive`, so no uncommitted or ignored file reaches it), without its `schwab.gen.go`, with `GOWORK=off`. The script builds, vets and tests it, requires the guarding tests to report a pass by name, and only then copies back `schwab.gen.go`, `go.mod` and `go.sum`, each with an atomic rename, if the checkout has not changed. CI's Validation job runs the script and fails on any difference from the committed client.

After it runs, `git diff` should touch only what the overlay changed. A diff anywhere else means the generator changed, not the overlay: stop and look before committing.

Overlay targets are RFC 9535 JSONPath (oapi-codegen v2.9.0 and later), and an action whose target matches nothing stops generation.

## Tests that hold the client to Schwab's responses

- `liveshape_test.go` serves a response body to each of the 19 operations in `oapi-codegen.yaml` through `New`, resolves every union with the reader a caller uses (`Contracts`, `Value`, `ValueByDiscriminator`; a union with none fails the test), encodes the result again and fails on any path dropped, invented or retyped beyond the gaps listed beside each body (none at present). Market-data bodies are recorded from the live API (`testdata/live`); account, order, transaction and preference bodies are synthetic (`testdata/synthetic`), held to the shapes the live API was recorded with (`testdata/shapes`, each body to the recording of every operation it is served to) by `TestSyntheticBodiesHaveTheRecordedShape`. A string is compared exactly, except in a `time.Time` member, where the same instant passes. A member sent as `null` may come back absent and an absent one as `null`: the types read both as nil (see "Known limits").
- `noorders_test.go` fails if a generated method sends anything but GET, if the client's operations differ from `oapi-codegen.yaml`, or if an order-entry operation or the order request body appears in `schwab.gen.go`.
- `options_test.go` and `transport_test.go`: every option contract and price is kept, and the guard (GET only, body limit, time handling, media types, refusals) works through the generated client.

## Patch Catalog

Actions in the order `openapi-overlay.yaml` applies them.

| Patch | Target | Issue | Fix |
| :--- | :--- | :--- | :--- |
| **0** (phase 48) | every operation but GET | The client must not be able to create, change, cancel or preview an order. | Removes `$.paths.*.post`, `.put` and `.delete` (placeOrder, replaceOrder, cancelOrder, previewOrder), and `OrderRequest`, which only they use and which the generator's pruning keeps because it refers to itself. A wildcard, so a write a newer spec adds is removed too. |
| **1** | `OptionDeliverables` | `deliverableUnits` has the wrong type. | `type: number`, `format: double`. |
| **2** | `OptionContractObject` | `OptionContract` needs a concrete contract object. | Defines `OptionContractObject` with every field. |
| **2** (rev. phase 42) | `OptionContractObject` | The spec's names `bidPrice`, `askPrice`, `lastPrice`, `markPrice`, `isInTheMoney`, `isMini`, `isNonStandard`, `isPennyPilot` never appear in a response; the live chain sends `bid`, `ask`, `last`, `mark`, `inTheMoney`, `mini`, `nonStandard`, `pennyPilot` (D1). | Schwab's names; adds `bidAskSize`, `extrinsicValue`, `exerciseType`, `high52Week`, `low52Week`, `breakEven`, `ssid`. |
| **3** | `OptionContract` | A strike holds an array of contracts (every recorded response) or, per the spec's intent, one object. | `oneOf` `OptionContractObject` or `OptionContractList`. Phase 48 named the array `OptionContractList` (it generated as `OptionContract1`), so a strike reads with `AsOptionContractList`. |
| ~~4-5~~ | servers, per-operation routing | Market data and the Trader API have different base paths. | Removed in phase 48: `internal/specmerge` prefixes every path with its API's base path, so routing is part of the path. The two actions would now match nothing. |
| **6** | `Future`, `Index` | Circular `allOf` references. | `$ref` to `TransactionBaseInstrument`. Phase 48 rewrote the targets as `allOf[0]['$ref']`: the RFC 9535 reader rejects `.$ref`. |
| ~~7~~ | `AccountEquity`, `AccountMutualFund` | A Speakeasy struct-naming collision. | Removed in phase 48: the patch only added a `_type` field no response carries. oapi-codegen generates both as aliases of `AccountsBaseInstrument`, one Go type: `ValueByDiscriminator` picks by `assetType`, and the value's `AssetType` says which it is. |
| **8** | `isInCall` | Typed `string` or `number`; sent as a boolean. | `type: boolean` on `MarginInitialBalance`, `MarginBalance` and `CashInitialBalance`. Phase 48 removed the `CashBalance` action: `CashBalance` has no `isInCall`, so it never matched (Speakeasy ignored it silently). |
| **9** (phase 42) | `OptionChain` | Chain-level fields the spec omits, among them `isChainTruncated`. | Adds `numberOfContracts`, `isChainTruncated`, `dividendYield`, `assetMainType`, `assetSubType`, `ethOptionEligible`, `hasBinaryOptions`. |
| **10** (phase 42) | `CandleList.previousCloseDate` | Sent in exponent form (`1.7968824E12`), which does not decode into an integer (D3). | `type: number`, `format: double`. |
| **11** (phase 48) | quotes, expirations, instruments | Market-data fields the live API sends and the spec omits (phase 42's list), and the CUSIP lookup's envelope. | `Expiration.expirationDate`; `Fundamental.lastEarningsDate`, `sharesOutstanding`; `postMarketChange`, `postMarketPercentChange` on equity and option quotes; `QuoteMutualFund.lastPrice`; `optionable`, `ethOptionEligible` (and `hasBinaryOptions` on an index) in the references; `ReferenceOption.underlyingAssetType`; `fundamental` on an index quote; `regular` on an option quote. The CUSIP lookup answers `{"instruments": [...]}`, not one instrument: both instrument responses are `InstrumentsResponse`. |
| **12** (phase 48) | account, orders, transactions | Account-side fields the live API sends and the spec omits (phase 42's list, and the fields decoding reached once D2 was fixed). | `Account.aggregatedBalance` (`AggregatedBalance`); `isPortfolioMargin`, `isIntradayMargin`; 14 balances on `MarginBalance` (current cash and liquidation value among them); `uniformSymbol` on account instruments; `OrderActivity.activityId`; `Transaction.qualifiedDividend`; `closingPrice`, `status`, `uniformSymbol` on transaction instruments. |
| **13** (phase 48) | `GET /userPreference` | Answers one object; the spec says an array (D4). | The response is `UserPreference`; `UserPreferenceAccount` gains `hasForexAccount`, `hasFuturesAccount`, `lotSelectionMethod`. |
| **14** (phase 48) | every error response | A generated parser that fails to decode an error body (the spec's `Error.id` is a UUID, for one) returns an error and no response, losing the status, the correlation id and the body. | Removes the `content` of every shared error response, so no error body is decoded: a refusal is a response with `StatusCode()`, `HTTPResponse` and the raw `Body`. |
| **15** (phase 48) | `Screener` | A live movers row carries `netChange`, `netPercentChange`, `lastPrice`, `volume`, `marketShare` and `trades`; the spec names `change`, `direction`, `last`, `totalVolume` (market-data phase 23, read in go-schwab-feed). The recorded movers body has no rows, so `testdata/synthetic/movers-spx.json` carries those fields with invented values. | Adds the six fields; the spec's stay. |

Every field an action adds carries a `description` saying it is not in Schwab's spec, and the generated Go type carries it as a doc comment.

### Not in the overlay

- **Times written `+0000`** (D2: order and transaction times) are read by the guard `New` installs (`transport.go`), not by a type change: the string value of a member the types decode as `time.Time` (`dateTimeKeys`, held to `schwab.gen.go` by `TestDateTimeKeysAreTheGeneratedOnes`) that is exactly a timestamp of a real date with a colon-less offset gets the colon before decoding. Keys, other members and strings with escapes are never changed. Two of those names (`declarationDate`, `expirationDate`) are also plain strings in other types, where such a value is rewritten too: the same instant, written RFC 3339.
- **A contract price sent as the string `"NaN"`** is nil (`Contracts()` reads a contract field by field when it does not decode whole, `TestNaNPriceIsNilAndKeepsTheRest`): the rest of the contract, the strike and the chain are kept.
- **Not checked against a live response:** `getOrder` and `getTransactionsById` (their bodies are one element of the recorded lists; the spec says `getTransactionsById` answers an array), cash accounts (`CashAccount`, `CashBalance`: the recorded account is a margin account), and which asset types a position, order leg or transfer item carries (the shapes record field names, not values; the synthetic bodies use EQUITY, MUTUAL_FUND, OPTION, CURRENCY and COLLECTIVE_INVESTMENT).

## Known limits

Reviews of phase 48 named these; each is by design or outside what the client defends against.

- **Null and absent are one value.** A field sent as `null` and one not sent both decode to nil and both mean Schwab sent no value, which is how go-schwab-feed's absent-values rule reads them. A whole body of `null` on a 200 is refused (`ErrNullBody`).
- **Timestamp rewriting is by member name.** The guard rewrites a member named in `dateTimeKeys` (the names the types decode as `time.Time`) when its whole value is a timestamp with a `+0000`-style offset. `declarationDate` and `expirationDate` are also strings in `FundamentalInst` and `OptionContractObject`, where Schwab sends dates or offsets with a colon; such a value, if it ever came compact, would gain a colon and keep its instant.
- **A caller's own code is not sandboxed.** The guard bounds every request the client sends and every response it reads, including through options, request editors and redirects. A `ClientOption` written to keep the generated `*Client` and swap its doer from an editor is the caller's own code making its own requests; generated constructors other than `New` are not guarded.
- **Nested recovery stops at the contract's fields.** `Contracts` reads a contract that does not decode whole field by field; a field that does not decode (one bad `deliverableUnits` makes the whole `optionDeliverablesList`) is nil, and the contract's prices and its siblings are kept.
- **Two operations are held to list shapes.** `getOrder` and `getTransactionsById` were not recorded on their own (the privacy rule keeps the account's bodies out); their synthetic bodies are held to the list recordings. A recording of each would replace that.
- **Movers rows are synthetic.** The recorded movers body has no rows; the synthetic one carries the live field names go-schwab-feed reads.
- **`scripts/generate.sh` is a local tool.** It refuses to run on an unclean tree, re-checks HEAD and status before copying back three files by rename, and CI regenerates and compares; it does not lock the checkout against a concurrent branch switch, and an interrupted copy-back is undone with `git checkout`.
- **Callbacks are not checked.** Neither spec has one, and oapi-codegen generates no client method for a callback.

## Adding a New Patch

1. Find the node in the merged spec: run `go run ./internal/specmerge -o /tmp/merged.json docs/account-access.openapispec.json docs/market-data.openapispec.json` and read it. Paths carry their base path (`/marketdata/v1/chains`).
2. Add an action to `openapi-overlay.yaml` with an RFC 9535 target (`['$ref']`, not `.$ref`). Give every field you add a `description`.
3. Add the response that shows the problem to `testdata/live` (public market data) or `testdata/synthetic` (anything about an account), and its operation to `bodies` in `liveshape_test.go`.
4. Commit, run `scripts/generate.sh`, read `git diff`, and add a row here.

### Example

```yaml
  - target: $.components.schemas.SomeSchema.properties
    update:
      someField:
        type: boolean
        description: What it is. Not in Schwab's spec; sent by the live API.
```
