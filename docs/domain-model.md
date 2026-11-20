# Domain model

One canonical air model, independent of any supplier. Adapters translate into it. Nothing outside an adapter sees a supplier's shapes.

## Core types

```mermaid
classDiagram
  class Connection {
    ID
    Adapter
    DescriptorVersion
  }
  class Offer {
    ID
    ConnectionID
    ExpiresAt
    PriceGuarantee
    Total Money
  }
  class OfferItem {
    PassengerRefs
    Price
    FareDetails
  }
  class Journey {
    Segments
  }
  class Segment {
    Carrier
    FlightNumber
    Origin
    Destination
    DepartureAt
    ArrivalAt
    Cabin
    BookingClass
  }
  class Service {
    Kind
    Price
    SegmentRefs
    PassengerRefs
  }
  class Price {
    Base Money
    Taxes TaxLine list
    Total Money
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
    Status
    Price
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
  Offer --> "*" Service : extras
  Order ..> Offer : created from
  Order "1" *-- "1..*" OrderItem
  Order --> "1..*" Passenger
  OrderItem --> "*" Service
  OrderItem --> "*" TravelDocument
```

| Type | Meaning | Rule |
|---|---|---|
| Connection | One configured supplier channel with its credentials | Its descriptor version is recorded on every offer and order it produces |
| Offer | An immutable, priced proposal from one connection | A price change produces a new offer. Expired offers cannot be booked |
| Service | A seat, bag, meal or bundle | Priced the same way before and after booking |
| Order | The supplier's confirmed record: NDC order or PNR | The supplier's order is the source of truth |
| OrderItem | One priced part of an order | Status lives per item. Order status is derived from items |
| TravelDocument | A ticket or EMD with its coupons | Residual value is derived from coupon state, never stored |
| Passenger | Traveller data for one order | Type is ADT, CHD, INF or another passenger type code. Name as on the identity document |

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

## Order lifecycle

```mermaid
stateDiagram-v2
  [*] --> OnHold: Book with hold
  [*] --> Issued: Book instant
  OnHold --> OnHold: AddServices, PassengerUpdate
  OnHold --> Issued: Pay
  OnHold --> Cancelled: Cancel, or time limit passed
  Issued --> Issued: AddServices, PassengerUpdate, ReshopConfirm
  Issued --> Voided: Cancel inside void window
  Issued --> Refunded: Cancel with refund
  Issued --> Cancelled: Cancel without refund
  Voided --> [*]
  Refunded --> [*]
  Cancelled --> [*]
```

An exchange takes three calls. `Reshop` lists alternatives. `ReshopQuote` prices one, with fare difference, penalty and tax delta. `ReshopConfirm` commits it.

## Invariants

- **Money.** `Money{Amount int64, Currency string}`: integer minor units plus an ISO 4217 code. No floats anywhere.
- **Taxes.** Every supplier tax code, such as `FR`, `QX` or `YQ`, survives from offer to ticket to refund.
- **IDs.** Huginn issues its own offer and order IDs. The store maps them to supplier IDs: NDC offer item, service and order item IDs, or a PNR record locator.
- **Time.** Flight times are local to the airport and stored with their time zone.
- **Capabilities.** Offers and orders record the descriptor version they were produced under, so past behaviour stays explainable.
