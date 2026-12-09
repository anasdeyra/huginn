# M1 First flow: plan

Status: done on 2026-11-26, on branch `m1`, ready to merge. Planned on 2026-11-24. All four phases are committed. Outcomes and differences from this plan are in [log.md](log.md).

## Goal

Prove the adapter contract on a real channel. The Air France-KLM NDC adapter reaches search, price, book, pay and retrieve, the D39 minimum, first on the portal's recorded samples and then on the AF-KLM sandbox. M0's engine stays as it is. A change to the engine is made only when M1 proves it is needed, and each one is recorded in [log.md](log.md).

M1 stops there. Servicing, corporate codes and card payment are later work (see "Out of scope").

## The channel

Facts read from the portal samples in `testdata/private/afklm/portal/` (D65), the WSDLs and the user's earlier JS integration. The phase briefs give element paths.

- **Protocol.** SOAP 1.1 over HTTPS with mutual TLS. One POST per operation to one path per service, with a quoted `SOAPAction` header. Payloads are IATA NDC 18.2. The sandbox host is `mtls-api-xte.afklm.com:1443`.
- **Header.** A WS-Security `UsernameToken` with a plain-text password, an AF-KLM `trackingMessageHeader` (user, party ID, consumer time) and a WS-Addressing `MessageID`.
- **Party.** Every request names the agency: `Participant` (an enabled system or an aggregator), `Recipient/ORA` (AF or KL) and `Sender/TravelAgency` (IATA number, pseudo city, name, and at OrderCreate the agency contact).
- **Operations.** AirShopping, OfferPrice, OrderCreate, OrderChange and OrderRetrieve. OrderCreate never takes a payment. Every order is created held (status `K`), and payment is always a separate OrderChange that issues the tickets (status `T`). That holds for the instant and the deferred payment samples alike.
- **IDs.** AirShopping has no shopping response ID. OfferPrice returns the same offer and offer item IDs as the search. OrderCreate sends `ShoppingResponseRefID` as `NOT_USED`.
- **Times.** Flight times are local, with no UTC offset. Expiry and time limits are UTC.
- **Response wrappers vary.** Some samples have the full SOAP envelope, some start at `<S:Body>` with no envelope tag, and some start at the `IATA_*RS` element. The samples also list sibling elements in alphabetical order, so a decoder must not depend on element order.
- **Fare components come in fragments.** A `FareDetail` holds one `FareComponent` with only `FareTypeCode`, one per fare component with `PriceClassRefID` and its segments, and one per segment with its `FareRule` penalties.
- **Fare type.** Every sample is `70J` (published). The JS integration reads `758` as private and `70G` or `70M` as corporate, but no sample proves those.
- **Upsell.** OfferPrice may return several `PricedOffer` elements: the requested offer plus other fare families.
- **Statuses.** Order and item: `K` reserved, `T` issued, `SB` support (payment taken, issuance failed, no error returned). Item `X` cancelled. Coupons: `I` issued (OrderChange only), `O` open, and the standard coupon codes.
- **Timeouts.** AF-KLM's own gateway timeouts are 20 s for AirShopping, OfferPrice and OrderRetrieve, 35 s for OrderCreate and 30 s for OrderChange. Average AirShopping latency is 0.53 s (p95 1.64 s).

## In scope

| Piece | What M1 builds |
|---|---|
| `internal/airport` | Airport to IANA time zone table (D71), seeded with the airports of the samples, then the full `mwgg/Airports` table in phase 4 |
| `adapters/afklm` | The adapter `afklm-ndc`: descriptor, Connection settings, SOAP envelope and header, the call helper with fault and error mapping, response walker, offer and order decoding, state blobs, redaction list. Operations: `Shop`, `Price`, `Book` (hold only), `Pay` (agency cash), `Retrieve` |
| Fixture replay | Tests per operation against the portal samples, plus search to ticket through `huginn.New`. They skip when the samples are missing (D65) |
| Benchmarks | Decoding time of AF-KLM shopping responses, recorded in `benchmarks.md` (D19) |
| Sandbox run | One live run from search to ticket, recorded into `testdata/private/afklm/sandbox/`, then replayed in tests |

## Out of scope

| Deferred | Until |
|---|---|
| Instant Book (Book without `Hold`). The adapter refuses it with `unsupported`. Callers book on hold, then pay (decisions.md, Open) | M2 |
| Offers with a mandatory priced service item, such as an Economy Comfort seat. They are dropped from search (decisions.md, Open) | M2, with services |
| Upsell offers returned by OfferPrice | M2, with services and bundles |
| Corporate codes (D37). The engine still answers `corporate_unsupported` | When a customer needs one |
| Card, voucher and instalment payment, 3-D Secure | When card payments land |
| Private and corporate fare types. Only `70J` maps to `published`; anything else is `unknown` | When a recorded response proves the codes (D59) |
| Infants (`INF`): they must be linked to an adult at OrderCreate | M2 |
| Servicing: seats, ancillaries, reshop, cancel, passenger update, order history | M2 |
| The booking reference (PNR) beside the NDC order ID (decisions.md, Open) | When `air` gains a field |
| Search cache, shared price tier, dedupe, breakers | M3 |
| HTTP server, config file, conformance suite | M5 |

## Choices fixed for M1

### Decisions

- **Kept from the scrapped draft:** D69 (request structs, no XSD code generation) and D70 (mutual TLS through the `Transport` hook, PEM only). Both were re-checked against the code and the samples.
- **Replaced:** the draft's D71 recorded M1's scope. Scope is a plan matter, so it now lives in this file, and D71 holds the airport time zone table.
- **New:** D72, an unitemised tax total is one `TaxLine` with an empty code.
- **Open rows added** to decisions.md: instant Book on `separate` channels, mandatory service offer items, the booking reference, and an AF-KLM note on Book reconciliation.
- **Engine.** No engine change is planned. Phase 3 runs search to ticket through `huginn.New` to prove it.

### Implementation choices

- **Package and name.** `adapters/afklm`, adapter name `afklm-ndc`, constructor `afklm.New()`. No options.
- **Connection settings** come from `CredentialProvider`, as the adapter's own fields. Required: `endpoint` (base URL), `user`, `password`, `party_id`, `iata_number`, `pseudo_city`, `agency_name`, `agency_email`, `agency_phone`. Optional: `aggregator_id` and `aggregator_name`, which replace the enabled system in `Participant`. Non-secret settings ride in the same map because `ConnectionRef` carries no settings (D67). The transport masks every value of this map in recordings.
- **Service table.** Path, SOAPAction and body namespace per operation live in one table in code. The paths use the current AF-KLM form, such as `/W001448/V02` for AirShopping. Phase 4 confirms them.
- **Requests** are minimal `encoding/xml` structs (D69). **Responses** are decoded by a `RawToken` walker (D68) whose paths start at the `IATA_*RS` element, so every wrapper variant decodes the same. Decoding fills NDC-shaped structs first, then a separate step maps them to `air`.
- **References.** NDC passenger IDs are `PAX1`, `PAX2`… by search position, mapped to the engine's passenger refs in the state blob. Segment refs are `S1`, `S2`… by position: journeys in `OriginDestList` order, segments in journey order. Offers and orders number segments the same way, so the fare copy (D31) matches. An order item's ID is `I` plus 12 hex characters of the SHA-256 of AF-KLM's order item ID: stable across Retrieve and rebuildable (D44).
- **State blobs** (`adapter.EncodeState`, version 1, JSON). Offer: offer ID, owner code, offer items with their NDC passenger IDs, passengers (ref and type code). Order: order ID, owner code, passengers (ref, type code, NDC ID), AF-KLM order item IDs, order total.
- **Mapping.** Fare components are built from the `PriceClassRefID` fragments. Fare basis comes from the fragment, else from the price class. Fare family code and name are both the price class name, because AF-KLM states no code. Cabin comes from the price class cabin name. Booking class is the segments' `RBDCode` when all of them agree. Penalties: `NAV` is not allowed, a stated amount is allowed with that fee, anything else is allowed with no fee stated. Checked and carry-on bags with at least one piece become inclusions. One bag entry may list several journeys, so an inclusion covers the component's segments on the journeys the entry lists. Conditions come from the first `FareRule` fragment that overlaps the component's segments and holds a `Penalty`. Taxes follow D72.
- **Errors.** HTTP 401 or 403 is `adapter.ErrAuth`. A SOAP fault with a 4xx status is `supplier_rejected`. A SOAP fault with a 5xx status, and NDC errors 254 and 900 (provider timeouts), are plain errors, so a read gives `supplier_unavailable` and a write gives `ambiguous_outcome` (D18). NDC errors 293, 375 and 490 (offer gone) give `offer_expired`. Any other NDC error is `supplier_rejected` with the supplier's code and text. A missing Connection setting is `supplier_unavailable`, so a write that never reached AF-KLM does not read as `ambiguous_outcome`.
- **Status mapping.** Order `K` on hold and `T` issued. Item `K` held, `T` issued and `X` cancelled. Anything else, `SB` included, is unknown (D42). Coupon `I` is open only in the issuance response; elsewhere it means irregular operations and is unknown. AF-KLM states a `PaymentStatusCode` per order, item and ticket. Pay returns `supplier_rejected` only when statuses are `FAILED` and none is `SUCCESSFUL`. `PENDING`, `FAILED` beside `SUCCESSFUL`, and an order still `K` after issuance give `ambiguous_outcome`, so the engine retrieves the order (D18).
- **Price guard (D46).** Pay compares `ExpectedTotal` with the order total stored at Book or the last Retrieve, before the OrderChange is sent. A hold Book moves no money, so it does not check. When Pay must rebuild an unreadable state, it compares with the retrieved total and refuses an order that AF-KLM no longer holds.
- **Descriptor** after phase 3: `shop` (trip types one way, return, multi-city; passenger types ADT, CHD, YTH, YCD), `price`, `book` (`hold: true`, `payment: separate`), `pay` (`methods: [cash]`, `settlement: [bsp]`, `ticket_stock: airline`, `when: [held]`), `retrieve`. Content: fare families, fare types `[published]`, conditions, `penalty_amounts: stated`. Limits: stateless, `timeout_ms` read 25000 and write 45000, just above AF-KLM's own gateway timeouts so the supplier answers before Huginn gives up.
- **Recipient.** Shop sends one request per airline, `AF` and `KL`, at the same time, and fails only when no airline gave an offer (D73). The plan first sent both ORAs in one request, as the JS integration does, but the sandbox rejects that. Price, Book, Pay and Retrieve send the offer's or order's owner.
- **Fixtures.** Tests read `testdata/private/afklm/portal/` and skip when a file is missing. A test transport serves the sample response for each `SOAPAction` and keeps the requests for assertions.
- **Secrets.** Tests use made-up credential values. The live test reads real ones from environment variables and never prints them.

### Known limits

Each one is marked in code with a `shortcut:` comment.

- Book without `Hold` is refused, and so is Book with services.
- Offers with a mandatory service item are dropped. Upsell offers from OfferPrice are ignored.
- Fare type codes other than `70J` give `unknown`.
- A search that loses one airline reads `ok`, because `air.Coverage` has no per-airline status (D73).
- NDC error codes map the same for every operation.
- Pay's price guard uses the stored order total, not a fresh retrieve.
- An order item whose price carries a card surcharge fails the call, because `air.Price` has no surcharge.
- A rebuilt order state (D44) maps NDC passengers to refs by name and type code, and takes the owner code from the order ID's first two letters.

## Phases

One Sonnet agent per phase, in order. Each phase ends green and is committed before the next starts.

| # | Phase | Delivers | Depends on |
|---|---|---|---|
| 1 | [Foundation and search](phases/01-foundation-shop.md) | `internal/airport`; `adapters/afklm` with descriptor, settings, SOAP call, walker, offer decoding, AirShopping and `Shop` | M0 |
| 2 | [Price, book, retrieve](phases/02-price-book-retrieve.md) | OfferPrice and `Price`; OrderCreate and `Book` on hold; the OrderView decoder; OrderRetrieve and `Retrieve`; state rebuild | 1 |
| 3 | [Pay and the full flow](phases/03-pay-flow.md) | OrderChange issuance and `Pay` with the price guard; search to ticket through `huginn.New`; decoding benchmarks | 2 |
| 4 | [Sandbox run](phases/04-sandbox.md) | mTLS through the `Transport` hook, one live run recorded, its replay test, fixes to paths and headers | 3, and the user's go-ahead |

Why this split:

- **Phase 1 carries the risk.** The walker, the fragment rules and the time zones decide every later decode. Reviewing them before any order code exists keeps a wrong pattern from spreading into three operations.
- **Phase 2 reuses phase 1** (OfferPrice is an offer decode) and adds the OrderView decoder that Pay also needs. Nothing in it moves money.
- **Phase 3 isolates the call that moves money.** Issuance, the price guard and the SB status get their own review, together with the end-to-end proof through the engine.
- **Phase 4 is the only one with side effects** on a real system. It is gated on the user and needs real credentials, so it is separate from the fixture work, which any clone can run.

### Exit checks per phase

1. **Foundation and search.** `adapter.Check` accepts the adapter and its descriptor loads. An AirShopping request carries the header, the party block, the `SOAPAction` and the search criteria of the one-way sample. Every AirShopping sample decodes: each kept offer reconciles (each item's base plus taxes equals its total, and the items add up to the offer total), carries times with the airport's offset, fare basis, fare family and fare type `published`, and a decodable state blob. Offers with a mandatory service item are dropped. Fault and error mapping follows the rules above. A search through `huginn.New` streams offers then `done` with status `ok`.
2. **Price, book, retrieve.** Price sends the sample's OfferPrice request, picks the requested offer out of the upsell sample, and returns itemised taxes, booking classes and penalties. A hold Book sends the sample's OrderCreate request (passengers, contacts, agency contact) and returns an `on_hold` order with its time limit, items and passengers. Book without `Hold` is refused before any HTTP call. Retrieve decodes held and issued orders, tickets and coupons included, and rebuilds an unreadable state. Search, price, book and retrieve run through `huginn.New`.
3. **Pay and the full flow.** Pay sends the sample's OrderChange request (amount, order items, cash) and returns an issued order with tickets. A price guard mismatch gives `price_changed` with no HTTP call. A failed payment status gives `supplier_rejected`. `SB` gives an `unknown` order. Search to ticket runs through `huginn.New` on the one-way, instant and deferred samples, with fare fields filled per D31. A Pay that fails in transport gives `ambiguous_outcome` with the retrieved order. Decoding benchmarks report p50 and p99.
4. **Sandbox.** One run goes search, price, book, pay and retrieve on the sandbox through `huginn.New`, recorded and redacted. The recording replays in a test. The log lists where the sandbox differs from the samples.

Every phase: `gofmt -l .` prints nothing, `go vet ./...` is clean, `go test -race ./...` is green, and no dependency is added.

## Process

- **Roles.** Opus plans, writes the briefs, reviews and keeps the docs. Sonnet writes the code and its godoc. Agents never edit `docs/`. They report any deviation, and Opus decides and records it.
- **Briefs.** Phases 1 to 3 are final. Phase 4 is a draft, refined after the phase 3 review and saved verbatim before dispatch.
- **Review.** After each phase Opus runs the checks, reads the diff, fixes small findings itself or sends a follow-up, records the outcome in [log.md](log.md) and commits the phase on `m1`. One commit per phase.
- **Decisions.** A choice that is hard to reverse, surprising and a real trade-off goes into decisions.md. Anything smaller goes into this plan or the log.

## Open items

All answered on 2026-11-26: the user allowed at most five live runs (1), gave the sandbox agency values with a made-up agency email and phone (2), converted the certificate to PEM (3), approved `mwgg/Airports` (4) and accepted that M1 refuses instant Book (5).

For the user:

1. **Sandbox side effects (before phase 4).** A live run creates a sandbox order and issues a sandbox ticket with BSP cash. M1 has no cancel. Recommended: allow one run per change to the adapter, on AF-operated flights at least 30 days out, and leave the sandbox orders as they are, unless AF-KLM asks for cleanup.
2. **Agency identity and contact for the sandbox.** The adapter needs the IATA number, pseudo city, agency name, party ID (or aggregator ID and name), agency email and phone. Recommended: take them from the existing sandbox environment, exported under the `AFKLM_*` names that the phase 4 brief lists.
3. **Client certificate.** D70 needs the sandbox `.pfx` converted to PEM outside the repo. Recommended: the user converts it once with `openssl` and exports the two PEM file paths. No agent reads the passphrase.
4. **Airport time zone data (D71).** Recommended: approve one permissively licensed source, such as the MIT-licensed `mwgg/Airports` dataset, and a one-time download that turns it into the embedded table with attribution. Until then, an offer at an airport outside the seed is dropped.
5. **Instant Book.** Recommended: accept that M1 refuses it, and decide in M2 whether the engine runs an instant Book as hold then pay (decisions.md, Open).

For later phases (settled in phase 4):

- The service paths are right. The two-ORA search is rejected, so Shop sends one request per airline (D73).
- D19 holds for AF-KLM: the live 136 KB search decodes in 2.9 ms of its 1.8 s ([benchmarks.md](benchmarks.md)).

## Done when

- All phases are committed on `m1` with green checks.
- One sandbox run from search to ticket is recorded and replays in a test, and the log lists where the sandbox differed from the samples.
- Decoding benchmarks are in `benchmarks.md`, and D19 is confirmed or revised for this channel.
- adapters.md has the `afklm` descriptor and its servicing gaps, domain-model.md's invariants cite D71 and D72, and the README status line says M1 is done.
