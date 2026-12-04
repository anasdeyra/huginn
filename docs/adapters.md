# Adapters

An adapter translates one supplier channel into the canonical model. Every adapter lives in `adapters/<name>` under Apache-2.0.

## Contract

Each group of operations is a small Go interface. An adapter implements only what its channel supports, and its descriptor must say the same.

```go
// Names fixed in M0 (package adapter).

// Adapter is what the engine registers (D22). Check refuses an adapter that
// declares an operation it does not implement.
type Adapter interface {
	Name() string       // such as afklm-ndc
	Descriptor() []byte // the descriptor YAML, usually from go:embed
}

// Redactor is optional: the supplier fields that recordings must mask.
type Redactor interface {
	Redaction() Redaction // header names, plus XML element or JSON key names
}

// Conn is everything an adapter gets about the Connection it serves.
type Conn struct {
	ID          string
	Credentials map[string]string // from CredentialProvider
	HTTP        *http.Client      // pooling, limits, breaker, recording and redaction already applied
	Descriptor  Descriptor        // after the Connection's restrict (D50)
}

// A canonical value plus the adapter's supplier state blob (D29).
type OfferState struct {
	Offer air.Offer
	State []byte
}

type OrderState struct {
	Order air.Order
	State []byte
}

type Shopper interface {
	Shop(ctx context.Context, c Conn, req air.SearchRequest) iter.Seq2[[]OfferState, error]
	Price(ctx context.Context, c Conn, offer OfferState) (OfferState, error)
}

// Optional. Prices given flights without a search, such as Amadeus Edifact
// informative pricing by booking class. Declared as price.by_itinerary (D51).
type ItineraryPricer interface {
	PriceItinerary(ctx context.Context, c Conn, req air.SharedPriceRequest) (OfferState, error)
}

type Booker interface {
	Book(ctx context.Context, c Conn, offer OfferState, req air.BookRequest) (OrderState, error)
	Pay(ctx context.Context, c Conn, order OrderState, req air.PayRequest) (OrderState, error)
	Retrieve(ctx context.Context, c Conn, order OrderState) (OrderState, error) // rebuilds State when it cannot decode it (D44)
}

type Ancillaries interface {
	SeatMap(ctx context.Context, c Conn, offer *OfferState, order *OrderState, req air.SeatMapRequest) (air.SeatMap, error)
	Services(ctx context.Context, c Conn, offer *OfferState, order *OrderState) ([]air.Service, error)
	AddServices(ctx context.Context, c Conn, order OrderState, req air.AddServicesRequest) (OrderState, error)
}

type Exchanger interface {
	Reshop(ctx context.Context, c Conn, order OrderState, req air.ReshopRequest) ([]OfferState, error)
	ReshopQuote(ctx context.Context, c Conn, order OrderState, offer OfferState) (OfferState, error)
	ReshopConfirm(ctx context.Context, c Conn, order OrderState, offer OfferState, req air.ReshopConfirmRequest) (OrderState, error)
}

type PassengerUpdater interface {
	PassengerUpdate(ctx context.Context, c Conn, order OrderState, req air.PassengerUpdateRequest) (OrderState, error)
}

type Canceller interface {
	QuoteCancel(ctx context.Context, c Conn, order OrderState, req air.CancelRequest) (air.CancelQuote, error)
	Cancel(ctx context.Context, c Conn, order OrderState, req air.CancelRequest) (OrderState, error)
}
```

Adapters return `ErrAuth` when the supplier refuses the credentials, `ErrStateUnreadable` when a state blob cannot be decoded (D44), and `*air.Error` for supplier refusals and price changes (`air.CheckExpectedTotal`, D46). `EncodeState` and `DecodeState` write and check the adapter name and format version at the start of each blob.

Adapters never touch `Storage`, the lease or idempotency keys. The engine loads the record, takes the lease, passes the state in, and commits the state the adapter returns. Huginn offer and order IDs are issued by the engine, so an adapter works only with supplier IDs, kept in its state.

## Capability descriptor

The descriptor declares what a channel can do. The engine reads it to route requests, refuse unsupported operations with a clear reason, and set limits. It describes the supplier channel only: how a screen renders data is the caller's concern, and where a display choice hides a supplier fact, the fact is declared (D53). Values below are illustrative.

```yaml
adapter: amadeus-ndcx
schema: 1                          # descriptor schema version, owned by Huginn. The engine refuses a descriptor it cannot read (D56)
operations:                        # one map: a bare entry means supported in every state (D53)
  shop:
    trip_types: [one_way, return, multi_city]
    max_slices: 6                  # most journeys in one search (matrix: 2 to 6 per carrier)
    max_passengers: 9
    passenger_types: [ADT, CHD, INF]  # codes as in air.PassengerSpec
    currency_override: true        # the caller may ask a selling currency other than the point of sale's
    fare_request: [published, private, corporate]  # fare types a search can ask for (D62)
    filters: [cabin, carriers, direct_only, max_stops, time_window, flight_number, free_baggage, refundable]  # applied by the supplier. Any other filter in the request is applied by the engine after the search (D58)
  price:
    guarantee: until-deadline      # until-deadline | in-session | none (NDC[X] is stateless)
    by_itinerary: false            # true: prices given flights without a search (D51)
  book:
    hold: true                     # book now, pay before the time limit
    payment: separate              # separate | with-book. with-book: one supplier call books and pays, so there is no hold and no pay operation (D57)
    passenger_data:                # what the supplier accepts at Book (D62)
      name_max_length: 59
      genders: [M, F, X]
      document_kinds: [passport, visa, address]
      contact_kinds: [phone, email, mobile, rep_contact]
      loyalty: [frequent_flyer]
  pay:
    methods: [cash, card, credit, easy_pay]  # cash: agency settlement. credit: retained airline credit. easy_pay: IATA Easy Pay (D62)
    card_brands: [VI, CA, AX, DC, DS, JC, TP]  # TP is UATP. Only when `card` is a method
    card_fields_required: [holder_name, cvv]  # from holder_name, holder_address, holder_email, cvv. Number and expiry are always required
    settlement: [bsp, arc, direct]
    ticket_stock: airline          # airline | neutral
    same_day: true                 # may pay within 24 hours of departure
    installments: false
    three_ds: one_step             # one_step | none
  retrieve: {}
  seat_map:
    when: [shop, held, issued]
  services:                        # Services and AddServices share one declaration
    kinds: [checked_bag, cabin_bag, seat, meal, bundle]
    when: [shop, held, issued]
    by_passenger: true             # can act on one passenger of a multi-passenger order item (D35, D60). Default false
    held: {kinds: [seat, meal]}    # a state key overrides only what differs
  reshop:                          # Reshop, ReshopQuote and ReshopConfirm
    when: [held, issued]
    all_segments: true             # an exchange may touch every segment
    change_kinds: [date, time_only, cabin, itinerary, partially_flown]
    change_location: true          # origin or destination may change, not only dates
    ancillaries: true              # bought services are carried over and re-priced
    by_passenger: false
    held: {all_segments: false}
  passenger_update:
    fields: [contacts, documents, frequent_flyer, title, first_name, last_name, gender, birth_date, special_services]
    when: [held, issued]
    issued: {fields: [contacts, documents, special_services]}
  cancel:
    modes: [release, void, refund] # release: held order, void: issued ticket in its void window, refund: issued ticket
    quote: true                    # supplier supports QuoteCancel (D48)
    by_passenger: true
content:
  fare_families: true
  fare_types: [published, private, corporate]  # the fare types the adapter can tell apart. Anything else is `unknown` (D59)
  net_fares: false                 # the supplier states when an amount is net (D38)
  commissions: false               # the supplier returns the agent commission. Carried as data, never used for markup (D49)
  conditions:                      # which fare-condition data the supplier returns, and on what (D53)
    offer: [penalties, no_show, rule_text, baggage]
    order: [penalties, no_show, refundable, exchangeable]
  penalty_amounts: stated          # stated | none. none: the supplier says "allowed" with no price, so no caller may call it free
corporate:                         # absent: the channel takes no corporate code (D37)
  fields: [corporate_id]           # Air France-KLM would declare [corporate_id, osin]
  required: [corporate_id]
limits:
  max_tps: 10                      # per limit key, that is per access credential
  sessions: stateless              # stateless | pooled (pooled: Huginn keeps stateful supplier sessions, D29)
  max_sessions: 4                  # pool cap per limit key, only when pooled
  timeout_ms: {read: 8000, write: 30000}
carriers:                          # per-carrier narrowing on aggregator channels (D54)
  XX:
    operations:
      book: {hold: false}
  YY:
    operations:
      reshop: false
```

Vocabularies are closed, so a new value is a schema change:

| Name | Values |
|---|---|
| State (`when`) | `shop` (no order yet), `held`, `issued` (the item statuses of D42) |
| Service kind | `checked_bag`, `cabin_bag`, `seat`, `meal`, `bundle`, `sports_equipment`, `pet`, `lounge`, `priority`, `fast_track`, `other` (a supplier service with no canonical kind, listed under its supplier name) |
| Passenger field | `contacts`, `documents`, `frequent_flyer`, `title`, `first_name`, `last_name`, `gender`, `birth_date`, `special_services` (accessibility and similar requests) |
| Payment method | `cash`, `card`, `credit`, `easy_pay` |
| Cancel mode | `release`, `void`, `refund` |

Absent means unknown. A feature flag inside an operation is `true` (supported, and conformance proves it), `false` (the engine refuses with a clear reason) or absent (unknown: the engine lets the request through and surfaces the supplier's answer). An operation missing from `operations` is not offered (D61).

Per-state overrides: an operation's top-level keys are the default for every state in `when`, and a state key (`held:`, `issued:`) overrides only the keys it names.

Reserved, with no v1 interface: `split`, `schedule_change` and `reprice_order` (D55). An adapter declares none of them yet.

Aggregator channels such as Amadeus NDC[X] support different features per carrier. The `carriers` block narrows the descriptor for each one: it is a partial descriptor of the same shape, and merging follows the same rules as `restrict` (D54).

The descriptor ships with the adapter and states what the channel can do. A Connection's config may narrow it with a `restrict` block, never widen it (D50, D54). `restrict` has the same shape as the descriptor: every list is intersected with the descriptor's, and every boolean or operation can only go from true to false. For example, an office with no ticketing authority drops `pay`, a contract with no card payments drops `card` from `pay.methods`, and a contract with no name changes drops `first_name` and `last_name` from `passenger_update.fields`. The engine routes and refuses using the merged result, and `GET /v1/connections` shows it.

The descriptor has no version number of its own. Its version is the hash of the merged descriptor (adapter, carrier override and `restrict`, as canonical JSON and SHA-256), recorded on every offer and order. The engine stores each merged descriptor once under its hash, so past behaviour stays explainable (D56).

An adapter sets each fare component's fare type from what the supplier says: `published`, `private` or `corporate`. When the response does not say, the fare type is `unknown`, and `Net` stays false unless the supplier states it. `Public` follows from the fare types (D36). A wrong fare type leaks a private or corporate fare to other agencies, so conformance tests cover it with recorded published, private and corporate responses.

An adapter sends the corporate code it receives only to its own supplier, and keeps it in the offer's supplier state for Price, Book and Pay (D37). When the supplier rejects the code, the adapter fails the shop with `corporate_rejected`. It never retries without the code.

## Supplier state

An offer or order's supplier state blob (D29) is a cache, not a record (D44). Each blob starts with its adapter name and format version. When an adapter cannot decode a blob, for example after a format change:

- **Order.** The adapter rebuilds its state by retrieving the order with the supplier reference, which is stored outside the blob. Data the supplier does not return, such as tour codes and commission data (D38), is lost.
- **Offer.** The offer is treated as expired, and the caller prices again.

## Conformance

A connection can be enabled only when all three hold:

1. The adapter implements every operation its descriptor claims.
2. It passes the conformance suite: recorded-fixture replay for each claimed operation, plus checks on money, taxes, IDs and redaction.
3. Live sandbox suites run per carrier. One carrier failing never blocks another carrier's release. A suite that writes, such as AF-KLM's, which creates an order and issues a ticket, runs only on demand after approval (D74).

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
| `afklm` | Air France-KLM NDC | Direct connect over mutual TLS. Search to ticket since M1, see below. |
| `iberia` | Iberia NDC | Direct connect. Other IAG carriers, such as British Airways, are added one by one after v1. |
| `transavia` | Transavia direct API | Low-cost carrier API, not NDC. The adapter builds order items itself (D33). The descriptor declares only the servicing Transavia exposes. |
| `amadeusgds` | Amadeus Edifact (GDS) | Classic GDS content through Amadeus Web Services over SOAP, not raw Edifact messages. Stateful sessions are pooled in the adapter. |

After v1: `amadeusndcx` (Amadeus NDC[X], SOAP, per-carrier descriptor overrides, needs Amadeus certification) and `ba` (British Airways NDC). The descriptor example above uses NDC[X] only because it shows per-carrier overrides.

## Air France-KLM (`afklm-ndc`)

Built in M1 ([plan](milestones/m1/plan.md), [log](milestones/m1/log.md)) and run once from search to ticket on the AF-KLM sandbox. SOAP 1.1 over HTTPS with a client certificate, IATA NDC 18.2, one path and `SOAPAction` per service. The descriptor:

```yaml
adapter: afklm-ndc
schema: 1
operations:
  shop:
    trip_types: [one_way, return, multi_city]
    passenger_types: [ADT, CHD, YTH, YCD]
  price: {}
  book: {hold: true, payment: separate}
  pay:
    methods: [cash]
    settlement: [bsp]
    ticket_stock: airline
    when: [held]
  retrieve: {}
content:
  fare_families: true
  fare_types: [published]
  conditions:
    offer: [penalties, no_show, baggage]
    order: [penalties, no_show]
  penalty_amounts: stated
limits:
  sessions: stateless
  timeout_ms: {read: 25000, write: 45000}
```

- **Connection settings.** Credential map keys: `endpoint`, `user`, `password`, `party_id`, `iata_number`, `pseudo_city`, `agency_name`, `agency_email` and `agency_phone` are required. `aggregator_id` and `aggregator_name` are optional and replace the enabled system in the party block. The transport masks every value in recordings. The client certificate is the caller's, through the `Transport` hook (D70).
- **Search.** One AirShopping request per airline, AF and KL, sent at the same time, because AF-KLM rejects a request that names both (D73). Each airline's offers arrive as one batch. The search fails only when no airline gave an offer.
- **Offers.** Shopping states only a tax total, carried as one tax line with an empty code until Price itemises it (D72). Flight times are local and placed with the airport table (D71). An offer with a mandatory priced service item, such as an Economy Comfort seat, is dropped until `air` can show it (decisions.md, Open). Upsell offers from OfferPrice are ignored.
- **Fare type.** Only `70J` maps to `published`. Anything else is `unknown` until a recorded response proves the private and corporate codes (D59).
- **Book.** Hold only. OrderCreate never takes a payment, and every order is created held. Book without `Hold`, and Book with services, are refused with `unsupported` before any call.
- **Pay.** Agency cash (BSP) only, as one OrderChange that issues the tickets. The price guard (D46) compares `ExpectedTotal` with the order total stored at Book or the last Retrieve, before anything is sent. All payment statuses `FAILED` give `supplier_rejected`. `PENDING`, `FAILED` beside `SUCCESSFUL`, or an order still held after issuance give `ambiguous_outcome`, so the engine retrieves the order (D18).
- **Retrieve.** OrderRetrieve. It also rebuilds an unreadable order state (D44).
- **Statuses.** Order `K` is on hold and `T` issued. Item `K` is held, `T` issued and `X` cancelled. Anything else, AF-KLM's support status `SB` included, is unknown (D42). Coupon `I` is open only in the issuance response.
- **Errors.** HTTP 401 and 403 are auth failures. A SOAP fault is `supplier_rejected` on a 4xx and a plain error on a 5xx, which the engine reports as `supplier_unavailable` on a read and `ambiguous_outcome` on a write (D18). NDC errors 254 and 900 (provider timeouts) are plain errors, 293, 375 and 490 are `offer_expired`, and any other is `supplier_rejected` with AF-KLM's code and text. A missing setting is `supplier_unavailable`, so a write that never left Huginn does not read as ambiguous.
- **Redaction.** Besides credentials: `Password`, card fields, `IdentityDocID`, `EnrollmentStatusText`, and every `EmailAddressText` and `PhoneNumber`, because AF-KLM echoes the agency contact in another form, such as a phone without its `+`.
- **Servicing gaps.** No seats, ancillaries, reshop, cancel, void, refund or passenger update yet (M2). No corporate codes, card payment or infants.

## Before publishing an adapter

Supplier specifications are often shared under agreement. Confirm each supplier's terms allow publishing an integration before its adapter goes public. This is a release gate for v0.1.
