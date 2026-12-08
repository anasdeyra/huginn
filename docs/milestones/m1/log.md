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

## Phase 3: pay and the full flow (2026-11-26)

- **Brief:** [phases/03-pay-flow.md](phases/03-pay-flow.md). Sonnet, one run.
- **Delivered:**
  - Descriptor: `pay` (`methods: [cash]`, `settlement: [bsp]`, `ticket_stock: airline`, `when: [held]`). The `Pay` stub and its test are gone.
  - `Pay` in `pay.go`: the cash-only guard, settings, the order state (rebuilt through `Retrieve` when unreadable, D44), the price guard (D46), then one OrderChange with the stored total and AF-KLM order item IDs, decoded with the shared OrderView decoder and mapped with `mapOrder(doc, refs, true)`. An `SB` order comes back `unknown` with one warning log.
  - Tests: the issuance request and result on One Way, Instant Payment, Differ Payment and BSP Cash; refusals and payment statuses; `SB`; the unreadable state; search to ticket through `huginn.New` on three flows; a Pay that fails in transport through the engine. `BenchmarkDecodeAirShopping` on three samples.
- **Engine changes M1 proved necessary:** none. Search, price, hold, pay and retrieve run through `huginn.New` with no engine change.
- **Benchmarks:** [benchmarks.md](benchmarks.md). Decoding and mapping run at about 62 MB/s: 8 ms p50 for the 520 KB one-way response, 30 ms for 1.9 MB, 72 ms for 4.7 MB. The one-way response is inside 5% of AF-KLM's 0.53 s average AirShopping latency, and the two large ones are not. D68 stands. D19 is settled for AF-KLM at close-out, with phase 4's live latency per response size.
- **Review:**
  - Opus re-derived the four issuance exchanges from the raw XML. Amounts 256.88, 203.18, 495.54 and 87.87 equal each OrderCreate total and its item sum. Order item IDs, owners and ticket numbers match the brief. Coupons per ticket: one on One Way, Instant Payment and BSP Cash, three on Differ Payment, all `I` in the issuance response.
  - `PaymentStatusCode` sits only in the root `PaymentInfo` of all 34 OrderView samples that carry one, which is where the decoder reads it. One Way's issuance response has three, for the payment, the order and the item. AF-KLM's statuses deck says a status is given per order, item and ticket, `PENDING` means started or unknown, and `SB` returns no error.
  - Mutation check: ten single-line breaks of `Pay` each fail a test. They cover the amount off by one cent, a dropped item, no price guard, no cash guard, the issuance flag off, no `FAILED` check, `FAILED` winning over `PENDING`, a held order reported paid, no stale-status check, and a failed pre-pay retrieve reported as ambiguous.
- **Review findings, fixed by Opus:**
  - **A partial or unclear payment read as a clean refusal.** `FAILED` was checked before `PENDING`, and any `FAILED` gave `supplier_rejected`, which tells a caller it may pay again. Since statuses come per order, item and ticket, `PENDING` anywhere, or `FAILED` beside `SUCCESSFUL`, now gives `ambiguous_outcome`, so the engine retrieves the order (D18). Only statuses that are all `FAILED` give `supplier_rejected`.
  - **A held order was reported paid.** An issuance response whose order was still `K`, with no failed status, returned the held order with no error. It now gives `ambiguous_outcome`.
  - **A stale stored status could send a payment.** When Pay rebuilds an unreadable state, the retrieved order may already be issued. Pay now refuses an order AF-KLM no longer holds (anything but `on_hold` or `unknown`) with `unsupported`, as the engine refuses an issued order, and sends nothing.
  - **Errors before any request read as ambiguous on writes.** A missing Connection setting, and a second state decode failing after the rebuild, were plain errors, which the engine reports as `ambiguous_outcome` on a write. `parseSettings` now returns `supplier_unavailable`, the code reads already gave, and the rebuild path maps both failures the same way. This also fixes Book.
  - **Tests could miss regressions.** The `<Cash>` element was unchecked, because the request comparison reads text only. Instant Payment and BSP Cash did not check their coupon count. Nothing asserted that a write is attempted once, that an idempotent replay sends nothing, or that recordings of Pay mask the agency email and phone. Each is now asserted, the last two through the engine.
  - Book and Pay build the agency contact with one helper, `agencyContact`.
- **Checked, no change:**
  - Order of Pay: nothing is sent before the cash guard, the settings, the state and the price guard pass. The only call before the OrderChange is the D44 retrieve of an unreadable state.
  - `Cash struct{}` marshals to `<Cash></Cash>`, the same XML as the sample's `<Cash/>`.
  - Hold expiry: Pay does not check `PaymentTimeLimit`, per D43. AF-KLM's error table answers a cancelled order with NDC error 129 and a support-status order with 376, on OrderChange too. Both map to `supplier_rejected`, so nothing reads as ambiguous.
  - The engine reconciles both a transport failure and an adapter `ambiguous_outcome`, and a replay with the same key returns the stored order and error with no call (D40).
  - No error or log carries a credential or passenger data. The `SB` warning logs only the Connection ID and the NDC order ID.
  - The benchmark builds its passenger specs once outside the timer, silences and restores `slog`, and reports p50 and p99 the way `internal/xmlbench` does.
  - Every `shortcut:` the plan lists for this phase is in the code.
- **Follow-ups:**
  - NDC errors 293 and 375 map to `offer_expired` for every operation (phase 1). AF-KLM's error table also uses them on OrderChange and OrderRetrieve, where 375 means the agency does not own the order. The code is wrong there but never ambiguous. Map NDC errors per operation in M2, with servicing.
  - D19 for AF-KLM waits on phase 4's live latency.
- **Phase 4 brief:** refined from the code. It names the real hooks (`huginn.WithTransport`, `huginn.WithRecorder`, `transport.NewDirRecorder`, `transport.NewReplay`), the credential keys, a hard cap of five live runs counted by run directory, a fresh recording directory per run, `unexpired` for the replay, an internal test for the service paths, and per-exchange size and duration logs for D19.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green, 280 tests and subtests in 10 packages, none skipped in `adapters/afklm`.
- **Commit:** `feat(afklm): add pay and full flow` on `m1`.

## Phase 4: sandbox run (2026-11-26)

- **Brief:** [phases/04-sandbox.md](phases/04-sandbox.md). Sonnet, one run.
- **User decisions:**
  - **Side effects.** Each live run may create one sandbox order and issue one ticket with BSP cash, at most five runs, and nothing cancels them in M1.
  - **Agency identity.** Real sandbox agency values from the user's environment, with a made-up agency email and phone. None of them is in the repo.
  - **Certificate.** The user converted the sandbox certificate to PEM outside the repo. No agent read it or its passphrase.
  - **Airport table.** The user approved the MIT-licensed `mwgg/Airports` dataset (D71).
  - **Instant Book.** Accepted as refused in M1. M2 decides (decisions.md, Open).
- **Delivered:**
  - `live_test.go`: `TestLiveSandbox` with mutual TLS through `huginn.WithTransport` (D70), the five-run cap counted by run directory, a fresh `run-<UTC time>` recording directory, a log of each exchange's operation, size and duration, one 3-minute context, and a redaction check over every recorded file. `TestSandboxReplay` replays the newest run that reached Pay through `huginn.New`, in the normal suite.
  - `paths_internal_test.go`: `TestServicePaths` compares the service table with `AFKLM_PATH_*` values and names only the operation.
  - One search request per airline. The `shortcut:` marks on the service paths and the two-ORA search are gone.
  - `internal/airport`: the full table, 7,917 airports from `mwgg/Airports`, with its licence beside it and an attribution header that the loader skips.
- **Live runs:** 2 of the 5 allowed, both on 2026-11-26. Three remain.
  - Run 1: AirShopping with ORAs AF and KL in one request got HTTP 400, SOAP fault `soap:Client` "Content validation error". No order.
  - Run 2: search, price, hold, cash pay and retrieve passed through `huginn.New`. AF returned 44 offers and none was dropped. KL refused the agency with NDC error 72G. One order was issued with one ticket, and its coupon is open.
- **Sandbox differences from the samples:**
  - **Two ORAs in one AirShopping are rejected.** Shop now sends one request per airline (D73).
  - **KL refuses this sandbox agency.** NDC error 72G, "Invalid point of sale option": the agency has no KL point of sale. AF's offers still arrive (D73).
  - **Chunked responses.** Every 200 came as HTTP/1.1 with `Transfer-Encoding: chunked`, even with HTTP/2 allowed. This exposed the recorder defect below.
  - **Prefixed body elements.** The body sits in a full `S:` envelope with `ns2:`, `ns3:` or `ns5:` prefixes. The walker matches local names, so decoding was unaffected. The replay helper `unexpired` was not (below).
  - **Contacts come back in another form.** OrderRetrieve upper-cases the passenger email and returns the agency phone without its `+`.
  - **Error text is repeated.** The 72G error states the same text as `DescText` and `StatusText`.
  - **No operating flight number in OrderCreate and OrderChange responses.** OrderRetrieve has it. The adapter maps what each response says.
  - **The hold lapses at the next midnight UTC**, about 16 hours after Book.
  - **No change needed** for the service paths (all five operations answered), header and element order, NDC version 18.2, and fare type `70J`, the only code seen.
- **Review:**
  - Opus re-derived run 2 from the raw XML. The cheapest AF offer is 71.30 EUR: base 28.00 plus one empty-code tax line of 43.30 (D72). OfferPrice itemises it as YR 3.00, FR 5.21, FR 13.15, O4 7.40 and QX 14.54, which add up to 43.30, with booking class `G`, the Basic fare family and `70J` published. CDG 06:55 and AMS 08:20 are local times placed at +01:00 for January. Offer expiry is UTC, 30 minutes after the search.
  - Orders: Book is order `K` (on hold) with item `K` (held) and the stated UTC time limit. Pay is order `T` (issued) with three `SUCCESSFUL` payment statuses and coupon `I` read as open in the issuance response. Retrieve is order `T` with coupon `O` (open) and one 13-digit ticket.
  - **Latency per operation in run 2:** AF search 1.8 s for 136 KB, price 1.7 s for 17 KB, book 8 s for 28 KB, pay 8.8 s for 12 KB, retrieve 4 s for 12 KB. All are well inside AF-KLM's gateway timeouts and the descriptor's limits.
  - **D19.** The live 136 KB search decodes and maps in 2.9 ms p50 (5.4 ms p99), 0.2% of its 1.8 s. D19 holds for that measured search; larger responses are not shown, since their live latency is not measured. D68 stands for now. See [benchmarks.md](benchmarks.md).
- **Review findings, fixed by Opus:**
  - **Recordings did not replay (engine fix).** The M0 recorder masked a response after `httputil.DumpResponse` had framed it. Masking shortens the body, so every masked response kept a wrong chunk size or `Content-Length`, chunked or not. The executor worked around it in the test. The recorder now masks the body first, then frames it with the `Content-Length` of the masked body and drops chunking. Test: `TestMaskedRecordingReplays`, which failed before the fix. This is the only engine change M1 needed.
  - **The workaround stays for run 2 only.** Run 2 was recorded before the fix, and removing `unchunked` would mean editing the private recording or spending a live run. It is now marked `shortcut:` and is a no-op on newer recordings.
  - **`TestSandboxReplay` would have failed from 08:51 UTC on the day of the run.** `unexpired` matched only an unprefixed `<OfferExpirationDateTime>`, so it left the sandbox's `ns3:` expiry alone, and the engine would drop every offer once the recorded 30 minutes passed. The pattern now allows a prefix.
  - **One airline's failure hid the other, and a lasting refusal failed every search.** Shop ran AF then KL and returned at the first error, so an AF error meant KL was never asked. KL's 72G turned every search's coverage `failed` while AF offers streamed. Shop now sends both requests at the same time, and fails only when no airline gave an offer. An airline that fails beside one that gave offers is logged (D73, `shortcut:` for the missing per-airline coverage). Sequential calls also added the two latencies, and two 20 s gateway timeouts exceed the 25 s read limit. Tests: `TestShopOneAirlineRefused`, and `TestShopRequest` no longer depends on request order.
  - **The agency phone was recorded unmasked, and the check missed it.** OrderRetrieve returns the agency phone without its `+`, which the exact-value credential mask does not match. The value was made up for the sandbox, so no real data was exposed. The adapter's redaction now masks every `EmailAddressText` and `PhoneNumber`, which also keeps passenger contacts out of recordings. The live check also looks for each value in upper and lower case and for the phone's digits alone.
  - **The airport table cost 41 ms and 30 MB on first use.** Each of the 7,917 rows loaded its own copy of its zone. Rows now share one location per zone (380 zones): 6 ms and 2 MB. Test: `TestZoneShared`.
  - **Repeated error text.** An NDC error whose status text equals its description no longer prints it twice.
- **Checked, no change:**
  - Mutual TLS follows D70: the test loads the PEM pair, requires TLS 1.2 or later, tries HTTP/2 and pools connections. A load error names no path, and the adapter never sees the certificate.
  - The cap counts `run-*` directories before any call and fails at five. The live test logs only statuses, counts, totals and timings.
  - The recordings stay in the gitignored `testdata/private/afklm/sandbox/`. They mask the user, password, party ID, IATA number, pseudo city, agency name and email, and `EnrollmentStatusText`. The committed files hold no credential, path, order ID or ticket number. The only contact values in them are the made-up passenger's, at `example.com`.
  - The airport table is sorted, has no duplicate code, and every zone loads. The 20 seed airports kept their zones. The MIT licence sits beside the table, its header names the source, and the README credits it.
- **Checks:** `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` green with `AFKLM_LIVE` unset, 287 tests and subtests in 10 packages. Only `TestLiveSandbox` and `TestServicePaths` skip, by design. `TestSandboxReplay` passes.
- **Commits:** `feat(airport): add full time-zone table`, `fix(transport): redact before chunked framing` and `feat(afklm): add sandbox run and close M1` on `m1`.

## Close-out (2026-11-26)

- **Docs synced:**
  - adapters.md has the `afklm-ndc` section: the real descriptor, Connection settings, the per-airline search, hold-only Book, cash-only Pay, dropped mandatory-service offers, fare type `70J`, statuses, error mapping, redaction and servicing gaps.
  - architecture.md lists `internal/airport`, the recorder's framing and AF-KLM's decoding rate.
  - domain-model.md's time and tax invariants cite D71 and D72.
  - benchmarks.md has the live latency per operation and the D19 outcome.
  - The plan's status, recipient line, known limits and open items reflect what phase 4 settled.
  - The README status line says M1 is done and credits the airport data.
- **Decisions added in M1:**
  - D69 to D73 are new. D73 is the per-airline search.
  - D19 is checked for the measured AF-KLM search: decoding stays inside 5%. Larger responses wait on live latency per size.
  - D70 is confirmed on the sandbox, and D71 now names the approved data source.
  - Open rows updated: NDC schema version (AF-KLM is 18.2) and fare types (the sandbox also showed only `70J`). None is fully answered.
- **Engine changes M1 proved necessary:** one. The recorder masks a response before framing it, so recordings replay.
- **Known limits carried forward:**
  - Instant Book and Book with services are refused.
  - Offers with a mandatory service item are dropped, and OfferPrice upsells are ignored.
  - Only fare type `70J` maps. Card surcharges fail the call.
  - Pay's price guard uses the stored total.
  - A rebuilt order state maps passengers by name, type code and birth date, and fails on namesakes it cannot tell apart.
  - A search that loses one airline reads `ok` (D73).
  - `unchunked` stays until a live run re-records.
  - Each one is marked `shortcut:` in the code. `/ponytail-debt` lists them.
- **Next:**
  - The user merges `m1` into `main`.
  - The user decides whether to ask AF-KLM to give the sandbox agency a KL point of sale. With it, one more live run (3 remain) would prove a KL search and re-record run 2 with the fixed recorder, so `unchunked` can go.
  - Plan M2: servicing, services and mandatory service items, instant Book, and NDC errors per operation.

## Post-merge review (CodeRabbit on PR #1)

Fixed on `m1-review-fixes`:

- Recordings mask `GivenName`, `Surname` and `Birthdate`.
- NDC error 375 is `supplier_rejected` on OrderChange and OrderRetrieve (the agency does not own the order) and stays `offer_expired` elsewhere. `decode` takes the service.
- A penalty applied to `NOSHOW` is a no-show penalty whatever its type.
- `mapOrder` fails with `total_mismatch` when the header total is not the sum of the item totals, so Pay never sends an amount the items do not cost (D33).
- A rebuilt order state also compares birth dates, and fails instead of guessing between namesakes.
- `walk` rejects a closing tag that does not match the open element.
- The recorder accepts a nil response body and replays a short body's read error to the caller.
- The redaction check fails when no recording can be inspected. The ticket helper no longer prints ticket numbers.
- The D19 verdict covers the measured 136 KB search only.
- The release workflow does not persist the job token in the Git configuration.
