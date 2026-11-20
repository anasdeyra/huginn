# Architecture

## Context

```mermaid
flowchart LR
  GO["Go application"] --> LIB
  ODIN["Odin platform<br/>commercial"] --> LIB
  ANY["Any language"] -->|HTTP/JSON| SRV["huginn serve<br/>single tenant"]
  SRV --> LIB["Huginn library<br/>air.Client"]
  LIB --> AMA["Amadeus NDC[X]"]
  LIB --> GDS["Amadeus GDS"]
  LIB --> AFKL["Air France-KLM NDC"]
  LIB --> BA["BA / IAG NDC"]
```

## Components

```mermaid
flowchart TB
  CLIENT["air.Client<br/>the public Go contract"] --> HOOKS
  subgraph engine["engine"]
    HOOKS["Interceptors<br/>logging, metrics, caller hooks"] --> ROUTER["Router<br/>picks connections per request"]
    ROUTER --> CACHE["Search cache<br/>singleflight, short TTL"]
    CACHE --> FANOUT["Fan-out<br/>deadlines, streaming merge"]
    FANOUT --> DEDUPE["Dedupe and ranking"]
    DEDUPE --> PROC["Offer processors<br/>caller hooks"]
    PROC --> STORE["Store<br/>offers with supplier TTL, orders"]
  end
  subgraph sdk["adapter SDK"]
    REG["Registry<br/>descriptor and conformance checks"]
    ADP["Adapters<br/>amadeus-ndcx, amadeus-gds,<br/>afklm-ndc, ba-ndc"]
  end
  ROUTER --> REG
  FANOUT --> ADP
  ADP --> T["transport<br/>pooling, retries, breakers,<br/>rate limits, recording, redaction"]
  T --> SUP["Supplier APIs"]
```

## Package layout

```text
github.com/anasdeyra/huginn
├── air/                 canonical model + air.Client      ← the contract Odin builds on
├── engine/              router, fan-out, dedupe, cache, hooks
├── store/               Storage hook and its default implementations
├── adapter/             adapter SDK: operation interfaces, descriptor schema, registry
├── adapters/
│   ├── amadeusndcx/     Amadeus NDC[X]
│   ├── amadeusgds/      Amadeus GDS
│   ├── afklm/           Air France-KLM NDC
│   └── ba/              British Airways / IAG NDC
├── conformance/         suite every adapter must pass, recorded fixtures
├── httpapi/             thin HTTP/JSON layer + openapi.yaml
├── cmd/huginn/          `huginn serve`
└── internal/transport/  HTTP and SOAP clients, breakers, limits, recording
```

The `air` package follows semantic versioning. Odin depends on it like any other user, so a breaking change there needs a major version.

## The Go contract

```go
// Sketch only. Final signatures are settled in M0.
type Client interface {
	Search(ctx context.Context, req SearchRequest) iter.Seq2[SearchEvent, error]
	Price(ctx context.Context, req PriceRequest) (Offer, error)
	SeatMap(ctx context.Context, req SeatMapRequest) (SeatMap, error)
	Services(ctx context.Context, req ServicesRequest) ([]Service, error)

	Book(ctx context.Context, req BookRequest) (Order, error) // instant or hold
	Pay(ctx context.Context, req PayRequest) (Order, error)   // pays and issues
	Retrieve(ctx context.Context, ref OrderRef) (Order, error)
	AddServices(ctx context.Context, req AddServicesRequest) (Order, error)

	Reshop(ctx context.Context, req ReshopRequest) ([]Offer, error) // exchange alternatives
	ReshopQuote(ctx context.Context, req ReshopQuoteRequest) (Offer, error)
	ReshopConfirm(ctx context.Context, req ReshopConfirmRequest) (Order, error)

	PassengerUpdate(ctx context.Context, req PassengerUpdateRequest) (Order, error) // passenger info change

	QuoteCancel(ctx context.Context, ref OrderRef) (CancelQuote, error)
	Cancel(ctx context.Context, req CancelRequest) (Order, error) // void, cancel or refund
}
```

A `SearchEvent` is one of: offers from a connection, a connection failure or timeout, an itinerary merge from dedupe, or done with a coverage summary.

## Search flow

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant E as Engine
  participant A as Amadeus NDCX
  participant K as AF-KLM NDC
  participant B as BA NDC
  C->>E: Search with a context deadline
  E->>E: route to connections, check cache
  par fan-out
    E->>A: shop
  and
    E->>K: shop
  and
    E->>B: shop
  end
  K-->>E: offers
  E-->>C: offers from AF-KLM
  A-->>E: offers
  E->>E: dedupe against AF-KLM, run offer processors
  E-->>C: offers from Amadeus, plus merge event
  Note over E,B: BA misses the deadline
  E-->>C: done, coverage says BA timed out
```

Dedupe groups the same physical flights sold through several channels under one itinerary key. The caller keeps every offer, ranked by the configured channel preference, which defaults to direct NDC, then Amadeus NDC[X], then GDS.

## Book and pay flow

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant E as Engine
  participant S as Supplier
  C->>E: Price offer
  E->>S: live price
  S-->>E: price, possibly changed
  E-->>C: new immutable offer
  C->>E: Book with passengers, instant or hold
  E->>S: create order
  alt response received
    S-->>E: order
  else timeout or connection reset
    E->>S: reconcile using the adapter's strategy
    S-->>E: order found, or not found
  end
  E-->>C: order, or ambiguous_outcome if reconciliation fails
  C->>E: Pay with agency cash or card token
  E->>S: pay and issue
  S-->>E: tickets and EMDs
  E-->>C: order with documents
```

Book, pay, change and cancel are never retried blindly. Only reads are retried: search, price, seat map, services and retrieve.

## State

Huginn keeps a small, fast store for the supplier-specific values the canonical model hides, such as NDC offer item, service and order item IDs. The storage engine is not decided yet: SQLite, Redis, or both.

- **Offers.** Stored with the TTL the supplier assigns, for example in Redis, so an offer disappears when the supplier's offer expires.
- **Orders.** Stored in SQLite for fast local reads. The supplier's order remains the source of truth, and `Retrieve` refreshes the local copy.
- **Sessions.** Channels with stateful sessions, such as GDS SOAP, pool their sessions inside the adapter. Sessions never leak into the canonical model.

Storage sits behind the `Storage` hook, so Odin replaces it with its own database.

## Extension points

These hooks let Huginn run standalone with simple defaults, while Odin plugs in its platform services.

| Hook | Huginn default | What Odin plugs in |
|---|---|---|
| `CredentialProvider` | Config file and environment | Per-tenant vault with inheritance |
| `OfferProcessor` | None | Markup and fees, later policy evaluation |
| `Interceptor` | Logs, metrics, traces | Journal writes, quotas, later policy gates |
| `ExchangeRecorder` | Off, or redacted files | Raw supplier payloads to object storage |
| `Cache` | In memory | Valkey |
| `Storage` | SQLite | Postgres |
| `Transport` | Direct HTTPS | Outbound PCI vault proxy for card payments |

## Performance and resilience

Proposed budgets, to be confirmed by benchmarks on recorded supplier payloads in M0:

| Measure | Target |
|---|---|
| Engine overhead per supplier response, p99 | < 50 ms |
| First results to caller | As soon as the fastest channel answers |
| Supplier latency | Measured and published per channel, never promised |

- **Parsing is the hot path.** NDC responses are large XML documents. Benchmark streaming `encoding/xml` against alternatives early, and avoid reflection-heavy mapping.
- **Connections are expensive.** Keep-alive pools, gzip and HTTP/2 wherever the supplier supports them.
- **Identical searches collapse.** Singleflight and a short-TTL cache, kept within each supplier's look-to-book limits.
- **Limits come from the descriptor.** Each connection gets its own rate limiter and circuit breaker. An open breaker appears in coverage instead of being skipped silently.
- **Profiling is continuous.** Benchmarks and pprof run in CI against recorded payloads.

## Security and observability

- **Cards.** Card fields are opaque strings. With a vault proxy they carry tokens the proxy swaps for real numbers on the way out. Without one, the Huginn user is in PCI scope, and Huginn still never logs or stores card data.
- **Redaction.** Recording redacts card data, identity documents and credentials by default.
- **Telemetry.** OpenTelemetry traces and metrics per connection and operation: latency, errors, breaker state, look-to-book. Logs use `log/slog`.
