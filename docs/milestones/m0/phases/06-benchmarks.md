# Phase 6 brief: benchmarks

Dispatched to a Sonnet agent on 2026-11-24. This is the prompt it received, verbatim.

---

You are implementing phase 6 of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code and run it.

## Goal

Measure two things on this machine and report the numbers. The reviewer records them and makes the decisions.

1. **Engine overhead per supplier response** (D19: under 50 ms at p99). This is the time the engine adds to one batch of offers: stamping, filtering, offer processors, JSON encoding, one `PutOffers`, and emitting the event. It excludes supplier latency and the adapter's own work.
2. **XML decoding** of two real supplier responses (Open question "XML decoding approach"). Compare `encoding/xml` `Unmarshal` into typed structs with streaming `encoding/xml` `Decoder.Token` decoding into the same structs.

## Read first

1. `docs/milestones/m0/plan.md`, phase 6 exit check.
2. `docs/architecture.md`, "Performance and resilience".
3. `docs/decisions.md`: D19, D65, and the Open row "XML decoding approach".
4. The engine (root package), `adapter/adaptertest.Fake`, and `store.OpenSQLite`.
5. The two samples in `testdata/private/` (gitignored, D65): `ndcx-masterpricer-rs.xml` (534 KB, an Amadeus `Fare_MasterPricerTravelBoardSearch` reply in Amadeus XML) and `ndcx-orderreshop-rs.xml` (1.6 MB, an Amadeus NDC `Travel_OrderReshop` reply in IATA NDC style with namespaces). Inspect their structure with `grep` and `head` before writing structs. They contain personal data: never copy them elsewhere, print their contents in your report, or commit them.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. No new dependency, and do not run `go get` or `go mod tidy`. If the standard library misses the budget badly, say so and name the alternatives you would try, but do not add them.

## Tasks

1. **Engine overhead** in `bench_test.go` at the repository root:
   - Use the fake adapter with a `ShopFunc` that yields one prebuilt batch of 400 realistic offers (build them once, outside the timed loop: `Fake.Offer` helps), so the adapter costs nothing.
   - Run a full `Search` per iteration on one Connection, with a SQLite store on a file in `b.TempDir()` (the standalone setup, WAL), and once more on `:memory:`.
   - Report the standard `ns/op`, `B/op` and `allocs/op`, plus p50 and p99 in milliseconds with `b.ReportMetric`, from per-iteration durations.
   - Add a variant with 50 offers, to show how the overhead scales.
2. **XML decoding** in a new package `internal/xmlbench` (test files only, plus the struct definitions):
   - Typed structs for the subset an adapter would need. MasterPricer: the recommendations with their prices and taxes, the fare components and booking classes, and the flight details (carrier, flight number, airports, dates and times). OrderReshop: the data lists (segments, journeys, passengers, price classes) and the offers with their items, prices and fare components. Do not model fields an adapter would not read.
   - Two decoders per sample: `xml.Unmarshal` into those structs, and a hand-written streaming decoder over `Decoder.Token` (or `RawToken`) that fills the same structs.
   - A test that checks both decoders give equal results on each sample (count offers and segments at least, and compare the structs with `reflect.DeepEqual` if practical), and that skips when the files are missing (D65).
   - Benchmarks per sample and decoder with `b.SetBytes`, `b.ReportAllocs`, and p50 and p99 in milliseconds.
3. **Run everything** with `go test -run '^$' -bench . -benchtime 200x -count 1 ./ ./internal/xmlbench/`, plus `-benchmem`. Also record the CPU model (`grep -m1 'model name' /proc/cpuinfo`), `nproc` and `go version`.

## Style

- A doc comment on every exported identifier. Comment only the why the code cannot show.
- Keep it lean: benchmarks and the structs they need, nothing else.

## Rules

- Create only `bench_test.go` at the root and files under `internal/xmlbench/`. Do not edit `docs/`, existing code, `go.mod` or `go.sum`. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.

## Report

Reply with at most 400 words: the files you created, the machine (CPU, cores, Go version), a table of every benchmark (ns/op, MB/s where relevant, B/op, allocs/op, p50, p99), what the two decoders differ on, anything surprising, and whether each measure fits D19's 50 ms p99 budget with the decoding and the engine overhead added together.
