# Adapters

An adapter translates one supplier channel into the canonical model. Every adapter lives in `adapters/<name>` under Apache-2.0.

## Contract

Each group of operations is a small Go interface. An adapter implements only what its channel supports, and its descriptor must say the same.

```go
// Sketch only.
type Shopper interface {
	Shop(ctx context.Context, req ShopRequest) iter.Seq2[[]air.Offer, error]
	Price(ctx context.Context, req PriceRequest) (air.Offer, error)
}

type Booker interface {
	Book(ctx context.Context, req BookRequest) (air.Order, error)
	Pay(ctx context.Context, req PayRequest) (air.Order, error)
	Retrieve(ctx context.Context, ref air.OrderRef) (air.Order, error)
}

type Ancillaries interface {
	SeatMap(ctx context.Context, req SeatMapRequest) (air.SeatMap, error)
	Services(ctx context.Context, req ServicesRequest) ([]air.Service, error)
	AddServices(ctx context.Context, req AddServicesRequest) (air.Order, error)
}

type Exchanger interface {
	Reshop(ctx context.Context, req ReshopRequest) ([]air.Offer, error)
	ReshopQuote(ctx context.Context, req ReshopQuoteRequest) (air.Offer, error)
	ReshopConfirm(ctx context.Context, req ReshopConfirmRequest) (air.Order, error)
}

type PassengerUpdater interface {
	PassengerUpdate(ctx context.Context, req PassengerUpdateRequest) (air.Order, error)
}

type Canceller interface {
	QuoteCancel(ctx context.Context, ref air.OrderRef) (air.CancelQuote, error)
	Cancel(ctx context.Context, req CancelRequest) (air.Order, error)
}
```

## Capability descriptor

The descriptor declares what a channel can do. The engine reads it to route requests, refuse unsupported operations with a clear reason, and set limits. Values below are illustrative.

```yaml
adapter: amadeus-ndcx
version: 1.0.0
operations: [shop, price, book, pay, retrieve, seatmap, services,
             add_services, reshop, passenger_update, cancel]
price:
  guarantee: in-session          # until-deadline | in-session | none
  hold: true                     # book now, pay before the time limit
servicing:
  void: true
  refund: quote-and-execute
  exchange: true
  passenger_update: [contacts, documents]
payments: [agency-cash, card]
content:
  fare_families: true
  seat_maps: true
  services: [bag, seat, meal, bundle]
limits:
  max_tps: 10
  sessions: stateless
carriers:                        # per-carrier overrides on aggregator channels
  XX:
    hold: false
  YY:
    exchange: false
```

Aggregator channels such as Amadeus NDC[X] support different features per carrier. The `carriers` block refines the descriptor for each one.

## Conformance

A connection can be enabled only when all three hold:

1. The adapter implements every operation its descriptor claims.
2. It passes the conformance suite: recorded-fixture replay for each claimed operation, plus checks on money, taxes, IDs and redaction.
3. Live sandbox suites run per carrier, nightly and on every change to shared code. One carrier failing never blocks another carrier's release.

## Adding a channel

```mermaid
flowchart LR
  A["Sandbox access,<br/>supplier terms cleared"] --> B["Write descriptor"]
  B --> C["Implement shop, price,<br/>book, pay, retrieve"]
  C --> D["Record fixtures,<br/>pass conformance"]
  D --> E["Enable for booking"]
  E --> F["Add servicing operations"]
  F --> G["Extend descriptor,<br/>re-run conformance"]
```

The target: a standards-compliant carrier reaches search and book in weeks, by one engineer, with no change to engine code.

## First adapters

| Package | Channel | Notes |
|---|---|---|
| `amadeusndcx` | Amadeus NDC[X] | SOAP. Features differ per carrier group, so the descriptor uses per-carrier overrides. Needs Amadeus certification. |
| `amadeusgds` | Amadeus GDS | Classic content and fallback. Stateful SOAP sessions are pooled in the adapter. |
| `afklm` | Air France-KLM NDC | Direct connect. |
| `ba` | British Airways / IAG NDC | Direct connect. Other IAG carriers are added one by one. |

## Before publishing an adapter

Supplier specifications are often shared under agreement. Confirm each supplier's terms allow publishing an integration before its adapter goes public. This is a release gate for v0.1.
