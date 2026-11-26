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

## Phase 2: price, book, retrieve

- **Brief:** [phases/02-price-book-retrieve.md](phases/02-price-book-retrieve.md).
- **Delivered:**
- **Agent choices accepted:**
- **Review findings:**
- **Checks:**
- **Commit:**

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
