# Domain model

One canonical air model, independent of any supplier. Adapters translate into it. Nothing outside an adapter sees a supplier's shapes.

## Core types

```mermaid
classDiagram
  class Connection {
    ID
    Adapter
    LimitKey
    DescriptorVersion
  }
  class Offer {
    ID
    ConnectionID
    ExpiresAt
    PriceGuarantee
    Public
    Total Money
  }
  class OfferItem {
    PassengerRefs
    Price
    Fares FareComponent list
  }
  class FareComponent {
    SegmentRefs
    FareBasis
    BookingClass
    Cabin
    FareFamily
    FareType
    CorporateCode
    Net
    Conditions
    Inclusions Inclusion list
  }
  class Inclusion {
    Kind
    Allowance
    SegmentRefs
    PassengerRefs
  }
  class Conditions {
    Change Penalty
    Cancel Penalty
    NoShow Penalty
    Rules RuleText list
  }
  class Journey {
    Segments
  }
  class Segment {
    Marketing Flight
    Operating Operator
    Origin
    Destination
    DepartureAt
    ArrivalAt
  }
  class Service {
    Kind
    Price
    SegmentRefs
    PassengerRefs
    Inclusions Inclusion list
  }
  class Price {
    Base Money
    Taxes TaxLine list
    Total Money
    FiledBase Money
  }
  class Passenger {
    Ref
    Type
    Name
    Contacts
    IdentityDocuments
  }
  class Order {
    ID
    SupplierRef
    Status
    PaymentTimeLimit
  }
  class OrderItem {
    ID
    Kind
    Status
    Price
    PassengerRefs
    SegmentRefs
    Fares FareComponent list
  }
  class TravelDocument {
    Number
    Kind
    Coupons
  }
  Connection "1" --> "*" Offer
  Offer "1" *-- "1..*" OfferItem
  OfferItem --> "1..*" Journey
  Journey *-- "1..*" Segment
  OfferItem --> Price
  OfferItem *-- "1..*" FareComponent
  FareComponent --> "1..*" Segment
  FareComponent *-- "1" Conditions
  FareComponent *-- "*" Inclusion
  Service *-- "*" Inclusion : bundle contents
  Offer --> "*" Service : extras
  Order ..> Offer : created from
  Order "1" *-- "1..*" OrderItem
  Order --> "1..*" Passenger
  OrderItem *-- "*" FareComponent
  OrderItem --> "*" Service
  OrderItem --> "*" TravelDocument
```

| Type | Meaning | Rule |
|---|---|---|
| Connection | One point of sale (office ID or IATA number) on one supplier channel, reached through one access credential | Its descriptor version is recorded on every offer and order it produces. Connections behind the same access credential share a limit key |
| Offer | An immutable, priced proposal from one connection | A price change produces a new offer. Expired offers cannot be booked. An offer found with a corporate code keeps it, and Price, Book and Pay reuse it (D37) |
| Segment | One flight leg as sold | `Marketing` (airline code and flight number) is always set. `Operating` is optional and may carry only a name, such as "KLM Cityhopper", with no code or number. When it is absent, the supplier did not say: displays fall back to the marketing carrier, and adapters never copy marketing into operating |
| FareComponent | The fare one passenger type pays on one or more segments | Carries the fare basis, booking class, cabin and fare family. Booking class and cabin live here, not on Segment, because they can differ per passenger type. Fare type is `published`, `private`, `corporate` or `unknown`, and a corporate component names the corporate code that unlocked it (D36). `Net` is true only when the supplier says the amount is net (D38) |
| Conditions | What a fare allows: change, cancel, no-show | Each penalty is allowed, not allowed or unknown, with an optional fee and whether it applies before or after departure. Unknown is never reported as allowed or not allowed. The supplier's rule text is kept verbatim by category, and Huginn never parses free text into the structured fields |
| Service | A seat, bag, meal or bundle sold for a price | Priced the same way before and after booking. A bundle lists what it contains as inclusions |
| Inclusion | An extra that comes free with a fare family or a bundle, such as 1 x 23 kg bag | Has no price and no status. It belongs to the fare component or bundle that grants it, and goes when that goes. Fare component inclusions are copied at Book like the rest of the fare (D31) |
| Order | The supplier's confirmed record: NDC order or PNR | The supplier's order is the source of truth for every field it returns. Huginn is the source for fare data the supplier drops after booking (D31). Status mirrors the supplier's order status, or is derived from item statuses when the supplier has none (D42) |
| OrderItem | One priced part of an order, as the supplier records it | Kind is `flight`, `service` or `fee`. A flight item has at least one fare component. Service and fee items have none. Items mirror the supplier's own items 1:1, and each names the passengers and segments it covers. When the supplier keeps no items (GDS PNR, LCC booking), the adapter builds one per unit the supplier can change or cancel on its own (D33). Status lives per item and mirrors the supplier's (D42). Carries the fare components it was sold with (D31) |
| TravelDocument | A ticket or EMD with its coupons | Residual value is derived from coupon state, never stored |
| Passenger | Traveller data for one order | Type is ADT, CHD, INF or another passenger type code. Name as on the identity document |

## Supporting types

```go
// Shape settled. Exact names are fixed in M0.
type SeatMap struct {
	Segments []SegmentSeatMap
}

type SegmentSeatMap struct {
	SegmentRef string
	Rows       []SeatRow
}

type SeatRow struct {
	Number int
	Seats  []Seat
}

type Seat struct {
	Column          string   // A, B, C…
	Available       bool
	Characteristics []string // window, aisle, exit, extra_legroom, bassinet…
	ServiceID       string   // the seat Service that sells it; empty when free or not for sale
}

type SharedPrice struct { // display-only (D30)
	ItineraryKey string
	ConnectionID string // the caller's Connection that would price it
	Total        Money
	FareFamily   string
	BookingClasses []string // per segment, when the source states them
	Age          time.Duration // how old the source search is
}

type CancelQuote struct {
	Action    string  // void, refund or cancel (no refund)
	Refund    *Money  // nil when nothing is refunded
	Penalty   *Money  // in the supplier's currency (D32)
	Taxes     []TaxLine // refundable taxes, by tax code
	ExpiresAt time.Time // zero when the supplier states none
}
```

A cancel quote is informational (D48). `Cancel` does not reference it and refunds what the supplier decides when it runs.

## Order items across suppliers

Order items mirror the supplier's own items (D33). One supplier returns a flight item per passenger, another one per journey, another one for the whole order, and Huginn keeps each as returned. A GDS PNR or an LCC booking has no items, so its adapter builds one per unit the supplier can change or cancel on its own.

For display, Huginn derives a per-passenger, per-journey view of an order from its items: fare components, inclusions, services and travel documents. The view carries no prices. Order items are the only source of price, so totals reconcile with the supplier.

## Offer lifecycle

```mermaid
stateDiagram-v2
  [*] --> Indicative: search result
  Indicative --> Priced: Price
  Priced --> Booked: Book
  Indicative --> Expired: supplier TTL
  Priced --> Expired: TTL or guarantee lapsed
  Booked --> [*]
  Expired --> [*]
```

Re-pricing never mutates an offer. It returns a new offer with a new ID.

`Public` is derived: true only when every fare component has fare type `published` (D36). Only public offers feed the shared price tier (D30). A shared price is not an offer and is not part of this lifecycle: it has no ID, cannot be booked, and becomes an offer only through `Price` on the caller's own Connection.

## Order lifecycle

Statuses come from the supplier (D42). Each order item mirrors the status the supplier gives it: `held`, `issued`, `voided`, `refunded` or `cancelled`. A supplier status the adapter cannot map is `unknown`, never guessed.

The order mirrors the supplier's order status when the supplier has one. When it has none, as with a GDS PNR or an LCC booking, the order status is derived from its items, first match wins:

1. Any item `issued`: **Issued**.
2. Any item `held`: **OnHold**.
3. Any item `unknown`: **Unknown**. Huginn never guesses that an unmapped item is closed.
4. All items `voided`, all `refunded` or all `cancelled`: that status.
5. Otherwise, every item is closed with mixed outcomes: **Closed**. An order with no items is **Unknown**.

Huginn runs no background jobs. When a hold passes its `PaymentTimeLimit`, the supplier cancels it, and Huginn sees that on the next `Retrieve`. `Pay` always goes to the supplier and is never refused on the local clock, because some suppliers allow a grace period. Callers that want reminders or automatic payment schedule them from `PaymentTimeLimit` (D43).

So an order with the outbound issued and the return refunded stays Issued. Callers read item statuses for the detail. The diagram shows the whole-order path when every item moves together.

```mermaid
stateDiagram-v2
  [*] --> OnHold: Book with hold
  [*] --> Issued: Book instant
  OnHold --> OnHold: AddServices, PassengerUpdate
  OnHold --> Issued: Pay
  OnHold --> Cancelled: Cancel, or supplier drops the hold
  Issued --> Issued: AddServices, PassengerUpdate, ReshopConfirm
  Issued --> Voided: Cancel inside void window
  Issued --> Refunded: Cancel with refund
  Issued --> Cancelled: Cancel without refund
  Voided --> [*]
  Refunded --> [*]
  Issued --> Closed: items close with mixed outcomes
  Cancelled --> [*]
  Closed --> [*]
```

## Fare data after booking

Some suppliers stop returning the fare family, conditions or rule text once an order exists. Huginn keeps them (D31):

- **Book** copies each priced fare component from the offer onto its order item.
- **Retrieve** takes every field the supplier returns. A field the supplier no longer returns is filled from the copy and marked with source `booking`. A field from the supplier is marked `supplier`.
- **ReshopConfirm** replaces the copy on the exchanged order items with the fare components of the new offer.

An exchange takes three calls. `Reshop` lists alternatives. `ReshopQuote` prices one, with fare difference, penalty and tax delta. `ReshopConfirm` commits it.

## Invariants

- **Money.** `Money{Amount int64, Currency string}`: integer minor units plus an ISO 4217 code. No floats anywhere. Every amount carries its own currency, and nothing has an implied currency (D32).
- **Minor units.** The number of decimal places comes from the ISO 4217 table: 0 for JPY, 2 for EUR, 3 for TND or KWD. An adapter rejects a supplier amount with more decimals than its currency allows, so no rounding ever happens silently.
- **One currency per price.** Base, taxes and total in a Price are in the selling currency, and so is every Price in an Offer. Adding amounts in two currencies is an error. Huginn never converts currencies.
- **Filed fare.** When the supplier files a fare in another currency, the adapter keeps it in `FiledBase`. It is informational and never enters a sum.
- **Penalty fees** keep the currency the supplier states, which may differ from the selling currency.
- **NUC** is not a currency. It never becomes Money and survives only in the rule text.
- **Taxes.** Every supplier tax code, such as `FR`, `QX` or `YQ`, survives from offer to ticket to refund. When a supplier states only a tax total, the price carries one tax line with an empty code, which never names a real tax (D72).
- **IDs.** Huginn issues its own offer and order IDs. The store maps them to supplier IDs: NDC offer item, service and order item IDs, or a PNR record locator.
- **Time.** Flight times are local to the airport and stored with their time zone. Adapters place a supplier's local time, stated without an offset, with one shared airport table. An offer at an airport missing from it is dropped (D71).
- **Capabilities.** Offers and orders record the descriptor version they were produced under, so past behaviour stays explainable.
