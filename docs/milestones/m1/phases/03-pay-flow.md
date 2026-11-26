# Phase 3 brief: pay and the full flow

Draft, refine after the phase 2 review. The planner updates names and test expectations from the phase 2 code before dispatch, and saves the prompt it sends verbatim here.

---

You are implementing phase 3 of milestone M1 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m1`. Another engineer plans and reviews; you write the code.

## Goal

Finish the Air France-KLM adapter's D39 minimum with `Pay`: agency cash payment through an issuance OrderChange. Then prove search to ticket through `huginn.New` on three recorded flows, with no engine change, and measure how long AF-KLM shopping responses take to decode (D19).

## Read first

1. `docs/milestones/m1/plan.md`, and the phase 1 and 2 entries of `docs/milestones/m1/log.md`.
2. `docs/decisions.md`: D18, D31, D40, D42, D43, D44, D46, D62, D65.
3. `docs/architecture.md`: "Book and pay flow".
4. The code:
   - `adapters/afklm/`: everything phases 1 and 2 wrote. Reuse the call helper, error mapper, OrderView decoder and order mapper, state helpers and test transport.
   - `air/request.go` (`PayRequest`, `Payment`, `PaymentCash`), `air/errors.go` (`CheckExpectedTotal`), `air/money.go` (`Money.String`).
   - Root package `order.go`: `Pay` and `reconcile`. After a write that fails other than with an `*air.Error`, the engine reports `ambiguous_outcome` and retrieves the order (D18).
   - `internal/xmlbench/xmlbench_test.go`: how M0 reports p50 and p99 per iteration.
5. Samples in `testdata/private/afklm/portal/`: every `4_OrderChange(Issuance)RQ.xml` and `RS.xml` with cash (`One Way`, `Instant Payment`, `Differ Payment` as `5_…`, `BSP Cash`).

Do not change `air`, `adapter`, `store`, `internal/transport`, `internal/airport` or the root package. If the full flow shows one must change, stop and report why: that is an M1 finding the planner records.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. Standard library only: no new dependency, and do not run `go get` or `go mod tidy`.

## Security

- Do not open, print, copy or search for the real channel's credentials or certificates. Tests use made-up values.
- Never log a credential value, a passenger's personal data, a request body or a response body.

## Tasks

### 1. Descriptor

Add `pay: {methods: [cash], settlement: [bsp], ticket_stock: airline}`.

### 2. `Pay` (OrderChange issuance)

- Only `cash` is accepted. Any other kind returns `unsupported` before any HTTP call (the engine refuses it first; this is a second guard).
- Decode the order state. When it is unreadable, rebuild it with phase 2's retrieve logic first (D44), then continue.
- **Price guard (D46).** `air.CheckExpectedTotal(req.ExpectedTotal, state total)` before any HTTP call. Its `price_changed` error passes through. Mark it `shortcut: the guard uses the total stored at Book or the last Retrieve, upgrade to a retrieve before pay if AF-KLM reprices held orders`.
- Request (compare `4_OrderChange(Issuance)RQ.xml`), after `Party` (ORA = owner) and `PayloadAttributes`:

```xml
<Request>
  <DataLists>
    <ContactInfoList>
      <ContactInfo>
        <ContactInfoID>CTC0</ContactInfoID>
        <EmailAddress><EmailAddressText>{agency_email}</EmailAddressText></EmailAddress>
        <Phone><PhoneNumber>{agency_phone}</PhoneNumber></Phone>
      </ContactInfo>
    </ContactInfoList>
  </DataLists>
  <Order><OrderID>{order_id}</OrderID><OwnerCode>{owner}</OwnerCode></Order>
  <PaymentInfo>
    <Amount>{state total as a plain decimal, such as 256.88}</Amount>
    <ContactInfoRefID>CTC0</ContactInfoRefID>
    <OrderItemRefID>{AF-KLM order item ID}</OrderItemRefID>     <!-- every item in the state -->
    <PaymentInfoID>PMT1</PaymentInfoID>
    <PaymentMethod><Cash/></PaymentMethod>
    <TypeCode>NAV</TypeCode>
  </PaymentInfo>
</Request>
```

  `Amount` has no currency attribute; format it with the currency's decimals (`Money.String` without the code).
- Response: phase 2's OrderView decoder. If any root `PaymentInfo/PaymentStatusCode` is `FAILED`, return `&air.Error{Code: air.CodeSupplierRejected, Detail: "Air France-KLM refused the payment"}`. Otherwise return the order and a fresh state. An order in `SB` comes back `unknown` with no error: AF-KLM took the payment and failed to issue, and the agency must call AF-KLM support. Log one `slog.Warn` with the Connection ID and the supplier reference, nothing else.

### 3. Search to ticket through the engine

In the external test package, with `huginn.New`, the test transport and made-up credentials, run search, price, book on hold, pay with `cash` and retrieve for:

- **One Way** (NCE to AMS on 2024-02-25, two ADT, economy). Pay sends `Amount` `256.88` and item `eb0bc998-46ea-4f2a-a51a-f12e0b288991`. The final order is `issued` with tickets `0572304200264` and `0572304200265`.
- **Instant Payment** (CDG to FRA on 2024-03-16, one ADT and one CHD, economy). Pay sends `203.18` and both items.
- **Differ Payment** (AMS to VIE and back, one ADT and one CHD). Retrieve before pay (served `4_…`) is `on_hold`, retrieve after pay (served `6_…`) is `issued` with two tickets of three coupons.

For each: the Pay request's values equal the sample's except the contact values, which come from the settings; the final order is stored; and every flight item's fare components carry a fare basis and fare family, from the supplier or from the D31 copy. Where the issued order lacks a field the priced offer had (check the samples, for example conditions), assert that the field is filled and listed in `FromBooking`.

Find the sample's offer among the engine's offers as phase 2 does (same itinerary key and total).

### 4. Failure paths

- `ExpectedTotal` one cent off gives `price_changed` with `NewTotal` and no OrderChange request.
- A synthetic issuance response with `PaymentStatusCode` `FAILED` gives `supplier_rejected`.
- A synthetic issuance response with order `StatusCode` `SB` gives an `unknown` order and no error.
- The test transport fails the OrderChange with a transport error: the engine returns `ambiguous_outcome` together with the order it retrieved afterwards (serve an OrderRetrieve sample), which is stored.
- `Pay` with an unreadable state retrieves first, then pays.

### 5. Decoding benchmarks (D19)

`BenchmarkDecodeAirShopping` decodes and maps (no HTTP) three samples: One Way (0.5 MB), Open Jaw (1.9 MB) and Credit Card without surcharge (4.7 MB). Report `b.SetBytes`, and p50 and p99 per iteration as `internal/xmlbench` does. Skip when a sample is missing. Report the numbers; the planner writes `benchmarks.md`.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Mark known limits with `shortcut: <the limit>, <when to upgrade>` comments.

## Rules

- Edit only `adapters/afklm/`. Do not edit `docs/`, `go.mod`, `go.sum` or any other package. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass. Run the benchmark once with `-run '^$' -bench DecodeAirShopping -benchtime 20x`.
- If the samples contradict this brief, follow the samples and report the difference.

## Report

Reply with at most 400 words: the files you created or changed, any engine behaviour the full flow exposed, every place you followed a sample over this brief, every choice you made where the brief was silent (with the reason), the benchmark table, and the last lines of the test output.
