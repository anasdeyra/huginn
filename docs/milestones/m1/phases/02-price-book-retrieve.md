# Phase 2 brief: price, book, retrieve

Final. To be dispatched to a Sonnet agent after the phase 1 review. This is the prompt it receives, verbatim. If the phase 1 review changes a name used below, the planner updates this brief before dispatch and says so in the log.

---

You are implementing phase 2 of milestone M1 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m1`. Another engineer plans and reviews; you write the code.

## Goal

Extend the Air France-KLM adapter (`adapters/afklm`, built in phase 1) with `Price` (OfferPrice), `Book` on hold (OrderCreate) and `Retrieve` (OrderRetrieve), plus the OrderView decoder they share with phase 3's `Pay`. After this phase, an offer goes from search to a held order through `huginn.New`, and a retrieved order shows its status, items, passengers and tickets. Nothing in this phase moves money.

## Read first

1. `docs/milestones/m1/plan.md`: all of it, especially "The channel", "Choices fixed for M1" and "Known limits".
2. `docs/milestones/m1/log.md`: the phase 1 entry, for what the review changed.
3. `docs/decisions.md`: D18, D29, D31, D33, D42, D44, D46, D57, D65, D68, D69, D71, D72.
4. `docs/domain-model.md`: "Order items across suppliers", "Order lifecycle", "Fare data after booking".
5. The code:
   - `adapters/afklm/`: everything phase 1 wrote. Reuse its call helper, error mapper, walker, NDC structs, offer mapper, settings, state helpers and test transport. Do not write a second version of any of them. The names: `parseSettings`, `call` (it returns the body of an HTTP 200), `decode` (walk plus fault and NDC error mapping), `mapNDCError`, `walk` and `handlers`, `newNDCHandlers(offerPath)`, `mapper.offer` (it returns a drop reason instead of logging it), `mapOffers`, `encodeOfferState` and `decodeOfferState`, and in the tests `newTransport().serve`, `readSample`, `shopSample` and `values`. The mapper maps NDC passenger IDs by position to `[]air.PassengerSpec`; for Price, build that list from the state's passengers. Split a constructor out of `mapOffers` if Price needs a mapper on its own.
   - One phase 1 rule matters for orders too: an `Offer/BaggageAllowance` may list several journeys, and an inclusion covers the component's segments on the journeys the entry lists (log.md, phase 1).
   - `adapter/adapter.go`: `Booker` (`Book`, `Pay`, `Retrieve`), `OrderState`, `ErrStateUnreadable`, `EncodeState`, `DecodeState`.
   - `air/order.go` (`Order`, `OrderItem`, statuses, kinds, `TravelDocument`, `Coupon`, coupon statuses, `Passenger`, `Contact`), `air/request.go` (`BookRequest`, `BookRequest.Validate`), `air/date.go` (`ParseDate`).
   - Root package `order.go`: how the engine calls `Price`, `Book` and `Retrieve`, what it does with the returned state, and that it sets order and offer IDs itself. `farecopy.go`: how it matches fare components by segment refs (D31), which is why order segments must be numbered like offer segments.
6. The samples in `testdata/private/afklm/portal/` (D65), mainly:
   - `01 - Type of journey/01 - Type of Journey/a_Booking as One-Way & Round-Trip/One Way/`: `2_OfferPriceRQ.xml`, `2_OfferPriceRS.xml`, `3_OrderCreateRQ.xml`, `3_OrderCreateRS.xml`, `5_OrderRetrieveRQ.xml`, `5_OrderRetrieveRS.xml`;
   - `12 - Payment/12 - Payment/Differ Payment/`: `1_` to `4_OrderRetrieve ( before issuance)` and `6_OrderRetrieve ( after issuance)`;
   - `12 - Payment/12 - Payment/Instant Payment/` (an adult and a child, two order items);
   - `06 - Offer Price/06 - Offer Price/Strict Search and uspell at offerprice/2_OfferPriceRS.xml` (four priced offers).

Do not change `air`, `adapter`, `store`, `internal/transport`, `internal/airport` or the root package. If one must change, stop and report why.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. Standard library only: no new dependency, and do not run `go get` or `go mod tidy`.

## Security

- Do not open, print, copy or search for the real channel's credentials or certificates. Tests use made-up values.
- Never log a credential value, a passenger's personal data, a request body or a response body.

## Tasks

### 1. Descriptor

Add to `operations`: `price: {}`, `book: {hold: true, payment: separate}` and `retrieve: {}`. Add `order: [penalties, no_show]` under `content.conditions`. Do not declare `pay`: phase 3 does. `Booker` needs a `Pay` method, so add one that returns `&air.Error{Code: air.CodeUnsupported, Detail: "pay is not implemented yet"}`; the engine never calls it while `pay` is undeclared.

### 2. `Price` (OfferPrice)

Request, after the `Party` (with `Recipient/ORA` = the offer's owner) and `PayloadAttributes` that every request carries:

```xml
<Request>
  <DataLists>
    <PaxList>
      <Pax><PaxID>PAX1</PaxID><PTC>ADT</PTC></Pax>              <!-- every passenger of the offer, from the state -->
    </PaxList>
  </DataLists>
  <PricedOffer>
    <SelectedOffer>
      <OfferRefID>{offer_id}</OfferRefID>
      <OwnerCode>{owner}</OwnerCode>
      <SelectedOfferItem>                                        <!-- one per offer item in the state -->
        <OfferItemRefID>{item id}</OfferItemRefID>
        <PaxRefID>PAX1</PaxRefID>
      </SelectedOfferItem>
      <ShoppingResponseRefID/>
    </SelectedOffer>
  </PricedOffer>
</Request>
```

Response `IATA_OfferPriceRS`: `Response/DataLists` as in shopping, and one or more `Response/PricedOffer` elements with the children of a shopping `Offer`, plus `PaymentTimeLimitDateTime` (ignore it here). From OfferPrice on, fare components carry `FareBasisCode`, segments carry `MarketingCarrierInfo/RBDCode`, and item prices carry itemised `Tax` lines.

- Decode with phase 1's decoder and mapper, with the offer path `Response/PricedOffer`.
- Pick the priced offer whose `OfferID` equals the state's. The upsell sample returns four; ignore the others with `shortcut: upsell offers from OfferPrice are ignored, upgrade with M2 bundles`. When none matches, return `&air.Error{Code: air.CodeOfferExpired, Detail: "the supplier did not return the offer: search again"}`.
- A priced offer the mapper would drop (task 9 of phase 1) is `offer_expired` too, with the drop reason in the detail.
- Return the mapped offer and a new state blob. AF-KLM keeps the same offer and item IDs; take them from the response anyway.
- Decode the offer state with phase 1's `decodeOfferState`. Its `ErrStateUnreadable` passes through unwrapped (the engine turns it into `offer_expired`, D44).

### 3. OrderView decoder

One decoder for `IATA_OrderViewRS`, which OrderCreate, OrderChange (phase 3) and OrderRetrieve all return. Paths relative to the `IATA_OrderViewRS` root:

- `Response/DataLists`: the lists phase 1 decodes, plus `ContactInfoList/ContactInfo` (`ContactInfoID`, `EmailAddress/EmailAddressText`, `Phone/PhoneNumber`) and, on `PaxList/Pax`, `ContactInfoRefID` and `Individual` (`Birthdate`, `GivenName`, `Surname`, `TitleName`).
- `Response/Order`: `OrderID`, `OwnerCode`, `StatusCode`, `PaymentTimeLimitDateTime`, `TotalPrice/TotalAmount` (with `CurCode`), and each `OrderItem` with `OrderItemID`, `StatusCode`, `Price` (as an offer item's) and `FareDetail` (as an offer item's).
- `Response/TicketDocInfo`: `PaxRefID`, `RefdOrder/OrderItem/OrderItemRefID`, and `Ticket` with `TicketNumber`, `TicketDocTypeCode` and each `Coupon` (`CouponNumber`, `CouponStatusCode`, `CurrentCouponFlightInfo/CurrentAirlineInfo/PaxSegmentRefID`).
- `PaymentInfo` directly under the root, with `PaymentStatusCode`: decode it now; phase 3 uses it.
- `Error` directly under the root: phase 1's error mapper.
- Ignore `BookingRef` (the PNR has no `air` field yet, see decisions.md Open), `Service`, `Party`, `Warning` and the rest.

Map to `air.Order`:

- `SupplierRef` = `OrderID`. `PaymentTimeLimit` = `Order/PaymentTimeLimitDateTime` (UTC, zero when absent, as after issuance).
- `Status` (D42): `K` is `on_hold`, `T` is `issued`, anything else is `unknown`. `SB` means AF-KLM took the payment but failed to issue: it must stay `unknown`, never guessed.
- `Journeys`: one per `OriginDest` in list order, each with the journey it lists. Number segments `S1`, `S2`… exactly as phase 1 numbers offer segments, with the same segment mapping (times through `internal/airport`). An airport missing from the table fails the call with a plain error (D71): an order cannot be dropped.
- `Passengers`: one per `PaxList/Pax`. `Ref` from the state's NDC-to-ref mapping, `Type` = `PTC`, `Title` = `TitleName`, `FirstName` = `GivenName`, `LastName` = `Surname`, `BirthDate` = `Birthdate`, and `Contacts` from the referenced `ContactInfo`: `EmailAddressText` as `email`, `PhoneNumber` as `phone`.
- `Items`: one per `OrderItem` (D33):
  - `ID` = `"I"` plus the first 12 hex characters of the SHA-256 of `OrderItemID`. It is stable across Retrieve and survives a state rebuild (D44).
  - `Kind` = `flight` when there is a `FareDetail`, else `service`.
  - `Status`: `K` `held`, `T` `issued`, `X` `cancelled`, anything else `unknown`.
  - `Price`, `PassengerRefs` and `Fares` exactly as phase 1 maps an offer item. `SegmentRefs` = the union of its fare components' segments, in `S` order.
  - `Documents`: every `TicketDocInfo` whose `RefdOrder/OrderItem/OrderItemRefID` is this item. `Number` = `TicketNumber`; `Kind` = `ticket` for `TicketDocTypeCode` `T` or `C`, `emd` for `J` or `Y` (skip any other); `PassengerRef` from `PaxRefID`; `Coupons` with `Number` = `CouponNumber`, `SegmentRef` from `PaxSegmentRefID`, and `Status`: `I` or `O` `open`, `F` or `L` `used`, `E`, `G` or `X` `exchanged`, `R` or `RF` `refunded`, `V` `voided`, anything else `unknown`.
- The order state blob (`adapter.EncodeState(Name, 1, json)`): `{order_id, owner, passengers: [{ref, ptc, pax_id}], items: [AF-KLM order item IDs, in order], total}` where `total` is the `Order/TotalPrice/TotalAmount` as `air.Money`. Phase 3's `Pay` needs the items and the total.

### 4. `Book` on hold (OrderCreate)

- **Hold only.** When `req.Hold` is false, return `&air.Error{Code: air.CodeUnsupported, Detail: "Air France-KLM books on hold only: book with hold, then pay"}` before any HTTP call, with `shortcut: instant Book is refused, upgrade when M2 settles instant Book on separate channels (decisions.md, Open)`.
- **Passengers.** The refs in `req.Passengers` must equal the offer's passengers in the state, as a set. Otherwise return `invalid_request` naming the missing or extra ref.
- `req.ExpectedTotal` is not checked: a hold moves no money (D46). Say so in a comment.
- Request (the sample `3_OrderCreateRQ.xml` shows the order of elements):

```xml
<Party>… Sender/TravelAgency gains <ContactInfoRefID>CTC0</ContactInfoRefID> after AgencyID …</Party>
<PayloadAttributes>…</PayloadAttributes>
<Request>
  <CreateOrder>
    <SelectedOffer>
      <OfferRefID>{offer_id}</OfferRefID>
      <OwnerCode>{owner}</OwnerCode>
      <SelectedOfferItem><OfferItemRefID>{item id}</OfferItemRefID><PaxRefID>PAX1</PaxRefID></SelectedOfferItem>
      <ShoppingResponseRefID>NOT_USED</ShoppingResponseRefID>
    </SelectedOffer>
  </CreateOrder>
  <DataLists>
    <ContactInfoList>
      <ContactInfo>                                              <!-- the agency, from the settings -->
        <ContactInfoID>CTC0</ContactInfoID>
        <EmailAddress><EmailAddressText>{agency_email}</EmailAddressText></EmailAddress>
        <Phone><PhoneNumber>{agency_phone}</PhoneNumber></Phone>
      </ContactInfo>
      <ContactInfo>                                              <!-- one per passenger with contacts: CTC1, CTC2… -->
        <ContactInfoID>CTC1</ContactInfoID>
        <EmailAddress><EmailAddressText>…</EmailAddressText></EmailAddress>
        <Phone><PhoneNumber>…</PhoneNumber></Phone>
      </ContactInfo>
    </ContactInfoList>
    <PaxList>
      <Pax>
        <ContactInfoRefID>CTC1</ContactInfoRefID>                <!-- only when the passenger has contacts -->
        <Individual>
          <Birthdate>1994-02-16</Birthdate>                      <!-- only when set -->
          <GivenName>ADTA</GivenName>
          <IndividualID>ID1</IndividualID>
          <Surname>DISTRIBNDC</Surname>
          <TitleName>MR</TitleName>                              <!-- only when set -->
        </Individual>
        <PaxID>PAX1</PaxID>
        <PTC>ADT</PTC>                                           <!-- the type code from the offer state -->
      </Pax>
    </PaxList>
  </DataLists>
</Request>
```

  A passenger's contacts: the first `email` gives `EmailAddressText`; the first `phone` or `mobile` gives `PhoneNumber`, with spaces removed. Other contact kinds are not sent.
- Decode the response with task 3. Return the order and its state. The order's passengers keep the refs of `req.Passengers`.

### 5. `Retrieve` (OrderRetrieve)

- Request: `Request/OrderFilterCriteria/Order` with `OrderID` and `OwnerCode`, and `Recipient/ORA` = the owner (see `5_OrderRetrieveRQ.xml`).
- Decode with task 3 and return the order and a fresh state.
- **Rebuild (D44).** When `adapter.DecodeState` fails, use `order.Order.SupplierRef` as the order ID (if it is empty, return the `ErrStateUnreadable`), take the owner from its first two letters, and map each NDC passenger to the stored order's passenger with the same last name, first name and type code, case-insensitive. An unmatched passenger keeps its NDC ID as ref. Mark it `shortcut: a rebuilt state maps passengers by name and takes the owner from the order ID, upgrade if AF-KLM order IDs change form`.

## Tests

Extend phase 1's test transport and helpers. Fixture tests skip when the sample is missing (D65). Use made-up credential values.

1. **Price request.** For the One Way sample's offer `d36d91b2-bf27-4a9e-ad91-b2bf278a0001` (from `1_AirShoppingRS.xml`), the request's `OfferRefID`, `OwnerCode`, `OfferItemRefID`, `PaxRefID`s and `PaxList` equal `2_OfferPriceRQ.xml`'s.
2. **Price response,** One Way: total 256.88 EUR; the item's taxes are `YR` 4.00, `FR` 9.86, `FR` 18.90, `IZ` 2.26, `O4` 3.00 and `QX` 12.86 EUR; booking class `T`, fare basis `TYS0BALA`; conditions `Change` and `Cancel` each `not_allowed` before and after departure, and `NoShow` `not_allowed`; a `cabin_bag` inclusion of 1 piece and 12 kg on `S1` for both passengers.
3. **Upsell:** pricing `ebc90633-e0dc-43ac-8906-33e0dcf30001` against the Strict Search sample returns that offer only. Pricing an ID the response lacks gives `offer_expired`.
4. **Book request,** One Way and Differ Payment: `SelectedOffer` values equal the sample's; each `Pax` has the sample's `PTC`, names, title and birth date; each passenger's contact resolves to the sample's email and phone; `CTC0` carries the settings' agency email and phone, and `Sender/TravelAgency/ContactInfoRefID` is `CTC0`.
5. **Book response:** One Way gives `SupplierRef` `AF057U240FEAA`, `on_hold`, `PaymentTimeLimit` `2024-01-25T10:00:00Z`, one `held` flight item of 256.88 EUR for `P1` and `P2` on `S1`. Differ Payment gives `KL074U241B4BA` with two held items of 260.77 and 234.77 EUR, for the adult and the child, on segments `S1`, `S2` (outbound via CDG) and `S3` (return). Instant Payment gives two items as well.
6. **Book without hold** returns `unsupported` with no HTTP request. A missing or extra passenger ref returns `invalid_request` with no HTTP request.
7. **Retrieve:** the request equals `5_OrderRetrieveRQ.xml`'s `Order` values. One Way `5_OrderRetrieveRS.xml` gives `issued`, a zero `PaymentTimeLimit`, and tickets `0572304200264` and `0572304200265` on the item, one per passenger, each with one `open` coupon on `S1`. Differ Payment `4_…` gives `on_hold`, and `6_…` gives `issued` with two tickets of three coupons each.
8. **Rebuild:** `Retrieve` with an unreadable state and a stored order that has a supplier reference and passengers returns the order with the stored refs. With no supplier reference it returns `adapter.ErrStateUnreadable`.
9. **Through the engine,** Differ Payment: search (AMS to VIE on 2024-03-16 and back on 2024-03-21, one ADT and one CHD, economy; the engine filters cabins itself (D58), and the sample's offer is economy), price the sample's offer, book on hold with the sample's passengers, retrieve (served `4_…`): the final order is `on_hold`, stored, and its flight items carry fare families and fare bases (from the supplier or the D31 copy). To find the sample's offer among the engine's offers, decode `1_AirShoppingRS.xml` with your own decoder, take the offer whose ID is `2_OfferPriceRQ.xml`'s `OfferRefID`, and pick the engine offer with the same itinerary key (`air.ItineraryKey`) and total; fail if that is not exactly one.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: one OrderView decoder and one order mapper, reused by Book, Retrieve and phase 3's Pay. Split files by operation.
- Mark known limits with `shortcut: <the limit>, <when to upgrade>` comments.

## Rules

- Edit only `adapters/afklm/`. Do not edit `docs/`, `go.mod`, `go.sum` or any other package. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.
- If the samples contradict this brief, follow the samples and report the difference.

## Report

Reply with at most 400 words: the files you created or changed, how Book and Retrieve share the order mapper, every place you followed a sample over this brief, every choice you made where the brief was silent (with the reason), anything you could not do, and the last lines of the test output.
