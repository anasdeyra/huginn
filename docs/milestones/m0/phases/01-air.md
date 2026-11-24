# Phase 1 brief: the `air` contract

Dispatched to a Sonnet agent on 2026-11-24. This is the prompt it received, verbatim.

---

You are implementing phase 1 of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code.

## Goal

Create the Go module and the package `air`: the canonical air model and the `air.Client` interface. This package is the public contract that every later phase and the commercial product Odin build on, so names and shapes matter more than anything else here.

## Read first

1. `docs/milestones/m0/plan.md`: the milestone plan. Read "Choices fixed for M0".
2. `docs/architecture.md`: sections "The Go contract", "Requests", "Search events".
3. `docs/domain-model.md`: all of it.
4. `docs/http-api.md`: "Conventions" and "Errors".
5. `CONTEXT.md`: the glossary. Use its terms in names and comments.
6. `docs/decisions.md`: look up any decision number (Dnn) a doc cites. Most relevant: D18, D31 to D36, D42, D46, D47, D53 (service kinds, allowances), D58.

Where the docs give a type or field, use it. Where they are silent, pick the simplest name that fits the glossary, and list it in your report.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`.

## Tasks

1. `go.mod`: `module github.com/anasdeyra/huginn`, `go 1.26`. No dependencies in this phase: standard library only.
2. Package `air` in `air/`, split into files by topic (for example `money.go`, `offer.go`, `order.go`, `request.go`, `search.go`, `errors.go`, `client.go`, `date.go`).
   - **Client.** The `Client` interface exactly as in architecture.md, all 14 methods.
   - **Requests.** Every request type in architecture.md: `SearchRequest`, `Slice`, `PassengerSpec`, `CorporateCode`, `PriceRequest`, `SharedPriceRequest`, `BookRequest`, `PayRequest`, `Payment`, `Card`, `ServiceSelection`, `SeatMapRequest`, `ServicesRequest`, `AddServicesRequest`, `ItemSelection`, `CancelRequest`, `ReshopRequest`, `ReshopQuoteRequest`, `ReshopConfirmRequest`, `PassengerUpdateRequest`, `OrderRef`.
   - **Search events.** `SearchEvent`, `Merge`, `Coverage` as in architecture.md, including the `unsupported` coverage status and `FilteredLocally`. Event kinds and coverage statuses are typed string constants.
   - **Model.** Every type in domain-model.md: `Offer`, `OfferItem`, `FareComponent`, `Inclusion`, `Conditions`, `Journey`, `Segment`, `Service`, `Price`, `Passenger`, `Order`, `OrderItem`, `TravelDocument`, plus the supporting types `SeatMap`, `SegmentSeatMap`, `SeatRow`, `Seat`, `SharedPrice`, `CancelQuote`, and whatever small types they need (`Money`, `TaxLine`, `Flight` for the marketing flight, `Operator` for the operating carrier, `Penalty`, `RuleText`, `Allowance`, `Coupon`, contacts and identity documents). Guidance:
     - Refs are strings. An `Offer` holds its `Journeys`. Segments carry a `Ref`, and fare components, services and items point at segments and passengers by ref.
     - `Segment.Operating` is optional and may carry only a name. Never default it from `Marketing`.
     - `FareComponent` has `FareType` (`published`, `private`, `corporate`, `unknown`), the `CorporateCode` that unlocked it when corporate, `Net`, `Conditions`, `Inclusions`, and `FromBooking []string`: the names of fields filled from the copy made at Book (D31). Empty means every field came from the supplier.
     - A penalty is allowed, not allowed or unknown (a typed string, never a bool), with an optional fee (`*Money`, in the supplier's currency, D32) and when it applies (before departure, after departure, any time). `Conditions.Change`, `Cancel` and `NoShow` are lists, one penalty per timing the supplier states. Rule text is kept verbatim by category.
     - An `Allowance` has optional pieces and optional kilograms (D53), plus the supplier's text.
     - Service kinds are the closed vocabulary in adapters.md (`checked_bag` ... `other`). A service of kind `other` keeps its supplier name.
     - Order item kinds `flight`, `service`, `fee`. Item statuses `held`, `issued`, `voided`, `refunded`, `cancelled`, `unknown`. Order statuses `on_hold`, `issued`, `voided`, `refunded`, `cancelled`, `closed`, `unknown`.
     - `Offer` and `Order` carry `DescriptorHash` (D56). `Offer` has `ExpiresAt` and `PriceGuarantee` (`time.Time`, zero when none).
     - `Offer.Public()` is a method, derived from fare types (D36), never a stored field.
   - **Money (D32).** `Money{Amount int64, Currency string}` in minor units. An ISO 4217 table of every active currency code and its decimal places (0 for JPY or KRW, 3 for KWD, BHD, TND and the others, 2 by default, 4 for CLF). Functions: add and subtract that fail on a currency mismatch, `ParseMoney(decimal string, currency string) (Money, error)` for adapters that rejects an unknown currency and more decimals than the currency allows, and a `String` such as `123.45 EUR`. No floats anywhere.
   - **Price.** `Validate()` checks one currency for base, taxes and total, and that base plus taxes equals total. `FiledBase` is informational and never summed.
   - **Date.** A civil date type, JSON `YYYY-MM-DD`.
   - **Card.** Opaque string fields (number, expiry, holder name, CVV and the holder fields in D62). `String`, `GoString`, `LogValue` (`log/slog`) and `MarshalJSON` all redact every value. JSON decoding stays normal.
   - **Errors.** `*air.Error` with a `Code` (typed string constants for the 12 codes in http-api.md "Errors"), `Detail`, `NewTotal *Money` for `price_changed`, and the supplier's code and text for `supplier_rejected`. It works with `errors.As`. No HTTP status mapping yet.
   - **Rules.**
     - `ItineraryKey(segments []Segment) string` (D47). Per segment, in order: marketing carrier, flight number without leading zeros, origin, local departure date. Codeshares sold under different flight numbers give different keys.
     - `DeriveOrderStatus(items []OrderItem) OrderStatus` (D42), first match wins, as in domain-model.md "Order lifecycle".
     - `CheckExpectedTotal(expected *Money, actual Money) error` (D46): nil when `expected` is nil or equal, otherwise `price_changed` with `NewTotal` set. A currency difference also counts as a change.
     - `Validate()` on `SearchRequest`, `BookRequest` and `PayRequest`, returning `invalid_request` errors: for example no slices, a CHD or INF passenger without an age, duplicate passenger refs, `BookRequest` without `Payment` unless `Hold`.
   - **JSON.** snake_case tags on every field, `omitempty` where a zero value means absent. These encodings are stored (D66) and served over HTTP later, so be consistent.
3. **Tests** (`air/*_test.go`, table-driven, standard library only): money (add mismatch, parse excess decimals for JPY, EUR, KWD and TND, unknown currency), `Price.Validate`, `ItineraryKey` (leading zeros, codeshares), `DeriveOrderStatus` (each rule and the mixed case), `Public`, card redaction (`%v`, `%+v`, `%#v`, slog, JSON), `CheckExpectedTotal`, request validation, and a JSON round trip of an offer and an order.

## Style

- Standard library only. No getters, setters, builders or constructors unless validation needs one.
- A doc comment on every exported identifier. Cite the decision number where one applies, for example `// Public reports ... (D36).` Comment only the why the code cannot show.
- Keep it lean: no code for deferred features beyond the types the contract already names.

## Rules

- Do not edit anything under `docs/`, and do not commit. Report instead.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.

## Report

Reply with at most 300 words: the files you created, every name or shape you chose where the docs were silent or contradicted each other (with the reason), anything you could not do, and the last lines of the test output.
