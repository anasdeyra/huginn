# Phase 5b brief: engine order flow

Dispatched to a Sonnet agent on 2026-11-24. This is the prompt it received, verbatim.

---

You are implementing phase 5b of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code.

## Goal

Wire `Price`, `Book`, `Pay` and `Retrieve` in the engine (root package `huginn`). After this phase, an adapter that implements `Shopper` and `Booker` goes from search to ticket with no engine change, which is the point of milestone M0.

## Read first

1. `docs/milestones/m0/plan.md`: all of it. "Choices fixed for M0" settles the price guard, idempotency hash, fare copy, default expiry and known limits.
2. `docs/architecture.md`: "Book and pay flow" and "State".
3. `docs/domain-model.md`: "Offer lifecycle", "Order lifecycle", "Fare data after booking", "Invariants".
4. `docs/http-api.md`: "Errors" (what each code means) and "Conventions" (idempotency).
5. `docs/decisions.md`: D18, D28, D29, D31, D40, D41, D42, D44, D46, D50, D57, D61.
6. The code already written: `air`, `adapter`, `store`, `internal/transport`, and the root package. `order.go` holds the four methods to replace. Each wraps its body in `intercept(ctx, c, op, req, f)`; replace only the func literal. Use `e.open(ctx, ref)` for a Connection's runtime, `callContext(ctx, desc, name, kind)` for every adapter call, `c.ref(id)` to find a Connection in the Scope, `e.drop(id)` after `adapter.ErrAuth`, `e.storage` and `e.now`. `adapter/adaptertest.Fake` is the fake adapter: steer it with its `*Func` fields, `Script` and `Calls`.

Do not change `air`, `adapter`, `store` or `internal/transport`. If one must change, stop and report why.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. No new dependency, and do not run `go get` or `go mod tidy`.

## Tasks

1. **Loading records.** An offer or order is loaded by the Scope's Owner and ID. `store.ErrNotFound` gives `not_found`, and so does a record whose Connection is not in the caller's Scope. `store.ErrExpired` gives `offer_expired`. Bodies are JSON of `air` values (D66).
2. **Error mapping for adapter calls.** An `*air.Error` from the adapter passes through unchanged. `transport.ErrRateLimited` gives `rate_limited`. `adapter.ErrAuth` gives `supplier_unavailable` and calls `e.drop`. `adapter.ErrStateUnreadable` on an offer gives `offer_expired` (D44). Then it depends on the kind:
   - **Reads** (`Price`, `Retrieve`): anything else gives `supplier_unavailable`, which is safe to retry.
   - **Writes** (`Book`, `Pay`): anything else, timeouts included, means the supplier may have acted, so it gives `ambiguous_outcome` (vision principle 6). Never retry a write.
3. **Price.** `PriceRequest.Shared` returns `unsupported` (the shared tier is deferred to M3). Otherwise load the offer and check that `price` is offered in state `shop`. Call the adapter's `Price` as a shopping read. Store the result as a new offer with a new ID, its Connection ID, the descriptor hash and the default expiry rule, and return it. The old offer stays as it was: offers are immutable.
4. **Book.**
   - Validate (`air.BookRequest.Validate`), load the offer, and check the descriptor in state `shop`. `book` must be offered. `Hold` needs `book.hold` not false. With `book.payment: with-book`, `Hold` and `ExpectedTotal` are both refused, the latter before any money moves (D57). A payment kind outside a declared, non-empty `pay.methods` is refused. Every refusal is `unsupported` with a clear detail, and no adapter call is made.
   - Run the call inside idempotency and a lease (below), as a write. A timeout or connection error gives `ambiguous_outcome` with no lookup and no retry, because no order ID exists yet (D18).
   - On success: a new order ID, the Connection ID and descriptor hash set, the fare copy from the offer applied (task 8), and the status derived with `air.DeriveOrderStatus` when the adapter left it empty (D42). Store it with its supplier reference, status and state blob, and return it.
5. **Pay.** Validate, load the order, and check that `pay` is offered in the order's state (`on_hold` is `held`, `issued` is `issued`), plus the payment kind against `pay.methods`. Run it inside idempotency and a lease on the order ID, as a write. On success, apply the fare copy from the stored order, store and return. On `ambiguous_outcome`, reconcile (D18, clarified): retrieve the order with a fresh context (`context.WithoutCancel` of the caller's, plus the descriptor's read timeout), store what comes back, and return that order together with the `ambiguous_outcome` error. If that retrieve fails too, return a zero order with `ambiguous_outcome`.
6. **Retrieve.** Load the order, call the adapter's `Retrieve` as an order read, apply the fare copy from the stored order, derive the status if empty, store and return. No lease: reads never take one (D29).
7. **Idempotency and leases** (D40, D41), one helper both writes share:
   - When `IdempotencyKey` is set, hash the operation name plus the request's JSON with `IdempotencyKey` cleared (card fields redact themselves). Call `BeginIdempotent` with a 24-hour TTL. A stored result is decoded and returned as the order plus its error, including a stored `ambiguous_outcome`, with no adapter call. `store.ErrInProgress` gives `request_in_progress`, and `store.ErrKeyReused` gives `idempotency_key_reused`.
   - Take the lease on the offer ID (Book) or order ID (Pay) until the write deadline plus a 10-second margin, capped at 2 minutes. `store.ErrBusy` gives `order_busy` at once.
   - After the call, store the outcome with `FinishIdempotent`, errors included, then release the lease. A replay must return exactly what the first call returned.
8. **Fare copy** (D31), one function used at Book, Pay and Retrieve:
   - At Book, the source is the offer. An order item fare component matches the offer fare component with the same segment refs (as a set) whose offer item covers the order item's passengers.
   - At Pay and Retrieve, the source is the stored order. It matches the stored item with the same ID, then the fare component with the same segment refs.
   - A zero field in the new component is filled from the match, and its JSON name is added to `FromBooking`. That covers fare basis, booking class, cabin, fare family code and name, fare type (`unknown` or empty count as zero), corporate code, conditions and inclusions. `Net` is copied only when fare type was filled. A field the source itself had in `FromBooking` keeps its mark when copied.
   - A flight item that comes back with no fare components gets copies of every matching source component, each with every non-zero field listed in `FromBooking`.
9. **Tests** with the fake and SQLite `:memory:`, in the root package:
   - search, price, book on hold, pay, retrieve: one full flow, with the final order `issued` and stored;
   - an instant book with payment;
   - every refusal in task 4, each with no adapter call;
   - another Owner gets `not_found` for an offer and an order; a Connection outside the Scope gets `not_found`;
   - an expired offer, and an offer whose state the fake cannot read, give `offer_expired`;
   - a book that times out gives `ambiguous_outcome` with one adapter call; a replay with the same idempotency key returns the stored `ambiguous_outcome` with no second call;
   - a pay that times out returns `ambiguous_outcome` together with the order retrieved afterwards;
   - idempotency: replay returns the same order with one adapter call; a different body gives `idempotency_key_reused`; a second call while the first blocks gives `request_in_progress`;
   - a second write on a leased order gives `order_busy`;
   - the fare copy at Book (the fake drops fare components) and at Retrieve (a field dropped later is filled and marked);
   - a price guard: a scripted adapter returning `air.CheckExpectedTotal`'s error surfaces `price_changed` with the new total.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: one idempotency and lease helper, one fare copy function, one error mapper. Split by topic into files.
- Mark known limits with `shortcut: <the limit>, <when to upgrade>` comments.

## Rules

- Edit only the root package files and `adapter/adaptertest/` (if the fake needs a small new knob). Do not edit `docs/`, `air/`, `adapter/*.go`, `store/`, `internal/`, `go.mod` or `go.sum`. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.

## Report

Reply with at most 350 words: the files you created or changed, how the idempotency and lease helper orders its steps, every choice you made where the docs were silent (with the reason), anything you could not do, and the last lines of the test output.
