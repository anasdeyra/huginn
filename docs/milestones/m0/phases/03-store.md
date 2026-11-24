# Phase 3 brief: store

Dispatched to a Sonnet agent on 2026-11-24, in parallel with phase 2. This is the prompt it received, verbatim.

---

You are implementing phase 3 of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code. Another agent is writing package `adapter` in the same checkout at the same time: do not touch `adapter/`, `go.mod` or `go.sum`.

## Goal

Create package `store`: the `Storage` hook the engine uses for offers, orders, descriptors, write leases and idempotency keys, plus its default SQLite implementation and a reusable test suite that any other implementation (Odin's Postgres) can run.

## Read first

1. `docs/milestones/m0/plan.md`, especially "Choices fixed for M0" (expired offers, lazy purge, idempotency, known limits).
2. `docs/architecture.md`, section "State": the `Storage` interface, `OfferRecord` and `OrderRecord` are the spec.
3. `docs/decisions.md`: D14, D15, D21, D28, D29, D40, D41, D43, D45, D56, D66.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. `modernc.org/sqlite` (pure Go, D15) is already in `go.mod`. Do not run `go get` or `go mod tidy`, and add no other dependency. If you need one, stop and report.

## Tasks

1. **The hook** in `store/store.go`: the `Storage` interface, `OfferRecord` and `OrderRecord` exactly as in architecture.md, and the sentinel errors `ErrNotFound`, `ErrExpired`, `ErrBusy`, `ErrInProgress` and `ErrKeyReused`. The package imports nothing from Huginn: bodies are bytes (D45).
2. **Semantics** every implementation must keep:
   - Every record is keyed by Owner plus ID. A lookup with another Owner returns `ErrNotFound` (D28).
   - `PutOffers` writes a batch in one transaction. Offers are immutable: writing an existing Owner and ID is an error.
   - `GetOffer` returns `ErrExpired` once `ExpiresAt` has passed, and `ErrNotFound` when the record is missing or another Owner's.
   - `PutOrder` overwrites, with no version check (D41).
   - `PutDescriptor` stores a body under its hash. Writing an existing hash is a no-op.
   - `Lease` takes an exclusive lease on Owner plus ID until `until`. While another live lease exists it returns `ErrBusy` at once and never waits. An expired lease can be taken over. `release` frees only the caller's own lease, never one taken over after expiry (use a random token).
   - `BeginIdempotent` (D40): when the key is new or past its TTL, it records the key as in progress with its request hash and returns `(nil, nil)`, meaning "run the call". With the same hash and a finished result, it returns the stored result. With the same hash while in progress, it returns `ErrInProgress`. With a different hash, it returns `ErrKeyReused`. `FinishIdempotent` stores the result. Keys are scoped per Owner.
   - Lazy purge, no background job (D43): rows of offers expired for over an hour, and idempotency keys past their TTL, are deleted during later writes. An offer expired for less than an hour still answers `ErrExpired`.
3. **SQLite** in `store/sqlite.go`: `OpenSQLite(ctx context.Context, path string) (*SQLite, error)` and `Close() error`. It creates its tables if missing. Use WAL mode, a busy timeout and `synchronous=NORMAL`. Store times as Unix milliseconds. Index offer expiry, and orders by Connection ID plus supplier reference. Think about `database/sql` pooling with SQLite: concurrent writers must not fail with "database is locked" under the race test, and a `:memory:` path must work for a single process (each pooled connection would otherwise get its own empty database).
4. **Reusable suite** in `store/storetest`: `func Run(t *testing.T, open func(t *testing.T) store.Storage)` with subtests for every rule above, including Owner isolation, `ErrExpired` versus `ErrNotFound`, the purge, lease busy, expiry and takeover, release after takeover, and every idempotency case. Use real time with short durations and generous margins, not an injected clock, so any implementation can run it. Include a concurrency subtest: many goroutines race for one lease, and exactly one wins.
5. **SQLite tests** in `store/sqlite_test.go`: run the suite against a SQLite file in `t.TempDir()`, and once against `:memory:`.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: no migrations framework, no ORM, no options nobody asked for.
- Mark any known limit with a `shortcut: <the limit>, <when to upgrade>` comment. One is already known: an idempotency key left in progress by a crashed process answers `ErrInProgress` until its TTL ends.

## Rules

- Do not edit anything under `docs/`, `air/`, `adapter/`, `go.mod` or `go.sum`. Do not commit.
- Before finishing, run `gofmt -l store` (must print nothing), `go vet ./store/...` and `go test -race ./store/...`. Test only your package: the other agent's package may be mid-edit.

## Report

Reply with at most 300 words: the files you created, the table layout, how you handled SQLite pooling and locking, every choice you made where the docs were silent (with the reason), anything you could not do, and the last lines of the test output.
