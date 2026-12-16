# Synthetic responses

Account, order, transaction and user-preference responses for `liveshape_test.go`.
A real one would carry account data, so none is committed.

Each body is built by hand on the shape session 458's probe recorded from the live API on 2026-12-13 (`../shapes`: leaf paths and JSON types, no values), and `TestSyntheticBodiesHaveTheRecordedShape` holds it to exactly that shape.
Every value is invented: account numbers, hashes, ids, balances, quantities, prices, times.
Symbols and CUSIPs are public identifiers.

What the shapes do not record, and was chosen here:

- **Asset types.** A shape lists the fields of every instrument under one path, whatever its type. The bodies split them: positions are an EQUITY and a MUTUAL_FUND (one Go type, AccountsBaseInstrument, told apart by assetType), order legs EQUITY; a transaction's transfer items are a CURRENCY fee and an OPTION whose deliverable is a COLLECTIVE_INVESTMENT (an ETF).
- **Enum values** (order status, session, transaction type and the rest): one valid value each.
- **Times** are written with Schwab's `+0000` offset (phase 42, D2).
- **`order.json`** is one element of the orders list, and **`transaction.json`** the transactions list: `getOrder` and `getTransactionsById` were not probed. The spec says `getTransactionsById` answers an array.
- **Movers.** `movers-spx.json` is market data, but the recorded body (`testdata/live/movers-spx.json`) holds no rows. Its rows carry the fields go-schwab-feed read from a live movers response in market-data phase 23 (`internal/schwab/movers_test.go` there), with invented values. A recording with rows should replace it.
