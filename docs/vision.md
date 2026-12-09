# Vision & scope

## Why Huginn exists

Selling flights through modern airline channels is hard. Every supplier speaks its own dialect of NDC or GDS, holds prices differently and supports a different subset of changes and refunds. Most teams end up with one folder of special cases per airline.

Huginn hides that behind one canonical air model, one Go client and one adapter contract. It covers the full lifecycle, not just search and book.

Huginn is the open-source core of **Odin**, a commercial reservation platform. Huginn must be genuinely useful on its own. Odin is what teams buy when they need several products, several tenants, or an operations layer.

## Who it is for

- **Go teams** at OTAs, resellers and agencies that hold their own supplier credentials.
- **Non-Go teams** that run the Huginn server and call it over HTTP.
- **Odin**, which imports Huginn as its air engine exactly like any other user.

Huginn never holds supplier contracts. Every user brings their own credentials and office IDs.

## v1 scope

| Area | Included |
|---|---|
| Channels | Air France-KLM NDC, Iberia NDC, Transavia direct API, Amadeus Edifact (GDS) |
| Shopping | Parallel search, streamed results, dedupe across channels, live pricing |
| Seats & ancillaries | Seat maps, bags, meals, bundles, before and after booking |
| Booking | Instant purchase, or hold now and pay before the time limit |
| Payment | Agency / BSP cash, card through an outbound PCI vault proxy |
| Servicing | Cancel, void, refund quote and execution, voluntary exchange, passenger updates |
| Delivery | Go library plus a single-tenant HTTP server |

Airline-initiated schedule changes come after v1. Hotel, rail, car and insurance are not part of Huginn for now.

## Huginn vs Odin

| Capability | Huginn (Apache-2.0) | Odin (commercial) |
|---|---|---|
| Air search, price, book, pay, service | Yes | Yes, through Huginn |
| Adapters and capability descriptors | Yes | Yes, through Huginn |
| Tenants | One | Typed tree: platform, agencies, sub-agencies, corporates |
| Supplier credentials | Config file | Per-tenant vault with inheritance |
| Storage | Local SQLite store for offers and orders | Postgres state plus append-only journal |
| Multi-product basket and checkout | No | Yes |
| Markup, fees, commissions | None: supplier amounts only (D49) | Rule engine, outside Huginn |
| Webhooks, admin UI, policy engine | No | Yes |

## Principles

1. **Supplier differences are declared, never coded into flows.** Adapters publish a capability descriptor. Engine code never branches on a supplier's name.
2. **Booking without servicing is not a product.** An adapter's descriptor states exactly how far through the lifecycle it goes.
3. **Degrade coverage, never the flow.** A slow or failing channel shrinks the results and says so. It never blocks a search.
4. **Offers are immutable and expiring.** A price movement produces a new offer. Nothing is booked against an expired or cached price.
5. **Money is exact.** Integer minor units with a currency, every supplier tax code preserved, totals that reconcile to the cent.
6. **No silent ambiguous state.** A timeout on pay, change or cancel is reconciled by retrieving the order before anything is retried. A timeout on book is never retried: the caller gets `ambiguous_outcome` and must check with the supplier.
7. **Card numbers are never stored or logged.**

## Milestones

```mermaid
flowchart LR
  M0["M0 Foundations<br/>model, adapter SDK, engine,<br/>store, recording transport"] --> M1["M1 First flow<br/>Air France-KLM NDC sandbox<br/>search to ticket"]
  M1 --> M2["M2 Lifecycle<br/>seats, ancillaries, hold,<br/>cancel, refund, exchange"]
  M2 --> M3["M3 More channels<br/>Iberia, Transavia, Amadeus Edifact<br/>dedupe and routing"]
  M3 --> M4["M4 Text normalisation<br/>services and fare rules<br/>from supplier text"]
  M4 --> M5["M5 Public v0.1<br/>conformance suite, HTTP server,<br/>supplier terms cleared"]
```
