# Phase 3 brief: pay and the full flow

Final. Refined from the phase 2 code on 2026-11-26. This is the prompt the Sonnet agent receives, verbatim.

---

You are implementing phase 3 of milestone M1 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m1`. Another engineer plans and reviews; you write the code.

## Goal

Finish the Air France-KLM adapter's D39 minimum with `Pay`: agency cash payment through an issuance OrderChange. Then prove search to ticket through `huginn.New` on three recorded flows, with no engine change, and measure how long AF-KLM shopping responses take to decode (D19). This is the only phase whose call moves money: every check that can run before the HTTP call must run before it.

## Read first

1. `docs/milestones/m1/plan.md`, and the phase 1 and phase 2 entries of `docs/milestones/m1/log.md`.
2. `docs/decisions.md`: D18, D31, D40, D42, D43, D44, D46, D53, D62, D65.
3. `docs/architecture.md`: "Book and pay flow".
4. The code:
   - `adapters/afklm/`: everything phases 1 and 2 wrote. Reuse, never rewrite: `parseSettings`, `call`, `decode`, `orderHandlers`, `mapOrder(doc, refs, issuance)`, `decodeOrderState` and the `orderState` blob (`OrderID`, `Owner`, `Passengers` with `Ref` and `PaxID`, `Items` as AF-KLM order item IDs, `Total`), `contactInfo` and `agencyContactID` (`book.go`), the service `svcOrderChange` (`soap.go`), and `(*Adapter).Retrieve`, which rebuilds an unreadable state (D44). `ndcDoc.Payments` holds every root `PaymentInfo/PaymentStatusCode`.
   - `adapters/afklm/afklm.go` holds the `Pay` stub that returns `unsupported`. Replace it.
   - Tests in package `afklm_test`: `newTransport().serve(action, status, body)` (an action with nothing queued fails with a transport error), `readSample`, `shopSample`, `offerState`, `sampleOfferID`, `samplePassengers`, `book`, `retrieve`, `conn`, `creds`, `values`, `requestValues`, `eur`, `unexpired`, `mustDate`, the sample directory constants `oneWay`, `instant`, `differ`, `differBefore`, `differAfter`, and the actions `actionShopping`, `actionPrice`, `actionCreate`, `actionRetrieve`. `engine_test.go` has `TestFlowThroughEngine` (Differ Payment, search to retrieve). `order_internal_test.go` shows how to build a synthetic OrderView body.
   - `air/request.go` (`PayRequest`, `Payment`, `PaymentCash`), `air/errors.go` (`CheckExpectedTotal`), `air/money.go` (`Money.String`, which prints `256.88 EUR`).
   - Root package `order.go`: `Pay` and `reconcile`. The engine refuses a payment kind the descriptor does not list. After a Pay error that is not an `*air.Error`, or that is one with code `ambiguous_outcome`, it retrieves the order and returns it with `ambiguous_outcome` (D18). `errmap.go`: `callErr`.
   - `internal/xmlbench/xmlbench_test.go`, function `bench`: how M0 reports p50 and p99 per iteration.
5. Samples in `testdata/private/afklm/portal/` (D65):
   - One Way (`oneWay`): `4_OrderChange(Issuance)RQ.xml`, `4_OrderChange(Issuance)RS.xml`, `5_OrderRetrieveRS.xml`.
   - Instant Payment (`instant`): `4_OrderChange(Issuance)RQ.xml`, `4_OrderChange(Issuance)RS.xml`, `5_OrderRetrieveRS.xml`.
   - Differ Payment (`differ`): `4_OrderRetrieve ( before issuance)RS.xml`, `5_OrderChange(Issuance)RQ.xml`, `5_OrderChange(Issuance)RS.xml`, `6_OrderRetrieve ( after issuance)RS.xml`.
   - BSP Cash: `13 - Form of payment/13 - Form of payment/BSP Cash/`, files `1_` to `4_`.

Do not change `air`, `adapter`, `store`, `internal/transport`, `internal/airport` or the root package. If the full flow shows one must change, stop and report why: that is an M1 finding the planner records.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. Standard library only: no new dependency, and do not run `go get` or `go mod tidy`.

## Security

- Do not open, print, copy or search for the real channel's credentials or certificates. Tests use the made-up values of `creds()`.
- Never log a credential value, a passenger's personal data, a request body or a response body.

## Tasks

### 1. Descriptor

Add under `operations`:

```yaml
  pay:
    methods: [cash]
    settlement: [bsp]
    ticket_stock: airline
    when: [held]
```

`when: [held]` makes the engine refuse Pay on an issued order before any call. The engine treats an `unknown` order as held, so an `SB` order can still be sent to AF-KLM, which decides (D42, D43).

### 2. `Pay` (OrderChange issuance), in a new `pay.go`

In this order, and nothing before step 5 may send a request:

1. `req.Payment.Kind` other than `air.PaymentCash` returns `&air.Error{Code: air.CodeUnsupported, Detail: "Air France-KLM takes agency cash only"}`. The engine refuses it first; this is a second guard.
2. `parseSettings(c.ID, c.Credentials)`.
3. `decodeOrderState(order.State)`. When it fails, call `(*Adapter).Retrieve` with the same `adapter.OrderState` (it rebuilds the state, D44) and decode the state it returns. No payment has been sent at that point, so a failed retrieve must not read as `ambiguous_outcome`: an `*air.Error` passes through, and anything else becomes `&air.Error{Code: air.CodeSupplierUnavailable, Detail: "the order could not be retrieved before paying: " + err.Error()}`.
4. **Price guard (D46).** `air.CheckExpectedTotal(req.ExpectedTotal, st.Total)`. Its `price_changed` error passes through. Mark it `// shortcut: the guard uses the total stored at Book or the last Retrieve, upgrade to a retrieve before pay if AF-KLM reprices held orders`.
5. `call(ctx, c, s, svcOrderChange, []string{st.Owner}, rq)` with this `Request` (compare `4_OrderChange(Issuance)RQ.xml`; the Party carries no agency `ContactInfoRefID` in OrderChange, and `newEnvelope` already adds it only for OrderCreate):

```xml
<Request>
  <DataLists>
    <ContactInfoList>
      <ContactInfo>                                              <!-- contactInfo, as Book builds the agency's -->
        <ContactInfoID>CTC0</ContactInfoID>
        <EmailAddress><EmailAddressText>{agency_email}</EmailAddressText></EmailAddress>
        <Phone><PhoneNumber>{agency_phone}</PhoneNumber></Phone>
      </ContactInfo>
    </ContactInfoList>
  </DataLists>
  <Order><OrderID>{st.OrderID}</OrderID><OwnerCode>{st.Owner}</OwnerCode></Order>
  <PaymentInfo>
    <Amount>256.88</Amount>                                      <!-- st.Total without currency: strings.TrimSuffix(st.Total.String(), " "+st.Total.Currency) -->
    <ContactInfoRefID>CTC0</ContactInfoRefID>
    <OrderItemRefID>{AF-KLM order item ID}</OrderItemRefID>     <!-- one per st.Items, in order -->
    <PaymentInfoID>PMT1</PaymentInfoID>
    <PaymentMethod><Cash/></PaymentMethod>
    <TypeCode>NAV</TypeCode>
  </PaymentInfo>
</Request>
```

6. `decode(data, orderHandlers)`. Then, from `doc.Payments`:
   - any `FAILED`: return `&air.Error{Code: air.CodeSupplierRejected, Detail: "Air France-KLM refused the payment"}`;
   - else any `PENDING`: return `&air.Error{Code: air.CodeAmbiguousOutcome, Detail: "Air France-KLM has not confirmed the payment: retrieve the order before paying again"}`. AF-KLM uses `PENDING` for a payment started or unknown, so a caller must not pay again blindly; the engine retrieves the order and returns it with this error.
7. Map with `mapOrder(doc, refs, true)`, where `refs` maps each state passenger's `PaxID` to its `Ref`, as `Retrieve` builds it. `true` makes coupon `I` (issued, in this response only) open. Return the order and its fresh state.
8. An order that comes back `unknown` (AF-KLM's `SB`: payment taken, issuance failed) is returned with no error. Log one `slog.Warn("afklm: order needs Air France-KLM support", "connection", c.ID, "order", order.SupplierRef)` and nothing else: the agency must call AF-KLM support.

A mapping failure after step 5 stays a plain error: the engine reports `ambiguous_outcome` and retrieves the order, which is right because the payment may have been taken.

### 3. Pay request per sample (adapter level)

In a new `pay_test.go` (package `afklm_test`), add `actionChange = "http://www.af-klm.com/services/passenger/OrderChange/orderChange"` and a `bspCash` directory constant. For One Way, Instant Payment, Differ Payment and BSP Cash: shop the sample (`shopSample`), pick its offer (`offerState` with `sampleOfferID`), book it on hold with `samplePassengers` against `3_OrderCreateRS.xml`, then `Pay` with cash against the issuance response. Assert:

- the request path is `/W001739/V02` and `Party/Recipient/ORA/AirlineDesigCode` is the owner;
- `requestValues(t, body, "IATA_OrderChangeRQ")` equals the sample request's, except `Request/DataLists/ContactInfoList/ContactInfo/EmailAddress/EmailAddressText` and `.../Phone/PhoneNumber`, which equal `creds()`'s `agency_email` and `agency_phone`;
- the returned order is `issued`, and every coupon is `open`.

The expected values come from the samples:

| Sample | Issuance files | Amount | Order items | Tickets |
|---|---|---|---|---|
| One Way | `4_…RQ/RS` | `256.88` | `eb0bc998-46ea-4f2a-a51a-f12e0b288991` | `0572304200264`, `0572304200265`, one coupon each |
| Instant Payment | `4_…RQ/RS` | `203.18` | `c02c535e-902f-4f19-9d94-051e0a10f02e`, `b4fe50a1-1bcb-46e0-8af6-9cabd115a067` | `0572304328572`, `0572304328573` |
| Differ Payment | `5_…RQ/RS` | `495.54` | `f582b45a-cf33-4d37-bea1-0175ba58a889`, `cbe1f839-46dc-4e9c-a867-43e44a54ebb4` | `0742102661505`, `0742102661506`, three coupons each |
| BSP Cash | `4_…RQ/RS` | `87.87` | `c6952217-246e-48b8-b29d-7edc9f61280a` | `0742102661267` |

### 4. Failure paths (adapter level, in `pay_test.go`)

Start each from a One Way order booked as in task 3, unless stated otherwise, and count only the OrderChange requests.

- A kind other than cash gives `unsupported`, with no OrderChange request.
- `ExpectedTotal` of 256.87 EUR gives `price_changed` with `NewTotal` 256.88 EUR, with no OrderChange request. 256.88 EUR passes.
- The issuance response with every `SUCCESSFUL` replaced by `FAILED` (`bytes.ReplaceAll`) gives `supplier_rejected`.
- The same with `PENDING` gives `ambiguous_outcome`.
- The issuance response with every `StatusCode` of `T` set to `SB` (a regexp on `<(\w+:)?StatusCode>T<`) gives an `unknown` order with `unknown` items, and no error.
- Unreadable state (Differ Payment): book, then set the state to `[]byte("junk")` and keep the booked order. Serve `4_OrderRetrieve ( before issuance)RS.xml` and `5_OrderChange(Issuance)RS.xml`. Pay sends an OrderRetrieve, then the OrderChange with Amount `495.54` and both items. When the retrieve fails in transport (nothing queued), Pay returns `supplier_unavailable` and sends no OrderChange.

### 5. Search to ticket through the engine

Turn `TestFlowThroughEngine` into a table over three flows. Each runs, through `huginn.New` with the test transport and `creds()`: search, price, book on hold, pay with cash and `ExpectedTotal` equal to the sum of the held order's item totals, then retrieve. Serve `1_AirShoppingRS.xml` and `2_OfferPriceRS.xml` through `unexpired`, then `3_OrderCreateRS.xml`, the issuance response and the retrieve response. Find the sample's offer among the engine's offers as the current test does (same itinerary key and total, exactly one).

| Flow | Search (economy) | Retrieve served after pay |
|---|---|---|
| One Way | NCE to AMS on 2024-02-25, two ADT | `5_OrderRetrieveRS.xml` |
| Instant Payment | CDG to FRA on 2024-03-16, one ADT and one CHD aged 8 | `5_OrderRetrieveRS.xml` |
| Differ Payment | AMS to VIE on 2024-03-16 and back on 2024-03-21, one ADT and one CHD aged 8 | `differAfter`; also retrieve once between book and pay, served `differBefore`, and assert `on_hold` |

For each flow assert: Pay returns an `issued` order with the held order's ID and the tickets of task 3; the final Retrieve returns that ID, `issued`, the same tickets, coupons `open`; every flight item's fare components have a fare basis and a fare family, and `FromBooking` equal to `["inclusions"]` (OrderView states no bags, so the D31 copy fills them; any other field listed there means the order lost it, so report it).

Then one more engine case on One Way: queue no OrderChange response, so the transport fails the Pay, and queue `5_OrderRetrieveRS.xml`. The engine returns `ambiguous_outcome` together with the retrieved `issued` order, which has the held order's ID.

### 6. Decoding benchmarks (D19)

In a new internal test file `bench_test.go` (package `afklm`), `BenchmarkDecodeAirShopping` with one sub-benchmark per sample: One Way `1_AirShoppingRS.xml` (0.5 MB), Open Jaw (`01 - Type of journey/01 - Type of Journey/b_Booking with Open-Jaw/XML examples/Open Jaw/1_AirShoppingRS.xml`, 1.9 MB) and Credit Card without surcharge (`13 - Form of payment/13 - Form of payment/Credit Card without surcharge/1_AirShoppingRS.xml`, 4.7 MB). Each iteration runs `decode(data, shopHandlers)` and `mapOffers("bench", doc, specs)`, with `specs` built once from the decoded `doc.Pax` (refs `P1`, `P2`…, type from `PTC`). Silence the drop warnings with `slog.SetDefault(slog.New(slog.DiscardHandler))` and restore the old default afterwards. Report `b.SetBytes`, `b.ReportAllocs`, and p50 and p99 per iteration in milliseconds exactly as `internal/xmlbench`'s `bench` does. Skip when a sample is missing. Report the numbers; the planner writes `benchmarks.md`.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: Pay reuses the call helper, the OrderView decoder, the order mapper and the state helpers. No second version of any.
- Mark known limits with `shortcut: <the limit>, <when to upgrade>` comments.

## Rules

- Edit only `adapters/afklm/`. Do not edit `docs/`, `go.mod`, `go.sum` or any other package. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass. Run the benchmark once with `go test -run '^$' -bench DecodeAirShopping -benchtime 20x ./adapters/afklm/`.
- If the samples contradict this brief, follow the samples and report the difference.

## Report

Reply with at most 400 words: the files you created or changed, any engine behaviour the full flow exposed, every place you followed a sample over this brief, every choice you made where the brief was silent (with the reason), the benchmark table, and the last lines of the test output.
