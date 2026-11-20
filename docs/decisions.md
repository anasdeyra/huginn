# Decisions

Decisions from the November 2026 scoping, plus what is still open. To change a decision, edit its row and note the date.

## Decided

| # | Decision | Why |
|---|---|---|
| D1 | Huginn is the open-source air aggregator. Odin is the commercial platform built on it | Open core: Huginn attracts users, Odin is what they pay for |
| D2 | Apache-2.0 | OTAs can embed Huginn in closed stacks. Includes a patent grant |
| D3 | Separate public and private repos. This repo becomes `huginn`, module `github.com/anasdeyra/huginn` | Clean licence boundary. Odin imports Huginn like any other user |
| D4 | Ship a Go library plus a single-tenant HTTP server | Go teams embed it, other teams run it |
| D5 | The `air` Go package is the contract Odin builds on. The HTTP API stays simple and maps 1:1 to it | Odin compatibility lives in Go, not in HTTP |
| D6 | Air only for now. Other domains are decided later | Focus |
| D7 | First channels: Amadeus NDC[X], Amadeus GDS, Air France-KLM NDC, BA / IAG NDC | NDC first with GDS fallback, France-first market |
| D8 | All adapters are open source | The adapters are what users come for |
| D9 | Users bring their own supplier credentials | Huginn and Odin never hold supplier contracts |
| D10 | v1 lifecycle: shop, price, book, pay, ticket, seats and ancillaries, cancel, void, refund, voluntary exchange, passenger updates | Booking without servicing is not a product |
| D11 | Exchange is three calls: `Reshop`, `ReshopQuote`, `ReshopConfirm` | Matches how NDC reshop and order change work |
| D12 | Payments: agency / BSP cash, hold now and pay later, card through an outbound PCI vault proxy | What OTAs and resellers use |
| D13 | Search waits up to a deadline or streams over SSE, on the same request | Serves both simple and fast clients |
| D14 | Huginn stores offers, with the supplier's TTL, and orders behind a `Storage` hook | Keeps supplier-specific IDs out of the canonical model. Odin swaps in its own database |

## Proposed defaults

Not discussed yet. These hold until someone objects.

| Topic | Default |
|---|---|
| Go | 1.26 or later, standard `net/http`, `log/slog`, `iter` |
| Telemetry | OpenTelemetry traces and metrics, Prometheus endpoint |
| Retries | Reads only. Writes reconcile through `Retrieve` |
| Performance | Engine overhead under 50 ms p99 per supplier response |
| Errors | RFC 9457 problem details |

## Open

| Question | Notes |
|---|---|
| Storage engine: SQLite, Redis, or both | Redis adds a server to every standalone install. SQLite alone, with a pure-Go driver and a TTL column, would keep `huginn serve` a single binary |
| Supplier terms for publishing adapters | Release gate for v0.1. Check Amadeus first, then Air France-KLM and BA |
| Repo rename from `odin` to `huginn` | On GitHub and in the local project |
| NDC schema versions per carrier | Settled once sandbox access is granted |
| XML decoding approach | Benchmark in M0 on recorded payloads |
| Airline-initiated schedule changes | After v1 |
