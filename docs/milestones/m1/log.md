# M1 log

One entry per phase: what was dispatched, what came back, what the review found and changed, and the commit. Newest last.

## Planning (2026-11-24)

The user scrapped the first M1 draft and asked for a fresh plan. Opus re-derived it from the code, the docs, the portal samples, the WSDLs and the JS integration. Outcomes:

- **Scope.** The Air France-KLM adapter reaches search, price, book on hold, pay with agency cash and retrieve (D39), on the portal samples, then once on the sandbox. Deferrals are in [plan.md](plan.md).
- **What the samples settled.**
  - OrderCreate never takes a payment, and issuance is always a separate OrderChange.
  - Responses come in three wrapper variants.
  - Fare components arrive in fragments.
  - Flight times have no UTC offset.
  - Shopping states tax totals only.
  - Some offers carry a mandatory priced seat.
  - OfferPrice may return upsell offers.
  - Only fare type `70J` appears.
- **Decisions.**
  - Kept D69 and D70 from the draft.
  - Replaced the draft's D71 (M1 scope, now in the plan) with the airport time zone table.
  - Added D72 (unitemised tax total).
  - Added four Open rows: instant Book on separate channels, mandatory service offer items, the booking reference, and an AF-KLM note on Book reconciliation.
- **Engine.** No change planned. Phase 3 proves search to ticket through `huginn.New`.
- **Waiting on the user.** Sandbox side effects, agency identity values, the client certificate in PEM, the airport data source, and instant Book. See "Open items" in the plan.

## Phase 1: foundation and search (2026-11-26)

- **Brief:** [phases/01-foundation-shop.md](phases/01-foundation-shop.md). Sonnet, one run.
- **Delivered:**
  - `internal/airport`: `Zone`, the embedded 20-airport seed table and `time/tzdata`.
  - `adapters/afklm`: descriptor (`shop` only), Connection settings, SOAP envelope and party block, the five-row service table, one call helper with fault and NDC error mapping, the `RawToken` walker rooted at the `IATA_` element, NDC-shaped structs with path handlers reusable for OfferPrice (`newNDCHandlers(offerPath)`), the offer mapper, the offer state blob, `Shop`, and a `Price` stub that returns `unsupported`.
  - Tests: descriptor and `adapter.Check`, request values against `1_AirShoppingRQ.xml`, the six sample offer counts, one known offer, the two-item Instant Payment offers, error mapping and search through `huginn.New`. About 2,200 lines with tests.
- **Agent choices accepted:**
  - **Engine search without a cabin.** With cabin `economy`, the engine drops the 17 one-way offers whose fare components are business (D58), which the brief did not foresee. The review put the cabin back and asserts 51 offers, so the engine test also covers the cabin mapping.
  - **Conditions source.** A component's conditions come from the first `FareRule` fragment that overlaps its segments and holds a `Penalty`, not the first overlapping fragment, because some `FareRule` fragments hold only a `Remark`.
  - **No-show.** Every no-show penalty in the samples has `TypeCode` `NoShow`, with `AppCode` `NOS`, `NOSHOW_CHANGE` or `NOSHOW_CANCELLATION`. The `NOSHOW` prefix rule from the brief stays as a fallback.
  - **Unknown price class** drops the offer as `bad_fare`.
  - **Unparseable expiry** leaves `ExpiresAt` zero. The engine then applies its default offer TTL (`search.go`).
  - **`Price` stub.** The engine never calls it, because the descriptor does not declare `price`. Phase 2 replaces it.
- **Review:**
  - Opus re-derived two offers from the raw XML: the brief's one-way offer, and open-jaw offer `bf283c10…0006` (KL, two passenger groups, one Business fare component across `S1` and `S2`). Totals, item prices, the empty-code tax lines (D72), segment order, local offsets, operating carriers and the state blob all match.
  - Shopping samples drop offers only for `mandatory_service`: 16 of 84 one-way, 4 of 20 Instant Payment, and 190 of 694 card without surcharge.
- **Review findings, fixed by Opus:**
  - **Free bags lost on every multi-journey offer.** An `Offer/BaggageAllowance` lists every journey it covers (all 168 open-jaw entries, all 48 Differ Payment entries, the multi-city and voucher samples). The decoder kept only the last `PaxJourneyRefID`, so most components got no inclusion. In the open-jaw example, the Business fare lost its two checked bags. The entry now keeps every journey. An inclusion covers the component's segments on the journeys the entry lists, so a component across two journeys gets one inclusion on both. The plan's mapping line now says so. Test: `TestBagsAcrossJourneys`.
  - **Redaction was untested.** The engine test now records the exchange through `WithRecorder` and checks that the password, user and party ID are masked.
  - **Walker edge cases were untested.** New tests cover a prefixed root, a response cut between tags and inside a tag, no root, an empty body, stray closing tags (no panic), and a SOAP fault with its `detail`.
  - `mapKeys` rewrote `maps.Keys` and was removed.
- **Checked, no change:**
  - Error mapping: 401 and 403 wrap `adapter.ErrAuth` before any fault parsing. A fault is `supplier_rejected` only on a 4xx, and keeps `faultcode` and `faultstring`. NDC codes 254 and 900 are plain errors, 293, 375 and 490 are `offer_expired`, and anything else is `supplier_rejected` with the supplier's code.
  - No error carries a credential or a body. `wsse:Password` is also masked by the `Password` redaction field.
  - All 20 seed airports resolve, and every airport in the samples is in the seed. `FRA` is `Europe/Berlin`, which is right.
  - Every `shortcut:` the plan lists for this phase is in the code.
- **Phase 2 brief:** no phase 1 name it relied on changed. Opus added the phase 1 helper names, the bag rule and the economy check for the engine test.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green, 234 tests and subtests in 10 packages.
- **Commit:** `feat(afklm): add foundation and shop` on `m1`.

## Phase 2: price, book, retrieve (2026-11-26)

- **Brief:** [phases/02-price-book-retrieve.md](phases/02-price-book-retrieve.md). Sonnet, one run.
- **Delivered:**
  - Descriptor: `price`, `book` (`hold: true`, `payment: separate`), `retrieve`, and `order: [penalties, no_show]` under `content.conditions`. `pay` stays undeclared, and a `Pay` stub returns `unsupported`.
  - `Price` (OfferPrice): phase 1's handlers on `/Response/PricedOffer` and a `newMapper` split out of `mapOffers`. It picks the state's offer out of the upsell list.
  - One OrderView decoder (`orderHandlers`: phase 1's `newNDCHandlers` on `/Response/Order`, plus contacts, passenger details, `TicketDocInfo` and the root `PaymentInfo`) and one order mapper (`mapOrder`), shared by `Book`, `Retrieve` and phase 3's `Pay`. Orders number segments with the same `journeysOf` as offers.
  - `Book` on hold (OrderCreate), `Retrieve` (OrderRetrieve) with the D44 rebuild, and the order state blob `orderState` (order ID, owner, passengers with their NDC IDs, AF-KLM order item IDs, order total).
  - Tests: Price request and response, upsell, Book request and response on three samples, refusals, Retrieve of held and issued orders, rebuild, `SB`, and search to a held order through `huginn.New`. About 1,400 lines with tests, after the review.
- **Agent choices accepted:**
  - **Weight unit.** A bag allowance may state its weight in KG and again in LBS. Phase 1 kept the last entry, LBS, so the one-way cabin bag lost its 12 kg. The decoder now prefers the KG entry. This changes phase 1's offer output, for the better.
  - **Order items with no fare.** The rule "no fare component drops the offer" moved from `fares` to `mapper.offer`. Shop and Price still drop such offers. An order item may have none, and the engine's D31 copy fills it.
  - **Engine test.** It rewrites `OfferExpirationDateTime` in the served bodies to an hour ahead, because the engine drops the samples' 2024 offers as expired. The child has age 8, because a CHD search needs an age.
  - **Strict order mapping.** An unparseable `PaymentTimeLimitDateTime` or coupon number fails the call, like an unknown airport (D71). An unparseable birth date is left empty. A Book whose response cannot be mapped gives `ambiguous_outcome`: the hold exists at AF-KLM, moves no money and lapses by itself.
  - **Rebuild** returns `ErrStateUnreadable` when the supplier reference is shorter than two characters, because the owner comes from its first two letters.
  - `BookingRef` is ignored (decisions.md, Open).
- **Review:**
  - Opus re-derived three orders from the raw XML. One Way: base 206.00 plus six itemised taxes of 50.88 gives 256.88, the order total. Differ Payment: nine taxes of 129.77 on bases 131.00 and 105.00 give 260.77 and 234.77, 495.54 in all. Instant Payment: 108.59 and 94.59 give 203.18. Time limits, statuses and ticket numbers match the tests.
  - The portal holds 55 OrderView samples. All decode and map, except 4 whose item price carries a card surcharge (card payment is outside M1). In the other 51, the items add up to the order total that Pay will send.
  - AF-KLM's statuses deck (`Statuses (order, payment, coupons).pptx`) confirms the order statuses `K`, `T` and `SB`, with no other at order level, and item `X` for a segment cancelled after a disruption. It also lists the payment statuses `SUCCESSFUL`, `FAILED` and `PENDING`, which phase 3 uses.
- **Review findings, fixed by Opus:**
  - **Conjunction tickets were merged.** A `TicketDocInfo` holds one `Ticket` per conjunction, which AF-KLM issues past four coupons (type `C` in the issuance response). The decoder kept one ticket per `TicketDocInfo`, so a conjunction became one document with the last ticket number and every coupon. Each `Ticket` is now its own document. Test: `TestOrderConjunctionAndCouponI`.
  - **Coupon `I` read as open everywhere.** Per the statuses deck, `I` means issued only in the OrderChange issuance response. In OrderRetrieve it means irregular operations: revalidated or exchanged by another airline. `mapOrder` now takes an `issuance` flag: `I` is open with it and unknown without. Book and Retrieve pass false; phase 3's Pay passes true.
  - **Book dropped services silently.** `BookRequest.Services` was ignored, so a caller asking for paid extras got a booking without them. Book now refuses services with `unsupported` before any HTTP call (`shortcut:`). The engine does not refuse them either when the descriptor has no `services` operation. That engine gap is left to M2, since the adapter guards M1.
  - **Card surcharge.** An order item whose price carries a `Surcharge` fails as `bad_price`, because `air.Price` has no surcharge. Marked `shortcut:` and added to the plan's known limits.
  - **Tests tightened.** Instant Payment's Book asserts its item totals and segments. `TestOrderSamples` maps every OrderView sample and checks that its items add up to the stored total. The engine test asserts that the D31 copy fills each fare's inclusions, which fails if orders number segments unlike offers.
- **Checked, no change:**
  - Book safety. The hold and services checks come before the state is read. Passenger refs must equal the offer's as a set. OrderCreate carries no payment. The transport never retries a write. `ExpectedTotal` is not checked on a hold, with a comment (D46).
  - Status mapping (D42): order `K` on hold, `T` issued, anything else (`SB` included) unknown; item `K` held, `T` issued, `X` cancelled.
  - The descriptor's `order: [penalties, no_show]` holds: OrderView items carry `FareRule/Penalty`. Orders carry no `BaggageAllowance`, so their inclusions always come from the D31 copy.
  - No error or log carries passenger data. Recordings mask credentials (the agency email and phone are settings values, so they are masked too), card fields and `IdentityDocID`. Passenger names, birth dates and contacts stay in recordings, which D65 keeps out of git.
  - `mapOrder` does not check the order total against the items' sum. Every sample reconciles, and a strict check could hide an order whose cancelled items stay out of the total.
  - Every `shortcut:` the plan lists for this phase is in the code.
- **Phase 3 brief:** made final from the code. It names the real symbols, the issuance samples (including BSP Cash for the request check), the exact amounts, items and ticket numbers, `PENDING` as `ambiguous_outcome`, coupon `I` through the `issuance` flag, and the D31 assertion on inclusions.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green, 261 tests and subtests in 10 packages.
- **Commit:** `feat(afklm): add price, book and retrieve` on `m1`.

## Phase 3: pay and the full flow

- **Brief:** [phases/03-pay-flow.md](phases/03-pay-flow.md).
- **Delivered:**
- **Engine changes M1 proved necessary:** none yet.
- **Benchmarks:**
- **Review findings:**
- **Checks:**
- **Commit:**

## Phase 4: sandbox run

- **Brief:** [phases/04-sandbox.md](phases/04-sandbox.md).
- **User go-ahead:**
- **Live runs:**
- **Sandbox differences from the samples:**
- **Redaction check:**
- **Checks:**
- **Commit:**

## Close-out

- **Docs synced:**
- **Decisions added in M1:** D69 to D72.
- **Known limits carried forward:**
- **Next:**
