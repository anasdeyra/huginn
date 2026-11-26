# Architecture

## Context

```mermaid
flowchart LR
  GO["Go application"] --> LIB
  ODIN["Odin platform<br/>commercial"] --> LIB
  ANY["Any language"] -->|HTTP/JSON| SRV["huginn serve<br/>single tenant"]
  SRV --> LIB["Huginn library<br/>air.Client"]
  LIB --> AFKL["Air France-KLM NDC"]
  LIB --> IB["Iberia NDC"]
  LIB --> TV["Transavia direct API"]
  LIB --> GDS["Amadeus Edifact (GDS)"]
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
    ADP["Adapters<br/>afklm-ndc, iberia-ndc,<br/>transavia, amadeus-gds"]
  end
  ROUTER --> REG
  FANOUT --> ADP
  ADP --> T["transport<br/>pooling, retries, breakers,<br/>rate limits, recording, redaction"]
  T --> SUP["Supplier APIs"]
```

## Package layout

```text
github.com/anasdeyra/huginn   the engine (D64): New, options, Scope, hooks, router, fan-out
├── air/                 canonical model + air.Client      ← the contract Odin builds on
├── store/               Storage hook and its SQLite implementation
├── adapter/             adapter SDK: operation interfaces, descriptor schema, merge, hash
│   └── adaptertest/     scriptable fake adapter for tests
├── adapters/
│   ├── afklm/           Air France-KLM NDC
│   ├── iberia/          Iberia NDC
│   ├── transavia/       Transavia direct API
│   └── amadeusgds/      Amadeus Edifact (GDS)
├── conformance/         suite every adapter must pass, recorded fixtures
├── httpapi/             thin HTTP/JSON layer + openapi.yaml
├── cmd/huginn/          `huginn serve`
├── internal/transport/  HTTP client stack: limits, read retries, breakers, recording, redaction, replay
├── internal/airport/    IATA airport code to IANA time zone (D71)
└── testdata/private/    recorded supplier payloads, gitignored (D65)
```

The `air` package follows semantic versioning. Odin depends on it like any other user, so a breaking change there needs a major version.

## The Go contract

```go
// Shape settled. Exact names are fixed in M0.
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

	QuoteCancel(ctx context.Context, req CancelRequest) (CancelQuote, error)
	Cancel(ctx context.Context, req CancelRequest) (Order, error) // void, cancel or refund
}
```

### Requests

```go
type SearchRequest struct {
	Slices            []Slice         // one per direction: 1 for one-way, 2 for a return, more for multi-city
	Passengers        []PassengerSpec
	Cabin             Cabin           // optional preference
	Carriers          []string        // optional: only these marketing carriers (D58)
	DirectOnly        bool            // optional: no connections (D58)
	AllowSharedPrices bool            // D30
	CorporateCodes    []CorporateCode // D37
} // the deadline is the context's

type Slice struct {
	Origin, Destination string // IATA airport or city code
	Date                Date   // local calendar date at the origin
}

type PassengerSpec struct {
	Ref  string // chosen by the caller, reused by Book. Empty: the engine assigns P1, P2… by position
	Type string // ADT, CHD, INF or another passenger type code
	Age  *int   // required for CHD and INF. A pointer, because an infant's age is 0
}

type CorporateCode struct {
	ConnectionID string
	Carrier      string            // aggregator channels only
	Fields       map[string]string // keys from the descriptor's corporate.fields
}

type PriceRequest struct {
	OfferID string              // an offer to reprice
	Shared  *SharedPriceRequest // or a shared price to buy (D51); exactly one is set
}

type SharedPriceRequest struct {
	ItineraryKey   string
	ConnectionID   string   // the caller's own Connection
	Passengers     []PassengerSpec
	FareFamily     string
	BookingClasses []string // per segment, when the shared price states them
}

type BookRequest struct {
	OfferID        string
	Passengers     []Passenger // Refs match the search's PassengerSpecs
	Services       []ServiceSelection
	Hold           bool     // true: book now, Pay before the time limit
	Payment        *Payment // required unless Hold
	ExpectedTotal  *Money   // optional price guard (D46)
	IdempotencyKey string   // optional (D40)
}

type PayRequest struct {
	OrderID        string
	Payment        Payment
	ExpectedTotal  *Money
	IdempotencyKey string
}

type Payment struct {
	Kind string // cash, card, credit or easy_pay: the pay.methods vocabulary (D62)
	Card *Card  // opaque fields: vault tokens with a proxy, never logged or stored
}

type ServiceSelection struct {
	ServiceID    string
	PassengerRef string
	SegmentRefs  []string
	Seat         string // seat number, for seat services
}

type SeatMapRequest struct {
	OfferID, OrderID string   // exactly one is set
	SegmentRefs      []string // empty: every segment
}

type ServicesRequest struct{ OfferID, OrderID string } // exactly one is set

type AddServicesRequest struct {
	OrderID        string
	Services       []ServiceSelection
	Payment        *Payment // nil on a held order: paid with the order
	ExpectedTotal  *Money
	IdempotencyKey string
}

// Selection of what to act on (D35): whole items, or some passengers of them.
type ItemSelection struct {
	ItemIDs       []string
	PassengerRefs []string // empty: every passenger of the items
}

type CancelRequest struct {
	OrderID        string
	Items          ItemSelection // empty: the whole order
	IdempotencyKey string        // ignored by QuoteCancel
}

type ReshopRequest struct {
	OrderID string
	Items   ItemSelection
	Slices  []Slice // the new journeys
}

type ReshopQuoteRequest struct{ OrderID, OfferID string }

type ReshopConfirmRequest struct {
	OrderID, OfferID string
	Payment          *Payment // nil when nothing is due
	ExpectedTotal    *Money   // amount due, fare difference plus penalty
	IdempotencyKey   string
}

type PassengerUpdateRequest struct {
	OrderID        string
	Passengers     []Passenger // by Ref; only contacts and documents the descriptor allows
	IdempotencyKey string
}

type OrderRef struct{ OrderID string }
```

`ExpectedTotal` is an optional price guard (D46). When it is set and the supplier's amount differs in either direction, the engine stops before money moves and returns `price_changed` with the new total.

### Search events

```go
type SearchEvent struct {
	Kind         string        // offers, shared_prices, merge, connection_failed, done
	ConnectionID string        // offers, shared_prices, connection_failed
	Offers       []Offer       // offers
	SharedPrices []SharedPrice // shared_prices (D30)
	Merge        *Merge        // merge
	Coverage     []Coverage    // connection_failed: one entry; done: one per Connection
}

type Merge struct {
	ItineraryKey string
	OfferIDs     []string // every offer, across Connections, that sells this itinerary
}

type Coverage struct {
	ConnectionID string
	Source       string // live, cache or shared
	Status       string // ok, timeout, rate_limited, breaker_open, auth_failed, failed, unsupported,
	                    // corporate_unsupported, corporate_invalid, corporate_rejected
	Offers       int
	Latency      time.Duration
	FilteredLocally []string // filters the engine applied because the supplier does not (D58)
}
```

`Kind` names the HTTP stream's event (D13). `done` is always last, and its coverage has one entry per Connection in the Scope.

The **itinerary key** identifies the flights an offer sells: for each segment in order, the marketing carrier, flight number, origin and local departure date (D47). Codeshares sold under different flight numbers are different itineraries.

## Search flow

```mermaid
sequenceDiagram
  autonumber
  participant C as Caller
  participant E as Engine
  participant A as Amadeus Edifact
  participant K as AF-KLM NDC
  participant B as Iberia NDC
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
  Note over E,B: Iberia misses the deadline
  E-->>C: done, coverage says Iberia timed out
```

Dedupe groups the same physical flights sold through several channels under one itinerary key. The caller keeps every offer, ranked by the configured channel preference, which defaults to direct airline channels, then the GDS.

### Shared prices

Two Connections at different agencies often cannot share an offer, because the supplier may price by point of sale. They can still share a public price, one the supplier publishes the same for everyone. The engine uses the shared tier only when the Connection opts in (`share_public_prices`) and the search opts in (`allow_shared_prices`):

1. Look in the Connection's own search cache (D28). A hit returns bookable offers as usual.
2. On a miss, look in the shared tier. A hit returns shared prices instead of calling the supplier, and coverage reports the source as `shared`.
3. On a miss, shop live. If the Connection opted in, the public offers in the answer are copied into the shared tier. Private, corporate and unknown fares never enter it.

A Connection searched with a corporate code skips step 2, because public prices would hide the company's deal (D37).

A shared price is display-only. It carries the itinerary key, the fare and its age, and no offer ID. To buy it, the caller runs `Price` with the shared price on its own Connection, which returns a normal offer and may return a different total (D51). An adapter that can price an itinerary directly, such as Amadeus Edifact without a MasterPricer search, does so. Otherwise the engine runs a narrow live shop for exactly those flights and picks the offer with the same fare family. If the flights are no longer sold there, `Price` returns `not_found`. The tier uses the `Cache` hook (D23) under its own key prefix, with a TTL shorter than the supplier's offer TTL.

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
    Note over E,S: no order ID yet, so nothing to retrieve
  end
  E-->>C: order, or ambiguous_outcome after a timeout
  C->>E: Pay with agency cash or card token
  E->>S: pay and issue
  S-->>E: tickets and EMDs
  E-->>C: order with documents
```

Book, pay, change and cancel are never retried blindly. Only reads are retried: search, price, seat map, services and retrieve. After a timeout on pay, change or cancel, the engine retrieves the order and reports what the supplier holds. A timed-out book has no order ID yet, so v1 returns `ambiguous_outcome` without looking for the order (D18).

## State

Huginn keeps a small, fast store for the supplier-specific values the canonical model hides, such as NDC offer item, service and order item IDs. The default engine is SQLite (D15).

- **Offers.** Stored in SQLite with the TTL the supplier assigns, in an expiry column, so an expired offer is never returned.
- **Orders.** Stored in SQLite for fast local reads. The supplier's order remains the source of truth, and `Retrieve` refreshes the local copy.
- **Supplier state.** Each offer and order record carries an opaque blob that only its adapter decodes: supplier response IDs, trace IDs and, when a flow needs it, the Edifact session (D29). Direct airline calls are stateless. Only Amadeus Edifact (GDS PNR) calls need a stateful session. Sessions never leak into the canonical model.
- **Write lease.** Every write call takes an exclusive lease on the offer or order record, then commits the new supplier state. This keeps session sequence numbers correct and stops two agents from changing the same order at once. A lease expires by itself after the call's deadline plus a margin, at most 2 minutes, so a crashed instance never locks a record for good. A second write on a leased record fails at once with `order_busy`. The commit is a plain overwrite, with no version check (D41).
- **Owner.** Every record is keyed by its Owner. A lookup with another Owner returns not found (D28).

Storage sits behind the `Storage` hook, so Odin replaces it with its own database. Like `Cache` (D23), it stores bytes: the engine encodes the canonical offer or order, and Storage also gets a few plain fields to index (D45).

```go
// Shape settled by D45. Exact names are fixed in M0.
type Storage interface {
	PutOffers(ctx context.Context, recs []OfferRecord) error // one batch per supplier response
	GetOffer(ctx context.Context, owner, id string) (OfferRecord, error) // ErrNotFound if missing or another Owner's, ErrExpired past ExpiresAt
	PutOrder(ctx context.Context, rec OrderRecord) error
	GetOrder(ctx context.Context, owner, id string) (OrderRecord, error) // ErrNotFound if missing or another Owner's

	// Merged descriptors by hash (D56). Writing an existing hash is a no-op.
	PutDescriptor(ctx context.Context, hash string, body []byte) error

	// Write lease (D41). ErrBusy while another lease on the record is live.
	Lease(ctx context.Context, owner, id string, until time.Time) (release func(context.Context) error, err error)

	// Idempotency (D40). On a replay, stored is the first call's result.
	// ErrInProgress while the first call runs, ErrKeyReused on a different hash.
	BeginIdempotent(ctx context.Context, owner, key string, reqHash []byte, ttl time.Duration) (stored []byte, err error)
	FinishIdempotent(ctx context.Context, owner, key string, result []byte) error
	// Frees an in-progress key whose call never reached the supplier.
	AbortIdempotent(ctx context.Context, owner, key string) error
}

type OfferRecord struct {
	Owner, ID, ConnectionID string
	ExpiresAt               time.Time
	Body                    []byte // canonical air.Offer, encoded by the engine
	SupplierState           []byte // adapter-only blob (D29, D44)
}

type OrderRecord struct {
	Owner, ID, ConnectionID string
	SupplierRef             string // PNR locator or NDC order ID, kept outside the blob (D44)
	Status                  string // copy of the order status, for indexing only
	Body                    []byte
	SupplierState           []byte
}
```

## Many users, one engine

Odin serves many agencies at once, each with its own supplier credentials. Huginn does not know tenants or agents (D24). Each call runs for a Scope: an opaque Owner plus the Connections the call may use. Odin resolves agent, agency and inherited credentials into a Scope before it calls Huginn.

```go
// Sketch only.
e, err := huginn.New(huginn.WithAdapter(amadeusgds.New()), huginn.WithStorage(db))
c := e.For(huginn.Scope{
	Owner: "agency:42",
	Connections: []huginn.ConnectionRef{{
		ID: "cred-881", Adapter: "amadeus-gds", LimitKey: "wsap-7",
		Restrict: restrictYAML, // optional, narrows the descriptor (D50, D67)
	}},
})
offers := c.Search(ctx, req) // c is a cheap air.Client view over the shared engine
```

Each piece of runtime state is shared at the level the supplier actually binds it to:

| State | Keyed by | Shared by |
|---|---|---|
| HTTP keep-alive pool | Supplier endpoint | Every Connection on that endpoint |
| Circuit breaker for outages and timeouts | Supplier endpoint | Every Connection on that endpoint |
| Rate limiter | Limit key, which defaults to the Connection ID | Connections behind one access credential (D26) |
| Credentials | Connection ID | Fetched through `CredentialProvider` on first use, refetched after an auth failure |
| Search cache and singleflight | Connection, normalised request and the corporate code sent to that Connection | Every Owner using that Connection with the same code (D28, D37) |
| Shared price tier (D30) | Supplier channel, environment and normalised request | Every Connection that opts in. Holds public prices only |
| Offer processors (filter, sort) | Scope | Run after the cache, once per Scope |
| Offers, orders, idempotency keys | Owner | One Owner only |

- **Auth failures** mark only the affected Connection and appear in coverage. They never open the endpoint breaker.
- **Priority.** The limiter serves writes and order reads before shopping calls. A shopping call never waits past its deadline and is reported as `rate_limited` in coverage (D27).
- **Idle Connections** release their credentials and limiter state, so thousands of configured Connections cost memory only while in use (D25).
- **Several instances.** Odin runs several engine instances behind a load balancer. Shared `Storage`, `Cache` and `Limiter` let any instance serve any call.

## Extension points

These hooks let Huginn run standalone with simple defaults, while Odin plugs in its platform services.

| Hook | Huginn default | What Odin plugs in |
|---|---|---|
| `CredentialProvider` | Config file and environment | Vault lookup by Connection ID |
| `Limiter` | In memory, per limit key | Valkey, shared by every instance |
| `OfferProcessor` | None | Filtering and sorting, later policy evaluation. Never changes amounts (D49) |
| `Interceptor` | Logs, metrics, traces | Journal writes, quotas, later policy gates |
| `ExchangeRecorder` | Off, or redacted files | Raw supplier payloads to object storage |
| `Cache` | In memory | Valkey |
| `Storage` | SQLite | Postgres |
| `Transport` | Direct HTTPS | Outbound PCI vault proxy for card payments |

```go
// Shape settled. Exact names are fixed in M0. Cache is in D23, Storage under State.
type CredentialProvider interface {
	// Fields are the adapter's own, such as api_key or office_id, user, password.
	// Called on a Connection's first use and again after an auth failure.
	Credentials(ctx context.Context, connectionID string) (map[string]string, error)
}

type Limiter interface {
	// Waits for one request on the limit key at most until ctx's deadline,
	// then returns ErrRateLimited. Writes and order reads go first (D27).
	Take(ctx context.Context, limitKey string, maxTPS float64, p Priority) error
}

type OfferProcessor interface {
	// Filters and sorts. Never changes an amount (D49).
	Process(ctx context.Context, scope Scope, offers []air.Offer) []air.Offer
}

// Interceptor wraps every air.Client call, like HTTP middleware.
type Interceptor func(ctx context.Context, call Call, next func(context.Context) (any, error)) (any, error)

type Call struct {
	Operation string // search, price, book, pay…
	Scope     Scope
	Request   any
}

type ExchangeRecorder interface {
	// Payloads arrive already redacted (cards, identity documents, credentials).
	Record(ctx context.Context, x Exchange)
}

type Exchange struct {
	ConnectionID, Operation string
	Request, Response       []byte // redacted wire text. Response is framed by its redacted length, so it replays
	Started                 time.Time
	Duration                time.Duration
	Error                   string // transport error, when no response arrived
}

// Transport returns the RoundTripper for a Connection, for example one that
// sends card payments through a PCI vault proxy. Default: direct HTTPS.
type Transport func(connectionID string) http.RoundTripper
```

## Performance and resilience

Budgets, measured in M0 on recorded supplier payloads ([results](milestones/m0/benchmarks.md)):

| Measure | Target |
|---|---|
| Engine overhead per supplier response, p99, 400 offers, decoding excluded (D19) | < 50 ms (M0: 31 to 34 ms) |
| XML decoding | Measured per channel. `encoding/xml` streaming does about 50 MB/s (D68). Air France-KLM, with mapping: about 62 MB/s, 0.2% of a live search (D19, [M1](milestones/m1/benchmarks.md)) |
| First results to caller | As soon as the fastest channel answers |
| Supplier latency | Measured and published per channel, never promised |

- **Parsing is the hot path.** NDC responses are large XML documents. Adapters use a streaming `encoding/xml` walker over `RawToken` (D68). A faster parser comes after v1.
- **Connections are expensive.** Keep-alive pools, gzip and HTTP/2 wherever the supplier supports them.
- **Identical searches collapse.** Singleflight and a short-TTL cache, kept within each supplier's look-to-book limits.
- **Public prices are shared.** With both opt-ins (D30), a search at one agency can answer another agency's search for the same public fares, which saves shop calls and look-to-book.
- **Limits come from the descriptor.** Rates apply per limit key and breakers per supplier endpoint, as described in "Many users, one engine". An open breaker or a shed request appears in coverage instead of being skipped silently.
- **Profiling is continuous.** Benchmarks and pprof run in CI against recorded payloads.

## Security and observability

- **Cards.** Card fields are opaque strings. With a vault proxy they carry tokens the proxy swaps for real numbers on the way out. Without one, the Huginn user is in PCI scope, and Huginn still never logs or stores card data.
- **Redaction.** Recording redacts card data, identity documents and credentials by default.
- **Telemetry.** OpenTelemetry traces and metrics per connection and operation: latency, errors, breaker state, look-to-book. Logs use `log/slog`.
