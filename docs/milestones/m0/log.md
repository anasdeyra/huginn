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
