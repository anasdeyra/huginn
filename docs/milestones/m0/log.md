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
  - `Duration` fields encode as nanoseconds. Revisit when the HTTP API is written (M4).
- **Review fixes by Opus:**
  - `PaymentKind` used `agency_cash`, while the descriptor's `pay.methods` says `cash` (D62). It is now `cash`, `card`, `credit` and `easy_pay`, so the engine can check a payment against the descriptor with no mapping. architecture.md updated.
  - The glossary defines a fare family as a code and a name, so `FareComponent` gained `FareFamilyName`. `FareFamily` holds the code.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green.
