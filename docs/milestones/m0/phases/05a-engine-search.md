# Phase 5a brief: engine core and search

Dispatched to a Sonnet agent on 2026-11-24. This is the prompt it received, verbatim.

---

You are implementing phase 5a of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code.

## Goal

Create the engine in the root package `huginn` (D64): construction, hooks, Scope, the per-Connection runtime and `Search`. Also create `adapter/adaptertest`, a scriptable fake adapter. Phase 5b, a later run, adds `Price`, `Book`, `Pay` and `Retrieve` on top of what you build, so leave clean seams for it.

## Read first

1. `docs/milestones/m0/plan.md`: all of it, especially "Choices fixed for M0" and "Out of scope".
2. `docs/architecture.md`: all of it. "Search flow", "Many users, one engine" and "Extension points" are the spec for this phase.
3. `docs/decisions.md`: D13, D22 to D28, D37, D49, D56, D58, D61, D64, D67.
4. The packages already written: `air` (the contract), `adapter` (interfaces, `Descriptor`, `Check`, state helpers), `store` (the `Storage` hook and `OpenSQLite`), `internal/transport` (`Op`, `Limiter`, `ExchangeRecorder`, `New(Config)`). Read their exported API before designing. Do not change them; if one must change, stop and report why.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. No new dependency, and do not run `go get` or `go mod tidy`.

## Tasks

1. **Hooks and scope** in the root package:
   - `Scope{Owner string, Connections []ConnectionRef}` and `ConnectionRef{ID, Adapter, LimitKey string, Restrict []byte}` (D24, D67). An empty `LimitKey` means the Connection ID (D26).
   - `CredentialProvider` as sketched in architecture.md, plus `StaticCredentials`, a map-based provider. A Connection missing from it gets an empty map.
   - `Limiter`, `Priority` (with its constants), `ErrRateLimited`, `ExchangeRecorder` and `Exchange` as type aliases of the `internal/transport` types.
   - `Transport func(connectionID string) http.RoundTripper`, `Interceptor`, `Call` and `OfferProcessor` as sketched.
2. **Construction.** `New(opts ...Option) (*Engine, error)` with `WithAdapter` (D22: runs `adapter.Check`, refuses a duplicate name), `WithStorage` (default: SQLite `:memory:`), `WithCredentials`, `WithLimiter` (default: one shared `transport.NewMemoryLimiter()`), `WithRecorder`, `WithTransport`, `WithInterceptor` and `WithOfferProcessor`. `(*Engine).For(scope) air.Client` returns a cheap value bound to the Scope (D24).
3. **Connection runtime.** For a `ConnectionRef`, the engine resolves:
   - the adapter by name;
   - the merged descriptor: the adapter's descriptor narrowed by `Restrict`, cached by adapter name plus restrict bytes (D67). Each merged descriptor is written once to `Storage.PutDescriptor` under its hash (D56);
   - credentials from the `CredentialProvider`, fetched on first use and cached by Connection ID. Drop the cached entry when an adapter returns `adapter.ErrAuth`, so the next call refetches (D25);
   - the `*http.Client` from `transport.New`, with the limit key, `limits.max_tps`, credential values, the adapter's `Redaction` if it implements `adapter.Redactor`, the `Transport` hook's round tripper, the shared limiter and the recorder. Cache it, because building it compiles regexes;
   - an `adapter.Conn` from all of the above.
   Release cached runtime state of Connections idle for over 10 minutes, swept lazily during calls with no background goroutine (D25, D43).
4. **Calling an adapter.** One helper every operation uses: it puts the `transport.Op` (name and kind) in the context and applies the earlier of the caller's deadline and the descriptor's `limits.timeout_ms` for that kind (`read` for shopping and order reads, `write` for writes). No descriptor timeout means no extra deadline.
5. **Interceptors** wrap every `air.Client` method, outermost first, like HTTP middleware. For `Search`, `next` runs the whole search and yields events to the consumer from inside, so an interceptor sees the full duration and can change the context.
6. **Search** (D13, D58, architecture.md "Search flow"):
   - Validate the request (`air.SearchRequest.Validate`). An invalid request yields one `invalid_request` error and stops. Give passengers with no `Ref` the refs `P1`, `P2`… by position, on a copy.
   - Per Connection, in Scope order, before calling its adapter: shop must be offered in state `shop`; the trip type (one slice: `one_way`; two slices where the second reverses the first: `return`; otherwise `multi_city`), `max_slices`, `max_passengers` and `passenger_types` must fit the descriptor. Otherwise that Connection gets coverage `unsupported` and no call (D58, clarified). A Connection addressed by a corporate code gets coverage `corporate_unsupported` and no call: corporate codes are deferred, and a corporate traveller must never see public fares as their deal (D37). An unknown adapter name gives coverage `failed`.
   - Fan out one goroutine per remaining Connection. Each iterates its adapter's `Shop` batches. For each batch: give every offer a new ID (`crypto/rand.Text()`), its Connection ID and descriptor hash, and a default expiry of 20 minutes from now when the supplier stated none; apply the filters the engine owes (below); run the offer processors for the Scope (filter and sort only, D49); store the batch with one `PutOffers` call (JSON bodies, D66, plus each offer's state blob, keyed by the Scope's Owner); then emit an `offers` event.
   - Filters the descriptor's `shop.filters` does not list are applied by the engine on the results, and the Connection's coverage lists them in `FilteredLocally` (D58): `cabin` keeps offers whose fare components all have that cabin or none stated, `carriers` keeps offers whose every segment's marketing carrier is listed, and `direct_only` keeps offers whose every journey has one segment.
   - A Connection that fails emits a `connection_failed` event with its coverage. Status: the deadline passed gives `timeout`; `transport.ErrRateLimited` gives `rate_limited`; `adapter.ErrAuth` gives `auth_failed` and drops cached credentials; a credential provider error or anything else gives `failed`. Offers already emitted stay valid.
   - The last event is always `done`, with one coverage entry per Connection in Scope order: source `live`, status, offer count, latency (D13).
   - If the consumer stops early, cancel every adapter call and wait for the goroutines to finish before returning. No goroutine may outlive the iterator.
7. **Other `air.Client` methods.** `Price`, `Book`, `Pay` and `Retrieve` return `unsupported` for now, in a way phase 5b can replace without touching your code beyond those four methods. The servicing methods (`SeatMap`, `Services`, `AddServices`, `Reshop`, `ReshopQuote`, `ReshopConfirm`, `PassengerUpdate`, `QuoteCancel`, `Cancel`) return `unsupported` with a `shortcut:` comment saying they are wired in M2.
8. **`adapter/adaptertest`**: a fake adapter for engine tests and benchmarks. It implements `Shopper` and `Booker`, ships a valid descriptor declaring `shop`, `price`, `book` (hold supported), `pay` and `retrieve`, and is scripted through function fields with sensible defaults, so a test can override one operation:
   - default `Shop` yields one batch of N generated, realistic offers: a return trip, two segments per journey, one offer item for all passengers, fare components with fare basis, booking class, cabin, fare family, fare type and conditions, a reconciling `Price`, and an expiry;
   - default `Price` returns the same offer;
   - default `Book` returns an order whose flight items mirror the offer items, held or issued per `Hold`;
   - default `Pay` marks items issued, and default `Retrieve` returns the order decoded from its state;
   - state blobs use `adapter.EncodeState`;
   - a per-operation call counter, a configurable delay, and a way to make a call fail or block until the context ends;
   - a way to set the descriptor YAML, so tests can drop operations or filters.
   Phase 5b will add order-flow tests with this fake, so keep its behaviour easy to steer.
9. **Tests** in the root package with the fake and SQLite `:memory:`:
   - one Connection: `offers` then `done`, offers stored and readable from `Storage` under the Owner;
   - two Connections, one slow: the slow one times out at the search deadline without delaying the fast one's `offers` event, and `done` reports `ok` and `timeout`;
   - refusals in coverage: shop not offered, multi-city refused, too many passengers, corporate code, unknown adapter;
   - local filtering with `FilteredLocally` set, and none when the descriptor lists the filter;
   - a `Restrict` that removes shop gives `unsupported`, and the merged descriptor's hash is on every offer;
   - `ErrAuth` gives `auth_failed`, and the next search fetches credentials again;
   - the consumer breaking after the first event leaves no goroutine running;
   - an interceptor sees `search` and can block a call; an offer processor that drops offers runs per Scope;
   - passenger refs `P1` and `P2` are assigned when missing.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: no options, caches or abstractions beyond what this brief lists. Split the root package into files by topic.
- Mark known limits with `shortcut: <the limit>, <when to upgrade>` comments.

## Rules

- Do not edit `docs/`, `air/`, `adapter/` (except creating `adapter/adaptertest/`), `store/`, `internal/`, `go.mod` or `go.sum`. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.

## Report

Reply with at most 350 words: the files you created, the public API of the root package and of `adaptertest` (one line per exported identifier), the seams phase 5b should use, every choice you made where the docs were silent (with the reason), anything you could not do, and the last lines of the test output.
