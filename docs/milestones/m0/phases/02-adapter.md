# Phase 2 brief: adapter SDK and descriptor

Dispatched to a Sonnet agent on 2026-11-24, in parallel with phase 3. This is the prompt it received, verbatim.

---

You are implementing phase 2 of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code. Another agent is writing package `store` in the same checkout at the same time: do not touch `store/`, `go.mod` or `go.sum`.

## Goal

Create package `adapter`: the adapter SDK (operation interfaces) and the capability descriptor (parse, validate, narrow-only merge, hash). Every supplier adapter and the engine build on it.

## Read first

1. `docs/milestones/m0/plan.md`, especially "Choices fixed for M0".
2. `docs/adapters.md`: all of it. The "Contract" code block and the "Capability descriptor" YAML are the spec.
3. `docs/decisions.md`: D22, D29, D44, D50, D53 to D63. D54 and D63 define merging. D56 defines the hash. D61 defines three-state flags.
4. Package `air` (`air/*.go`), already written. Use its types; do not change it. If you think it must change, say so in your report.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. `go.yaml.in/yaml/v3` is already in `go.mod`. Do not run `go get` or `go mod tidy`, and add no other dependency. If you need one, stop and report.

## Tasks

1. **Operation interfaces**, exactly as in adapters.md "Contract": `Conn`, `OfferState`, `OrderState`, `Shopper`, `ItineraryPricer`, `Booker`, `Ancillaries`, `Exchanger`, `PassengerUpdater`, `Canceller`. `Conn.Descriptor` is the merged descriptor type you define below.
2. **`Adapter`**, the value registered with the engine (D22): `Name() string` (such as `afklm-ndc`) and `Descriptor() []byte` (the raw YAML, usually from `go:embed`). Plus an optional interface an adapter may implement so recordings mask supplier fields: `Redactor` with `Redaction() Redaction`, where `Redaction` lists header names and field names (XML element local names or JSON keys) to mask. The transport in phase 4 consumes it.
3. **Sentinel errors** adapters return: `ErrStateUnreadable` (the supplier state blob cannot be decoded, D44) and `ErrAuth` (the supplier refused the credentials). Supplier refusals and price changes are `*air.Error` values, not sentinels.
4. **State blob helpers** (D44): each blob starts with the adapter name and a format version. `EncodeState(adapter string, version int, payload []byte) []byte` and `DecodeState(blob []byte, adapter string, version int) ([]byte, error)`, which returns `ErrStateUnreadable` on any mismatch.
5. **Descriptor.**
   - Parse YAML into a generic tree. Merging and hashing work on the tree. Validation decodes the tree strictly into a typed struct that mirrors the whole schema in adapters.md, rejecting unknown keys. A simple way: encode the tree as JSON, then decode with `DisallowUnknownFields`.
   - Feature flags are `*bool`: true, false or absent, meaning unknown (D61). An operation missing from `operations` is not offered.
   - Validate: `adapter` set, `schema: 1` (any other value is refused, D56), every closed vocabulary (states, service kinds, passenger fields, payment methods, cancel modes, fare types, trip types, filters, change kinds, settlement, ticket stock, `three_ds`, `guarantee`, `book.payment`, `limits.sessions`), `book.payment: with-book` together with a `pay` operation is refused (D57), the reserved operations `split`, `schedule_change` and `reprice_order` are refused (D55), and `carriers` keys are two-character airline codes whose values are valid partial descriptors.
   - Per-state overrides: an operation's `held:` and `issued:` keys override only the keys they name, for that state (D53). Give the engine a way to read an operation's effective settings for a state, and to ask whether an operation is offered in a state (`when`; a bare entry means every state).
   - **Narrow** (D54, D63): apply a partial descriptor of the same shape (a Connection's `restrict`, or a `carriers` entry) to a base. Lists are intersected, keeping the base's order. Maps merge key by key. A boolean only goes from true to false. A number takes the smaller value. A string must equal the base value, and any other value is an error. `false` on an operation removes it. Keys absent from the base are dropped, except a boolean `false`, which turns "unknown" into "unsupported". The result is validated again. Narrowing never widens anything.
   - **Hash** (D56): SHA-256, lowercase hex, of the canonical JSON of the merged tree (sorted keys, no whitespace). Two YAML files that differ only in key order or formatting give the same hash. Expose the canonical JSON too: the engine stores it under its hash.
   - Keep the method set small. In phase 5 the engine needs: load an adapter's descriptor, narrow it by a `restrict`, the hash and canonical JSON, whether an operation is offered in a state, and typed reads of `shop` (trip types, max slices, max passengers, passenger types, filters), `book` (hold, payment), `pay` (methods), `content.fare_types` and `limits` (max TPS, read and write timeouts).
6. **Implementation check**: a function that fails when an adapter's descriptor declares an operation the adapter does not implement. `shop` and `price` need `Shopper`; `price.by_itinerary: true` needs `ItineraryPricer`; `book`, `pay` and `retrieve` need `Booker`; `seat_map` and `services` need `Ancillaries`; `reshop` needs `Exchanger`; `passenger_update` needs `PassengerUpdater`; `cancel` needs `Canceller`.
7. **Tests**, standard library only, table-driven:
   - The adapters.md example descriptor, copied verbatim into `adapter/testdata/example.yaml`, loads cleanly.
   - Validation failures: an unknown key (a typo), an unknown vocabulary value, `schema: 2`, a reserved operation, `with-book` together with `pay`.
   - Narrowing: list intersection, map merge, true to false, false staying false, an operation removed with `false`, a number taking the min, a string mismatch failing, an absent key dropped, a `false` on an absent flag kept, and a per-state override narrowed.
   - Hash: stable across key order and formatting, and changed by a narrowing that changes anything.
   - The implementation check, with a stub adapter that lacks `Booker`.
   - The state blob round trip, plus a wrong adapter name and a wrong version.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean: no options, registries or abstractions nobody asked for. The engine will hold its own map of adapters.

## Rules

- Do not edit anything under `docs/`, `air/`, `store/`, `go.mod` or `go.sum`. Do not commit.
- Before finishing, run `gofmt -l adapter` (must print nothing), `go vet ./adapter/...` and `go test -race ./adapter/...`. Test only your package: the other agent's package may be mid-edit.

## Report

Reply with at most 300 words: the files you created, the public API of `adapter` (one line per exported identifier), every choice you made where the docs were silent (with the reason), anything you could not do, and the last lines of the test output.
