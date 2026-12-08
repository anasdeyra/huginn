# Phase 1 brief: foundation and search

Final. To be dispatched to a Sonnet agent. This is the prompt it receives, verbatim.

---

You are implementing phase 1 of milestone M1 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m1`. Another engineer plans and reviews; you write the code.

## Goal

Start the Air France-KLM NDC adapter, `adapters/afklm`, with everything later phases build on, and make it search. After this phase, `huginn.New(huginn.WithAdapter(afklm.New()))` streams Air France-KLM offers from a recorded AirShopping response, with prices that reconcile, local times with the right UTC offset, fare families, fare types and conditions. You also create `internal/airport`, the airport time zone table.

## Read first

1. `docs/milestones/m1/plan.md`: all of it. "The channel" and "Choices fixed for M1" settle most questions below.
2. `docs/decisions.md`: D18, D29, D31, D32, D34, D36, D42, D44, D47, D53, D59, D61, D65, D68, D69, D71, D72.
3. `docs/domain-model.md`: "Core types" table and "Invariants". `docs/adapters.md`: "Contract", "Capability descriptor", "Supplier state".
4. The code you build on:
   - `adapter/adapter.go`: `Adapter`, `Redactor`, `Redaction`, `Conn`, `OfferState`, `Shopper`, `ErrAuth`, `ErrStateUnreadable`, `EncodeState`, `DecodeState`, `Check`.
   - `adapter/descriptor.go`: `Load` and the schema your descriptor must pass.
   - `air/offer.go` (`Offer`, `OfferItem`, `Journey`, `Segment`, `Flight`, `Operator`, `FareComponent`, `Conditions`, `Penalty`, `Inclusion`, `Allowance`, cabins, fare types, penalty statuses and timings), `air/price.go` (`Price`, `TaxLine`, `Price.Validate`), `air/money.go` (`ParseMoney`), `air/errors.go` (`Error` and its codes), `air/request.go` (`SearchRequest`, `Slice`, `PassengerSpec`), `air/date.go`.
   - `internal/xmlbench/stream.go`: the M0 `RawToken` walker (D68). Copy its approach; do not import that package.
   - Root package: `engine.go` (`New`, `WithAdapter`, `WithCredentials`, `WithTransport`), `scope.go` (`Scope`, `ConnectionRef`, `StaticCredentials`), `hooks.go` (`Transport`), `search.go` (how the engine consumes `Shop`: it assigns passenger refs `P1`, `P2`… before calling you, stamps IDs and stores each `OfferState`).
5. The samples, in the gitignored `testdata/private/afklm/portal/` (D65). Directory names contain spaces and parentheses: quote them. Start with `01 - Type of journey/01 - Type of Journey/a_Booking as One-Way & Round-Trip/One Way/1_AirShoppingRQ.xml` and `1_AirShoppingRS.xml`.

Do not change `air`, `adapter`, `store`, `internal/transport` or the root package. If one must change, stop and report why.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. Standard library only: no new dependency, and do not run `go get` or `go mod tidy`.

## Security

- Credentials and certificates for the real channel exist on this machine outside the repo. Do not open, print, copy or search for them. This phase needs none: tests use made-up values such as `test-user`.
- Never log a credential value, a request body or a response body.

## Tasks

### 1. `internal/airport` (D71)

- `func Zone(code string) (*time.Location, bool)`: the IANA zone of an IATA airport code. Data comes from an embedded file `zones.tsv`, one `CODE<TAB>Zone/Name` line per airport, sorted by code. Parse it once (`sync.OnceValue`) and cache each `*time.Location`.
- Import `time/tzdata` in this package, so zones resolve on hosts with no zone files.
- Seed `zones.tsv` with exactly these airports, the ones the samples use:
  `AMS Europe/Amsterdam`, `ARN Europe/Stockholm`, `CAY America/Cayenne`, `CDG Europe/Paris`, `CPH Europe/Copenhagen`, `FCO Europe/Rome`, `FDF America/Martinique`, `FOR America/Fortaleza`, `FRA Europe/Berlin`, `GIG America/Sao_Paulo`, `GRU America/Sao_Paulo`, `LHR Europe/London`, `LYS Europe/Paris`, `NCE Europe/Paris`, `NTE Europe/Paris`, `ORY Europe/Paris`, `PTP America/Guadeloupe`, `TLS Europe/Paris`, `VIE Europe/Vienna`, `YUL America/Toronto`.
  Mark the file's loader with `shortcut: seed table covers the M1 samples only, upgrade when the user approves a full data source (D71)`.
- Test: every line loads, codes are unique and sorted, `CDG` is `Europe/Paris`, an unknown code returns false.

### 2. Adapter skeleton and descriptor

Files: `adapters/afklm/afklm.go`, `adapters/afklm/descriptor.yaml` (embedded with `go:embed`).

- `const Name = "afklm-ndc"`. `type Adapter struct{}` with `func New() *Adapter`, `Name()`, `Descriptor()` and `Redaction()`.
- `Redaction()` returns `Fields: []string{"Password", "CardNumber", "SeriesCode", "EnrollmentStatusText", "IdentityDocID"}`. The transport already masks every credential value and the standard headers.
- The descriptor for this phase declares only `shop`. Later phases add `price`, `book`, `pay` and `retrieve`:

```yaml
adapter: afklm-ndc
schema: 1
operations:
  shop:
    trip_types: [one_way, return, multi_city]
    passenger_types: [ADT, CHD, YTH, YCD]
content:
  fare_families: true
  fare_types: [published]
  conditions:
    offer: [penalties, no_show, baggage]
  penalty_amounts: stated
limits:
  sessions: stateless
  timeout_ms: {read: 25000, write: 45000}
```

- `adapter.Shopper` needs a `Price` method. Add one that returns `&air.Error{Code: air.CodeUnsupported, Detail: "price is not implemented yet"}`; phase 2 replaces it. The engine never calls it, because the descriptor does not declare `price`.

### 3. Connection settings

File: `adapters/afklm/settings.go`. Parse `Conn.Credentials` (a `map[string]string`) into a `settings` struct.

- Required keys: `endpoint` (base URL, such as `https://host:port`, no trailing slash), `user`, `password`, `party_id`, `iata_number`, `pseudo_city`, `agency_name`, `agency_email`, `agency_phone`.
- Optional: `aggregator_id` and `aggregator_name`.
- A missing required key is a plain error naming the key and the Connection ID, never a value: `afklm: connection "x": credential field "user" is missing`.

### 4. SOAP request

File: `adapters/afklm/soap.go`. Requests are hand-written `encoding/xml` structs that hold only the fields sent (D69). IATA NDC 18.2 sequences are alphabetical, and the sample requests show the order: declare struct fields in that order.

The envelope every request uses:

```xml
<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/">
  <soapenv:Header>
    <wsse:Security xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd">
      <wsse:UsernameToken>
        <wsse:Username>{user}</wsse:Username>
        <wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordText">{password}</wsse:Password>
      </wsse:UsernameToken>
    </wsse:Security>
    <trackingMessageHeader xmlns="http://www.af-klm.com/soa/xsd/MessageHeader-V1_0">
      <consumerRef>
        <userId>{user}</userId>
        <partyID>{party_id}</partyID>
        <consumerID>{user}</consumerID>
        <consumerLocation>External</consumerLocation>
        <consumerType>A</consumerType>
        <consumerTime>{now, UTC, 2006-01-02T15:04:05Z}</consumerTime>
      </consumerRef>
    </trackingMessageHeader>
    <MessageID xmlns="http://www.w3.org/2005/08/addressing">{id}</MessageID>
    <RelatesTo xmlns="http://www.w3.org/2005/08/addressing" RelationshipType="http://www.af-klm.com/soa/tracking/InitiatedBy">{id}</RelatesTo>
    <RelatesTo xmlns="http://www.w3.org/2005/08/addressing" RelationshipType="http://www.af-klm.com/soa/tracking/PrecededBy">{id}</RelatesTo>
  </soapenv:Header>
  <soapenv:Body>
    <IATA_AirShoppingRQ xmlns="http://www.iata.org/IATA/2015/00/2018.2/IATA_AirShoppingRQ">
      <Party>…</Party>
      <PayloadAttributes><CorrelationID>{id}</CorrelationID><VersionNumber>18.2</VersionNumber></PayloadAttributes>
      <Request>…</Request>
    </IATA_AirShoppingRQ>
  </soapenv:Body>
</soapenv:Envelope>
```

- `{id}` is a new lowercase UUID v4 per request, made from `crypto/rand` (a few lines; no dependency).
- The `Party` block:
  - `Participant/EnabledSystem/Name` and `SystemID` both carry `party_id`. When `aggregator_id` is set, send `Participant/Aggregator/AggregatorID` and `Name` (`aggregator_name`) instead.
  - `Recipient/ORA/AirlineDesigCode`, one `ORA` per carrier. Shop sends `AF` and `KL`. Later operations send the offer's or order's owner.
  - `Sender/TravelAgency`: `AgencyID` and `IATANumber` both carry `iata_number`, then `Name` (`agency_name`) and `PseudoCityID` (`pseudo_city`). OrderCreate adds `ContactInfoRefID` (phase 2); leave room for it.
- One table describes each service. Phase 1 fills AirShopping only:

| Operation | Path | SOAPAction | Body element and namespace |
|---|---|---|---|
| AirShopping | `/W001448/V02` | `http://www.af-klm.com/services/passenger/ProvideAirShopping/airShopping` | `IATA_AirShoppingRQ`, `http://www.iata.org/IATA/2015/00/2018.2/IATA_AirShoppingRQ` |
| OfferPrice | `/W002083/V01` | `http://www.af-klm.com/services/passenger/OfferPrice/offerPrice` | `IATA_OfferPriceRQ`, same pattern |
| OrderCreate | `/W001451/V02` | `http://www.af-klm.com/services/passenger/ProvideOrderCreate/provideOrderCreate` | `IATA_OrderCreateRQ` |
| OrderChange | `/W001739/V02` | `http://www.af-klm.com/services/passenger/OrderChange/orderChange` | `IATA_OrderChangeRQ` |
| OrderRetrieve | `/W001724/V02` | `http://www.af-klm.com/services/passenger/OrderRetrieve/orderRetrieve` | `IATA_OrderRetrieveRQ` |

  Put all five rows in the table now. Mark it `shortcut: paths unverified against the live sandbox, confirmed in M1 phase 4`.

### 5. The call helper and error mapping

One function sends any request: marshal the envelope, `POST` to `endpoint + path` with `http.NewRequestWithContext` and a `bytes.Reader` body (so the transport can retry reads), headers `Content-Type: text/xml; charset=utf-8` and `SOAPAction` with the action in double quotes, through `Conn.HTTP`. Do not set `Accept-Encoding`: Go's transport asks for gzip and decompresses by itself. Read at most 64 MB of the response.

Map the outcome:

- HTTP 401 or 403: an error wrapping `adapter.ErrAuth`.
- A SOAP `Fault` in the body (match the local name `Fault`; the prefix varies: `soap:`, `SOAP-ENV:`, `S:`), with children `faultcode` and `faultstring`:
  - HTTP 4xx: `&air.Error{Code: air.CodeSupplierRejected, SupplierCode: faultcode, SupplierText: faultstring}`. The supplier refused before acting.
  - Any other status: a plain error naming the fault, such as `afklm: soap fault ESB004F - Timeout when calling the provider (http 500)`. The engine turns a plain error into `supplier_unavailable` on a read and `ambiguous_outcome` on a write (D18). That is right: a gateway timeout may have reached the airline.
- Any other non-200 status: a plain error.
- HTTP 200 with NDC errors (`Error` elements directly under the `IATA_*RS` root, each with `Code`, `DescText`, `StatusText`): map the first one with one function that later phases reuse:
  - codes `254` and `900` (provider timeouts): a plain error;
  - codes `293`, `375` and `490` (the offer no longer exists): `&air.Error{Code: air.CodeOfferExpired, …}` with the supplier code and text;
  - any other code: `supplier_rejected` with `SupplierCode` = `Code` and `SupplierText` = `DescText`, plus `StatusText` when present.

### 6. The response walker (D68)

File: `adapters/afklm/walk.go`. A streaming walker over `xml.Decoder.RawToken` that dispatches on element paths, as `internal/xmlbench/stream.go` does, with these differences:

- **Paths start at the NDC root.** The samples wrap responses three ways: a full `S:Envelope`, a `<S:Body>` with no envelope start tag, or no wrapper at all. Make the first element whose local name starts with `IATA_` the root (empty path), so `Response/DataLists/PaxList/Pax/PaxID` means the same in every variant. `RawToken` does not check that tags balance, so the unbalanced variant decodes. Elements outside the root never reach a handler, except the SOAP `Fault` (task 5).
- **Match local names only.** Prefixes vary.
- **Never depend on sibling order.** A start handler appends a new element; a leaf handler sets a field on the last one. Attributes are read in start handlers (`CurCode`, `UnitCode`).

### 7. AirShopping request

File: `adapters/afklm/shop.go`. From `air.SearchRequest`:

```xml
<Request>
  <FlightCriteria>
    <OriginDestCriteria>                       <!-- one per slice, in order -->
      <DestArrivalCriteria><IATALocationCode>AMS</IATALocationCode></DestArrivalCriteria>
      <OriginDepCriteria><Date>2024-02-25</Date><IATALocationCode>NCE</IATALocationCode></OriginDepCriteria>
      <PreferredCabinType><CabinTypeName>ECONOMY</CabinTypeName></PreferredCabinType>
    </OriginDestCriteria>
  </FlightCriteria>
  <Paxs>
    <Pax><PaxID>PAX1</PaxID><PTC>ADT</PTC></Pax>   <!-- one per passenger, PAX1, PAX2… by position -->
  </Paxs>
  <ShoppingCriteria/>
</Request>
```

- Cabin: `economy` → `ECONOMY`, `premium_economy` → `PREMIUM`, `business` → `BUSINESS`. For `first` or no cabin, omit `PreferredCabinType`; the engine filters cabins itself because the descriptor declares no `filters`.
- `PaxID` is `PAX` plus the 1-based position in `req.Passengers`. Remember each `PassengerSpec.Ref` and `Type` by that position.
- Ignore `Carriers`, `DirectOnly` and `CorporateCodes`: the engine filters the first two locally and refuses the third before calling you.

### 8. Decoding the offer response

Decode in two steps: the walker fills NDC-shaped structs (unexported, in `adapters/afklm/ndc.go` or similar), then a separate mapping function turns them into `air` values. Keep both reusable: phase 2 decodes `IATA_OfferPriceRS`, whose offers sit at `Response/PricedOffer` instead of `Response/OffersGroup/CarrierOffers/Offer`, with the same children and the same `Response/DataLists`.

Paths, relative to the `IATA_AirShoppingRS` root:

- `Response/DataLists/PaxList/Pax`: `PaxID`, `PTC`.
- `Response/DataLists/PaxSegmentList/PaxSegment`: `PaxSegmentID`; `Dep/IATALocationCode`, `Dep/AircraftScheduledDateTime`; `Arrival/IATALocationCode`, `Arrival/AircraftScheduledDateTime`; `MarketingCarrierInfo/CarrierDesigCode`, `MarketingCarrierInfo/MarketingCarrierFlightNumberText`, `MarketingCarrierInfo/RBDCode` (OfferPrice and orders only); `OperatingCarrierInfo/CarrierDesigCode`, plus `OperatingCarrierInfo/OperatingCarrierFlightNumberText` and `OperatingCarrierInfo/CarrierName` when present.
- `Response/DataLists/PaxJourneyList/PaxJourney`: `PaxJourneyID`, `PaxSegmentRefID` (several, in order).
- `Response/DataLists/OriginDestList/OriginDest`: `OriginDestID`, `PaxJourneyRefID` (several).
- `Response/DataLists/PriceClassList/PriceClass`: `PriceClassID`, `Name`, `FareBasisCode`, `CabinType/CabinTypeName`.
- `Response/DataLists/BaggageAllowanceList/BaggageAllowance`: `BaggageAllowanceID`, `TypeCode` (`Checked` or `CarryOn`), `PieceAllowance/TotalQty`, `WeightAllowance/MaximumWeightMeasure` with attribute `UnitCode`.
- Each `Response/OffersGroup/CarrierOffers/Offer`:
  - `OfferID`, `OwnerCode`, `OfferExpirationDateTime`, `TotalPrice/TotalAmount` (attribute `CurCode`);
  - `JourneyOverview/JourneyPriceClass`: `PaxJourneyRefID`, `PriceClassRefID`;
  - `BaggageAllowance`: `BaggageAllowanceRefID`, `PaxJourneyRefID`, `PaxRefID` (several);
  - `OfferItem`: `OfferItemID`, `MandatoryInd`, `Price/BaseAmount`, `Price/TaxSummary/TotalTaxAmount`, `Price/TaxSummary/Tax` (`TaxCode`, `AddlTaxCode`, `Amount`), `Price/TotalAmount`, and `FareDetail`;
  - `OfferItem/FareDetail`: `PaxRefID` (several), `FarePriceType/FarePriceTypeCode`, and `FareComponent` elements with any of `FareTypeCode`, `FareBasisCode`, `PriceClassRefID`, `PaxSegmentRefID` (several) and `FareRule/Penalty` (`TypeCode`, `AppCode`, `DescText`, `PenaltyAmount` with `CurCode`).
- `Error` directly under the root: task 5.
- Ignore everything else, including `Warning`, `ServiceDefinitionList`, `Service` and `PayloadAttributes`.

### 9. Mapping to `air.Offer`

Per supplier offer:

1. **Items.** Keep the `OfferItem`s that have a `FareDetail`. If an item without one has `MandatoryInd` true, drop the whole offer: it includes a priced service such as an Economy Comfort seat, which `air` cannot show yet. Mark it `shortcut: offers with a mandatory service item are dropped, upgrade with the M2 services work`.
2. **Journeys.** For each `OriginDest`, in list order, take the one journey of this offer's `JourneyOverview/JourneyPriceClass` that the `OriginDest` lists. Its segments come in `PaxSegmentRefID` order. Number the offer's segments `S1`, `S2`… in that order and use these refs everywhere in the offer. Phase 2 numbers order segments the same way, so the fare copy (D31) matches them.
3. **Segments.** `Marketing` from `MarketingCarrierInfo`. `Operating` only when `OperatingCarrierInfo` is present; never copy the marketing carrier into it. Times: parse `AircraftScheduledDateTime` (`2006-01-02T15:04:05`, local, no offset) with `time.ParseInLocation` in the zone `airport.Zone` gives for the airport. An airport missing from the table drops the offer (D71).
4. **Passengers.** Map each NDC `PaxID` back to the search ref by position (`PAX2` is the second passenger). An unknown `PaxID` drops the offer.
5. **Item price.** `Base` = `BaseAmount`. `Taxes` = one `TaxLine` per `Tax` with `Code` = `TaxCode` (drop `AddlTaxCode`). When there is no `Tax` element and `TotalTaxAmount` is not zero, one `TaxLine` with an empty code and that amount (D72). `Total` = `TotalAmount`. Parse every amount with `air.ParseMoney` and its `CurCode`. The price must pass `Price.Validate`.
6. **Offer total** = `TotalPrice/TotalAmount`. It must equal the sum of the kept items' totals, in one currency. Otherwise drop the offer.
7. **Fare components.** A `FareDetail` lists `FareComponent` fragments: one with only `FareTypeCode`, one per fare component with `PriceClassRefID` and its `PaxSegmentRefID`s (and `FareBasisCode` from OfferPrice on), one per segment with a `FareRule`, and sometimes a `FareRule` holding only a `Remark`. Build one `air.FareComponent` per fragment that has a `PriceClassRefID`:
   - `SegmentRefs`: its segments as `S` refs.
   - `FareBasis`: the fragment's `FareBasisCode`, else the price class's `FareBasisCode`.
   - `FareFamily` and `FareFamilyName`: both the price class `Name` (AF-KLM states no separate code).
   - `Cabin`, from the price class `CabinTypeName`, case-insensitive: contains `PREMIERE` or `FIRST` → `first`; else contains `PREMIUM` → `premium_economy`; else contains `ECONOMY` → `economy`; else contains `BUSINESS` → `business`; else empty.
   - `BookingClass`: the `RBDCode` of its segments when every one has the same code, else empty. Shopping responses have none.
   - `FareType`: `published` when the `FareTypeCode` fragment (else `FarePriceTypeCode`) is `70J`, else `unknown`. Mark it `shortcut: only 70J is proven by a recorded response; 758 private and 70G/70M corporate wait for one (D59)`.
   - `Conditions`: from the first `FareRule` fragment whose `PaxSegmentRefID` is one of the component's segments. Each `Penalty`:
     - `TypeCode` `Change` goes to `Change`, `Cancellation` to `Cancel`, `NoShow` to `NoShow`. An `AppCode` starting with `NOSHOW` also goes to `NoShow`.
     - `Applies`: `AppCode` `PDE` is `before_departure`, `ADE` is `after_departure`, anything else is empty.
     - `Status`: `DescText` `NAV` or `false` is `not_allowed`, anything else `allowed`.
     - `Fee`: `PenaltyAmount` in its own `CurCode` when present (D32), else nil, which means "not stated", never free (D53). Ignore `ChangeFeeInd` and `CancelFeeInd`: their meaning is not proven.
   - `Inclusions`: for each `Offer/BaggageAllowance` whose `PaxJourneyRefID` is the journey holding the component's first segment, look up the `BaggageAllowance` entry. `Checked` gives `checked_bag`, `CarryOn` gives `cabin_bag`. `Allowance.Pieces` = `TotalQty`; skip the entry when it is zero or absent, because nothing is included. `Allowance.Kilograms` = `MaximumWeightMeasure` when `UnitCode` is `KG` and the value is a whole number. `SegmentRefs` = that journey's segments. `PassengerRefs` = the entry's passengers that the item covers.
   - A `FareDetail` with no `PriceClassRefID` fragment drops the offer.
8. **Expiry.** `ExpiresAt` = `OfferExpirationDateTime` (RFC 3339 with fraction and `Z`). Leave it zero when absent; the engine applies its default.
9. **State** (`adapters/afklm/state.go`): `adapter.EncodeState(Name, 1, json)` of `{offer_id, owner, items: [{id, pax: ["PAX1", …]}], passengers: [{ref, ptc}]}`, where `passengers[i]` is `PAX{i+1}`. Write the matching decoder now; phase 2 uses it.
10. **Dropped offers** never fail the search. Count them by reason and log one `slog.Warn` per response with the Connection ID and the counts, nothing else.

### 10. `Shop`

`Shop(ctx, c, req)` parses the settings, sends AirShopping, decodes and maps, and yields all offers as one batch. Any error is yielded once as `(nil, err)`.

## Tests

Standard library only. Put fixture tests behind a helper that calls `t.Skipf` when the sample file is missing (D65); the root is `../../testdata/private/afklm/portal`. Use made-up credential values. A test transport (an `http.RoundTripper`) serves a sample file for a given `SOAPAction` and keeps every request body for assertions; phases 2 and 3 extend it, so let it serve a queue of files per action.

1. `adapter.Check(afklm.New())` passes, and `adapter.Load` accepts the descriptor.
2. `internal/airport` as in task 1.
3. **Request.** Build the request for the one-way sample's search (NCE to AMS on 2024-02-25, two ADT, economy). Assert the URL path, the quoted `SOAPAction`, the `Content-Type`, the `UsernameToken` and `trackingMessageHeader` values, the party block, and that `Request/FlightCriteria/...` and `Request/Paxs/...` values equal those of `1_AirShoppingRQ.xml`. Compare values read with your walker, not bytes: the sample's `Party` values are placeholders.
4. **Shop on samples.** Through the test transport, `Shop` must keep exactly these offer counts: One Way 68, Open Jaw (`01 - …/b_Booking with Open-Jaw/XML examples/Open Jaw/`) 168, Multicity (`…/c_Booking with Multicity/XML examples/Multicity/`) 12, Instant Payment (`12 - Payment/12 - Payment/Instant Payment/`) 16, Differ Payment 48, and `13 - Form of payment/13 - Form of payment/Credit Card without surcharge/` (4.7 MB) 504. For every kept offer: each item's price passes `Validate`, items add up to the offer total, every segment time has a non-UTC location, every fare component has a fare basis, fare family and fare type `published`, and the state blob decodes.
5. **One known offer** (One Way, `OfferID` `d36d91b2-bf27-4a9e-ad91-b2bf278a0001`): total 256.88 EUR; one item for both passengers with base 206.00 EUR and one empty-code tax line of 50.88 EUR; one segment `AF 8270` NCE to AMS departing `2024-02-25T06:30:00+01:00`, operated by `WA`; fare family `Light`, fare basis `TYS0BALA`, cabin `economy`; a `Change` penalty `not_allowed`; expiry `2024-01-18T08:36:50.353Z`. Find it by decoding the state blobs.
6. **Instant Payment:** offers have two items, one for `P1` (ADT) and one for `P2` (CHD).
7. **Errors**, with synthetic responses: HTTP 500 with a SOAP fault gives a plain error that is not an `*air.Error`; HTTP 400 with a fault gives `supplier_rejected` with the fault code; HTTP 401 gives `adapter.ErrAuth`; HTTP 200 with `<Error><Code>911</Code><DescText>…</DescText></Error>` gives `supplier_rejected` with `SupplierCode` `911`; code `900` gives a plain error; code `490` gives `offer_expired`. A missing credential field names the field and no value.
8. **Through the engine** (external test package `afklm_test`): `huginn.New(huginn.WithAdapter(afklm.New()), huginn.WithCredentials(huginn.StaticCredentials{…}), huginn.WithTransport(…))`, a `Scope` with one `ConnectionRef{ID: "afklm", Adapter: afklm.Name}`, and the one-way search. The stream has one `offers` event with 68 offers, then `done` with coverage status `ok`.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: one call helper, one walker, one error mapper, one offer mapper. Split files by topic. No options, interfaces or configuration nobody asked for.
- Mark known limits with `shortcut: <the limit>, <when to upgrade>` comments.

## Rules

- Create only `internal/airport/` and `adapters/afklm/`. Do not edit `docs/`, `go.mod`, `go.sum` or any other package. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.
- If the samples contradict this brief, follow the samples and report the difference.

## Report

Reply with at most 400 words: the files you created, the walker's handler design, every place you followed a sample over this brief, every choice you made where the brief was silent (with the reason), anything you could not do, and the last lines of the test output.
