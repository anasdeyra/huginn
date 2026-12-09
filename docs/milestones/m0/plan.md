# M0 Foundations: plan

Status: done on 2026-11-24, on branch `m0`, ready to merge. Results are in [log.md](log.md) and [benchmarks.md](benchmarks.md).

## Goal

Build everything M1 needs, so that the Air France-KLM NDC adapter reaches search to ticket by writing only the adapter, with no engine change. That is the target in [adapters.md](../../adapters.md): a standards-compliant carrier reaches search and book with no change to engine code.

M0 stops there. Anything only a later milestone needs is deferred (see "Out of scope").

## In scope

| Package | What M0 builds |
|---|---|
| `air` | The whole public contract: every type in the design docs, every `air.Client` method, the error codes, money with the ISO 4217 table, and the small model rules (itinerary key D47, `Public` D36, order status D42, price guard helper D46). Names are fixed here |
| `adapter` | Operation interfaces, `Conn`, `OfferState`, `OrderState`, the descriptor schema: parse, validate, narrow-only merge (D54, D63), hash (D56), three-state flags (D61), and the check that an adapter implements every operation it declares |
| `adapter/adaptertest` | A scriptable fake adapter, used by engine tests and benchmarks |
| `store` | The `Storage` hook and its SQLite implementation: offers with TTL, orders, descriptors by hash, write leases (D41), idempotency keys (D40) |
| `internal/transport` | The HTTP client stack each Connection gets: in-memory limiter with priority (D26, D27), read-only retries (D18), recording through `ExchangeRecorder` with redaction, and a replay transport for fixture tests |
| `huginn` (root) | The engine (D64): `New`, options, `Scope`, `ConnectionRef` (D67), the hooks, and `For(scope)`. Wired operations: `Search`, `Price`, `Book`, `Pay`, `Retrieve`, with descriptor refusals, offer processors, interceptors, idempotency, leases, the Book timeout rule and the write-timeout reconcile (D18), and the fare copy on Book and Retrieve (D31) |
| benchmarks | Engine overhead per supplier response (D19) with the fake adapter, and XML decoding on the two recorded NDC[X] samples (D65) |

## Out of scope

| Deferred | Until |
|---|---|
| Search cache, singleflight and the `Cache` hook (D23, D28) | M3 |
| Shared price tier, `PriceRequest.Shared`, `ItineraryPricer` routing (D30, D51). `Price` with `Shared` set returns `unsupported` | M3 |
| Dedupe, `merge` events, channel preference (D47) | M3 |
| Circuit breakers | M3 |
| Corporate codes in the engine (D37). Until then a Connection addressed by a code gets no offers and coverage `corporate_unsupported`, so a corporate traveller never sees public fares as their deal | When an adapter needs it (M1 or M2) |
| `carriers` override at routing time. The merge routine exists | After v1, with NDC[X] |
| Servicing in the engine: `SeatMap`, `Services`, `AddServices`, `Reshop*`, `PassengerUpdate`, `QuoteCancel`, `Cancel`. The methods exist and return `unsupported` | M2 |
| OpenTelemetry, Prometheus | M5 |
| HTTP server, config file, `huginn serve` | M5 |
| Conformance suite. M0 has the registration check and replay transport it will build on | M5 |
| PCI vault proxy. The `Transport` hook exists, default direct HTTPS | When card payments land |

## Choices fixed for M0

Decisions that meet the decision-log bar are D63 to D67, plus clarifications to D18, D46 and D58. The rest are implementation choices, listed here.

- **Go.** `go 1.26` in `go.mod` (D16). The toolchain here is Go 1.27.4 at `/usr/local/go/bin`, which is not on `PATH` by default.
- **Dependencies.** `modernc.org/sqlite` (pure Go, D15) and `go.yaml.in/yaml/v3` for descriptor YAML. No others without asking.
- **IDs.** Engine offer and order IDs come from `crypto/rand.Text()`.
- **Storage bodies.** JSON of `air` values (D66).
- **Descriptor.** YAML is parsed into a generic tree. Merge (D54, D63) and hash (D56) work on the tree. A strict decode into a typed struct validates the schema and the closed vocabularies and gives the engine typed reads. Three-state flags are `*bool` (D61).
- **Card data.** `air.Card` redacts itself in `String`, `GoString`, `LogValue` and `MarshalJSON`. So no log line, stored JSON or idempotency hash ever carries card values.
- **Redaction** applies to recorded copies only. The real request is untouched. It masks headers (`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie` and headers the adapter names), every occurrence of the Connection's credential values, XML elements and JSON keys the adapter names (identity documents, card fields), and any Luhn-valid run of 13 to 19 digits.
- **Exchange format.** `Exchange.Request` and `Exchange.Response` hold the redacted HTTP/1.1 wire text (`net/http/httputil` dumps), so replay reads them back with `http.ReadResponse`.
- **Cassette.** A directory of `NNNN-<operation>.req.http` and `NNNN-<operation>.res.http` files. Replay serves responses in order and fails on an operation mismatch.
- **Operation in context.** The engine puts the operation name and its kind (read or write) in the context before calling an adapter. The transport reads them for retries (reads only), limiter priority (writes and order reads first) and recording.
- **Timeouts.** Each adapter call runs with the earlier of the caller's deadline and the descriptor's `limits.timeout_ms` for its kind.
- **Price guard (D46).** `air.CheckExpectedTotal(expected *Money, actual Money) error` returns `price_changed` with the new total. Adapters call it at the last point before money moves.
- **Idempotency hash.** SHA-256 of the request's JSON with `IdempotencyKey` cleared. Card fields are already redacted by their JSON encoding.
- **Fare copy (D31).** At Book, each order item fare component is matched to the offer fare component with the same segment refs whose offer item covers the order item's passengers. At Retrieve, it is matched to the stored order item with the same ID and segment refs. A zero field is filled from the match, and its name is added to `FromBooking`. `Net` is copied only when `FareType` was filled.
- **Default offer expiry.** An offer whose supplier states no expiry gets one 20 minutes after it was received, set on the offer itself, so the caller sees when Huginn will refuse it.
- **Passenger refs.** A search passenger with no `Ref` gets `P1`, `P2`… by position before any adapter runs, so offers and Book always share refs.
- **Expired offers.** `GetOffer` returns `ErrExpired` for a record past `ExpiresAt`, so the engine can answer `offer_expired`. Rows expired for over an hour, and idempotency keys past their TTL, are deleted on the next write. There is no background job (D43).

Known limits, each marked in code with a `shortcut:` comment:

- An idempotency key left in progress by a crashed process answers `request_in_progress` until its 24-hour TTL ends. Upgrade when Book reconciliation lands (Open, D18).
- Offer processors are trusted not to change amounts (D49). The engine does not check.

## Phases

One Sonnet agent per phase, in order, except phases 2 and 3, which ran in parallel. Each phase ends green before the next starts. Phase 5 is split in two for a review checkpoint.

| # | Phase | Delivers | Depends on |
|---|---|---|---|
| 1 | [`air` contract](phases/01-air.md) | `go.mod`, package `air` with tests | none |
| 2 | [Adapter SDK and descriptor](phases/02-adapter.md) | package `adapter` with tests | 1 |
| 3 | [Store](phases/03-store.md) | package `store`, SQLite implementation, shared Storage test suite | 1 |
| 4 | [Transport](phases/04-transport.md) | `internal/transport`: limiter, retries, recording, redaction, replay. The root package re-exports its hook types as aliases in phase 5 | 2 |
| 5a | [Engine core and search](phases/05a-engine-search.md) | root package `huginn`: `New`, options, hooks, `Scope`, Connection runtime, `Search`, interceptors, offer processors; `adapter/adaptertest` | 1 to 4 |
| 5b | [Engine order flow](phases/05b-engine-orders.md) | `Price`, `Book`, `Pay`, `Retrieve`: idempotency, leases, error mapping, write-timeout reconcile, fare copy | 5a |
| 6 | [Benchmarks](phases/06-benchmarks.md) | engine overhead and XML decoding results, recorded in `benchmarks.md` | 5 |

Each phase brief is written just before dispatch, after the previous phase is reviewed, and saved verbatim under `phases/`.

### Exit checks per phase

1. **`air`.** Every type and method named in architecture.md and domain-model.md exists. Tests cover money (currency mismatch, excess decimals for 0-, 2- and 3-decimal currencies, unknown codes), price reconciliation, itinerary key (leading zeros, codeshares stay apart), order status derivation, `Public`, card redaction, the price guard and request validation.
2. **`adapter`.** The adapters.md example descriptor parses. Merge tests cover lists, maps, booleans, `false` removing an operation, numbers taking the min and a string mismatch failing (D63). The hash is stable across key order. An adapter that declares an operation it does not implement is refused, and so is a reserved operation (D55).
3. **`store`.** One test suite, run against SQLite in a temp file: Owner isolation, `ErrExpired`, batch insert, descriptor no-op rewrite, lease busy and expiry, idempotency replay, `ErrKeyReused` and `ErrInProgress`, and the lazy purge.
4. **Transport.** Retries only reads and never past the deadline. The limiter serves writes before shopping and returns `ErrRateLimited` at the deadline. Recorded copies are redacted for every rule above. A cassette recorded by the recorder replays.
5. **Engine (5a and 5b).** With the fake adapter: search streams offers then `done` with one coverage entry per Connection, a slow Connection times out without blocking the rest, and refusals land in coverage. Price, Book (instant and hold), Pay and Retrieve run through the store. Idempotent replays never call the adapter twice. A second write gets `order_busy`. A Book timeout gives `ambiguous_outcome`. A Pay timeout returns `ambiguous_outcome` with the retrieved order. Another Owner gets `not_found`. Expired offers give `offer_expired`. Fare fields are filled per D31.
6. **Benchmarks.** Results for both NDC[X] samples and for engine overhead at 400 offers per response, with p99. The XML decoding approach is decided in decisions.md, and D19 is confirmed or revised.

Every phase: `gofmt` clean, `go vet ./...` clean, `go test -race ./...` green.

## Process

- **Roles.** Opus plans, writes the briefs, reviews and keeps the docs. Sonnet writes the code and its godoc. Agents never edit `docs/`. They report any deviation, and Opus decides and records it.
- **Review.** After each phase Opus runs the checks, reads the diff, fixes small findings itself or sends a follow-up, records the outcome in [log.md](log.md) and commits the phase on `m0`.
- **Decisions.** A choice that is hard to reverse, surprising and a real trade-off goes into decisions.md. Anything smaller goes into this plan or the log.

## Done when

- All phases are committed on `m0` with green checks.
- Benchmarks are recorded and the XML decoding question is closed.
- architecture.md and domain-model.md show the names M0 fixed, where they differ from the sketches.
- The README status line says M0 is done, and the branch is ready to merge.
