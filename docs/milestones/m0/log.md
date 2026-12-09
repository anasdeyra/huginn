# M0 log

One entry per phase: what was dispatched, what came back, what the review found and changed, and the commit. Newest last.

## Planning (2026-11-24)

Scoping session between the user and Opus. Outcomes:

- **Scope.** Lean, M1-ready: everything Air France-KLM NDC needs from search to ticket with no engine change. Deferrals are listed in [plan.md](plan.md).
- **XML benchmark.** The user supplied two Amadeus NDC[X] responses: a 534 KB `Fare_MasterPricerTravelBoardSearch` reply and a 1.6 MB `Travel_OrderReshop` reply. They contain a passenger name, birth date, session IDs and the office name, so they live in the gitignored `testdata/private/` (D65).
- **Git.** The pending design docs were committed on `main` (`8f4f252`). M0 runs on branch `m0`, one commit per phase.
- **Decisions recorded.** D63 (numbers and strings in `restrict`), D64 (root package is the engine), D65 (payloads out of git), D66 (JSON storage bodies), D67 (`restrict` in `ConnectionRef`). Clarified D18 (write-timeout return shape), D46 (adapter enforces the price guard) and D58 (per-Connection refusal in search).
- **Docs updated.** architecture.md package layout, `Coverage`, `Storage` (`PutOffers`, `ErrExpired`, `PutDescriptor`) and the Scope sketch.
- **Execution.** One Sonnet agent per phase, sequential, reviewed by Opus between phases.

## Phase 1: `air` contract (2026-11-24)

- **Brief:** [phases/01-air.md](phases/01-air.md). Sonnet, one run, 13 tool calls, about 4 minutes.
- **Delivered:** `go.mod` (`go 1.26`, no dependencies) and package `air`: 13 source files and one test file, about 1,700 lines. 13 tests pass with `-race`.
- **Agent choices accepted:**
  - `PassengerSpec.Age` is `*int`, because an infant's age is 0. architecture.md updated.
  - `PassengerSpec.Ref` may be empty in a search. The plan now says the engine assigns `P1`, `P2`… by position (phase 5).
  - `DeriveOrderStatus` gives `unknown` when an item is unknown and none is issued or held, and for an order with no items. Recorded as a refinement of D42 and in domain-model.md.
  - `CorporateCode` and `SharedPriceRequest` use the JSON key `connection`, as in http-api.md.
  - `ParseMoney` accepts extra trailing zeros, which lose nothing.
  - The currency table leaves out withdrawn codes, metals, XDR and XXX.
  - `Error.Is` matches by code.
  - `Card` also implements `fmt.Formatter`, so every verb redacts.
  - `Duration` fields encode as nanoseconds. Revisit when the HTTP API is written (M5).
- **Review fixes by Opus:**
  - `PaymentKind` used `agency_cash`, while the descriptor's `pay.methods` says `cash` (D62). It is now `cash`, `card`, `credit` and `easy_pay`, so the engine can check a payment against the descriptor with no mapping. architecture.md updated.
  - The glossary defines a fare family as a code and a name, so `FareComponent` gained `FareFamilyName`. `FareFamily` holds the code.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green.

## Phases 2 and 3, in parallel (2026-11-24)

Both depend only on `air`, so they ran at the same time in one checkout. To keep the two agents from racing on `go.mod`, Opus added both dependencies first: `modernc.org/sqlite` v1.63.0 and `go.yaml.in/yaml/v3` v3.0.6. `go get` raised the `go` line to `go 1.26.0`. Each agent tested only its own package.

### Phase 2: adapter SDK and descriptor

- **Brief:** [phases/02-adapter.md](phases/02-adapter.md). Sonnet, 12 tool calls, about 5 minutes.
- **Delivered:** package `adapter`: the operation interfaces, `Adapter`, `Redactor`, sentinel errors, state blob helpers, `Check`, and the descriptor with `Load`, `Narrow`, `Carrier`, `Hash`, `JSON`, `Offered`, and typed reads with per-state overrides (`Shop`, `Book`, `Pay`, `Effective`). About 1,300 lines with tests.
- **Agent choices accepted:**
  - `Check` also fails when the descriptor's `adapter` differs from `Name()`.
  - A `false` operation is legal only in a partial descriptor (`restrict` or `carriers`), never in a base.
  - A restrict's top-level keys also narrow the `held` and `issued` overrides, so an override can never stay wider than the restrict.
  - A restrict cannot carry `carriers`. `Carrier(code)` applies one carrier entry and drops the block.
  - List order is part of the hash. Only map key order is canonical.
  - Open-ended lists stay open: passenger types, genders, document and contact kinds, loyalty, card brands, required card fields and `content.conditions`. adapters.md lists only the five vocabularies in its table as closed.
- **Review:** read `narrow.go` and the build and read paths in `descriptor.go` against D53, D54, D61 and D63. No findings.

### Phase 3: store

- **Brief:** [phases/03-store.md](phases/03-store.md). Sonnet, 6 tool calls, about 2 minutes.
- **Delivered:** package `store` (the `Storage` hook and sentinel errors), the SQLite implementation, and the reusable suite `store/storetest.Run`. The suite runs against a temp file and against `:memory:`: 30 subtests.
- **Agent choices accepted:**
  - One pooled connection (`SetMaxOpenConns(1)`), so writers queue instead of failing with "database is locked", and `:memory:` keeps a single database. Reads share that connection too, marked `shortcut:`.
  - The DSN sets `_txlock=immediate`.
  - A lease is one upsert that takes over only an expired row. Release deletes by a random token.
  - `FinishIdempotent` on a purged key returns `ErrNotFound`.
  - A finished replay returns a non-nil empty slice, so it differs from "run the call".
  - Orders and leases are never purged.
- **Review finding, for phase 5:** an offer with a zero `ExpiresAt` (supplier stated none) is purged on the next write and answers `ErrExpired` at once. The plan now sets a default expiry of 20 minutes in the engine.
- **Checks (both phases):** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green, 102 tests in 4 packages.

## Phase 4: transport (2026-11-24)

- **Brief:** [phases/04-transport.md](phases/04-transport.md). Sonnet, 6 tool calls, about 3 minutes.
- **Plan change before dispatch:** the root package gets one owner, phase 5. Phase 4 builds only `internal/transport`, and phase 5 re-exports `Limiter`, `Priority`, `ExchangeRecorder` and `Exchange` as type aliases.
- **Delivered:** `internal/transport`: `Op` in context, `MemoryLimiter` with two priority queues per key, the redactor, `DirRecorder` and `Replay` sharing one cassette format, and the client stack `New(Config)`. About 900 lines with tests.
- **Agent choices accepted:**
  - A zero `Op` is a write: never retried, high priority.
  - A nil `Limiter` means no limiting. The engine passes one shared limiter, because a limiter per client would split a budget that Connections behind one access credential share (D26).
  - Idle limit keys are swept inside `Take`, at most once a second, so an idle limiter holds no goroutine.
  - A cancelled context returns `ctx.Err()`. Only a deadline gives `ErrRateLimited`.
  - A recorder write failure is logged with `slog` and never fails the call.
  - The request body is buffered once, so it can be recorded and resent.
  - XML redaction masks the text directly inside a named element, not its children. Card numbers with spaces or dashes are not caught. Credentials are matched literally.
- **Review:** read the limiter (dispatcher, deadline, sweep under one mutex), the retry loop (writes never retried, a limiter token per attempt, no sleep past the deadline) and the redactor. No findings.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green.

## Phase 5a: engine core and search (2026-11-24)

- **Plan change before dispatch:** phase 5 is split into 5a (engine core and search) and 5b (order flow), so the engine gets a review checkpoint halfway.
- **Brief:** [phases/05a-engine-search.md](phases/05a-engine-search.md). Sonnet, 19 tool calls, about 6 minutes.
- **Delivered:** root package `huginn`: `Scope`, `ConnectionRef`, hooks and aliases, `New` with eight options, `For`, the Connection runtime (descriptor cache, credentials, HTTP client, lazy idle sweep), `callContext`, interceptors, `Search` with refusals, local filters, offer processors and storage. `Price`, `Book`, `Pay` and `Retrieve` are seams for 5b, and servicing returns `unsupported`. Plus `adapter/adaptertest.Fake`. About 2,000 lines with tests.
- **Agent choices accepted:**
  - A refusal also emits a `connection_failed` event, so every non-ok coverage has one.
  - `unsupported` is checked before `corporate_unsupported`.
  - `FilteredLocally` lists only the filters the request used.
  - An offer a processor returns with an ID the engine did not issue is dropped, because it has no stored state and cannot be booked (D49).
  - A batch left empty by filtering stores nothing and emits no event.
  - The runtime cache keeps one entry per Connection ID, rebuilt when the limit key, adapter or descriptor hash changes. The idle sweep runs at most once a minute.
  - The fake's default `Book` leaves fare components empty, so the fare copy (D31) has something to fill.
  - The descriptor cache never evicts, marked `shortcut:`.
- **Review:** read `search.go` (fan-out, channel draining after an early stop, status mapping) and `runtime.go` (cache keys, credential drop, sweep). Concurrency is sound: the consumer drains the channel until every goroutine sends its final coverage, and `wg.Wait` runs on every exit.
- **Review fixes by Opus:**
  - A caller's own ref `P2` could collide with an auto-assigned `P2`. A collision now fails with `invalid_request`, with a test.
  - The default in-memory store was never closed. `Engine.Close` now closes what `New` opened, and leaves a store passed with `WithStorage` to its owner.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green.

## Phase 5b: engine order flow (2026-11-24)

- **Brief:** [phases/05b-engine-orders.md](phases/05b-engine-orders.md). Sonnet, 19 tool calls, about 4 minutes.
- **Delivered:** `Price`, `Book`, `Pay` and `Retrieve` in `order.go`, the write helper (`write.go`), the error mapper (`errmap.go`), the fare copy (`farecopy.go`) and `order_test.go`. `TestInterceptors` now expects `not_found` from `Retrieve` instead of `unsupported`.
- **Agent choices accepted:**
  - A store failure after a successful supplier write gives `ambiguous_outcome`: the supplier acted, but Huginn has no record.
  - At Book, the payment kind is checked against the base `pay.methods`, skipped when the descriptor has no `pay`.
  - At Retrieve, only a missing `retrieve` operation is refused. `retrieve.when` is not checked.
  - Pay and Retrieve keep the stored order's ID, Connection ID and descriptor hash, and the stored supplier reference when the adapter states none.
  - The reconcile retrieve after a Pay timeout gets a 30-second cap when the descriptor has no read timeout.
  - `net` joins `FromBooking` only when it is copied as true.
- **Review findings, fixed by Opus:**
  - **Possible double booking (critical).** Book and Pay loaded the record and ran their refusals before checking the idempotency key. A client whose first Book succeeded, but whose response was lost, could retry with the same key after the offer expired. The retry got `offer_expired` instead of the stored order, so the client might book again. The key is now checked first. Test: `TestReplayAfterOfferExpired`.
  - **Key stuck on `order_busy`.** The agent stored `order_busy` under the key, because `Storage` had no way to free one, so a client retrying with the same key got `order_busy` for 24 hours. `Storage` gained `AbortIdempotent`, which deletes an in-progress key. Any failure before the supplier call (load, refusal, lease) now aborts the key. The SQLite store implements it, `storetest` covers it, and the helper's steps are now: begin the key, prepare, lease, run, finish, release. Test: `TestRefusalFreesKey`. D40 and architecture.md updated.
  - **Pay refused `unknown` orders.** An order whose status the adapter could not map is now paid as if held, so the supplier decides (D42, D43). Test: `TestPayUnknownStatus`.
  - A failed `FinishIdempotent` was dropped silently. It is now logged with `slog`. The key then answers `request_in_progress` until its TTL, which never runs a call twice.
- **Not verified:** the new tests were not run against the agent's original code, because `write.go` was untracked and could not be stashed. The ordering bug was confirmed by reading the code.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green, 191 tests in 7 packages.

## Phase 6: benchmarks (2026-11-24)

- **Brief:** [phases/06-benchmarks.md](phases/06-benchmarks.md). Sonnet, 14 tool calls, about 3 minutes.
- **Delivered:** `bench_test.go` (engine overhead, at 400 and 50 offers, on a file store and in memory) and `internal/xmlbench` (typed structs for both samples, `Unmarshal` and streaming decoders, an agreement test that skips without the samples, and benchmarks with p50 and p99).
- **Review:**
  - Opus re-ran every benchmark, and the numbers matched the agent's within a few percent.
  - The engine benchmark is valid: a prebuilt batch, a full `Search` per iteration, and a table that grows to 80,000 offers.
  - The agent had not tried `RawToken`. Opus swapped it into the streaming walker, which matches only local names, so the swap is safe. The agreement test still passes, and the walker is about 20% faster, with 30 to 40% fewer allocations. The harness now uses `RawToken`.
- **Results:** [benchmarks.md](benchmarks.md). The engine alone fits D19 (31 to 34 ms p99 at 400 offers on the file store). Decoding a 1.6 MB NDC response takes 47 ms p99 even with `RawToken`, so decoding plus engine does not fit for a large response.
- **User decisions:**
  - **D68.** Adapters use a streaming `encoding/xml` walker over `RawToken`. A faster parser comes after v1 (new Open row).
  - **D19 revised.** The budget covers the engine's overhead only, at 400 offers. Decoding is measured per channel, and revisited when it passes 5% of the channel's supplier latency.
  - **Offer storage cost.** Left as is. Revisit with the search cache in M3.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green in 7 packages.

## Close-out (2026-11-24)

- **Docs synced to the names M0 fixed:**
  - adapters.md shows `Adapter`, `Redactor`, the sentinel errors and the state helpers.
  - architecture.md shows `Exchange.Error`, `Storage.AbortIdempotent`, the measured budgets and D68.
  - The README status line and the docs table point to this milestone.
- **Decisions added in M0:**
  - D63 to D68 are new.
  - Clarified: D18, D40, D42, D46 and D58.
  - Revised: D19.
- **Known limits carried forward:**
  - The SQLite store uses one pooled connection.
  - The descriptor cache never evicts.
  - Corporate codes, servicing, the shared tier, the search cache, dedupe and breakers are deferred (see the plan).
  - An idempotency key left in progress by a crash answers `request_in_progress` for 24 hours.
  - Each one is marked `shortcut:` in the code. `/ponytail-debt` lists them.
- **Next:** merge `m0` into `main` (the user's call), then plan M1: the Air France-KLM NDC adapter, from search to ticket, on recorded sandbox fixtures.
