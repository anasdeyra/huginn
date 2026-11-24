# M0 benchmarks

Measured on 2026-11-24, in phase 6. They settle the XML decoding approach (D68) and revise the D19 budget.

## Setup

- **Machine.** 13th Gen Intel Core i3-1315U laptop, 8 logical cores, Linux. A low-end client CPU, so a server should do better.
- **Go.** go1.27.4 linux/amd64.
- **Runs.** 200 iterations per benchmark (`-benchtime 200x`), `-benchmem`. p99 is the 198th of 200 sorted samples, so one slow run moves it. Every figure was measured twice, once by the agent and once by Opus, and the two runs agreed within a few percent.
- **Reproduce.**

  ```sh
  go test -run '^$' -bench . -benchtime 200x -benchmem ./ ./internal/xmlbench/
  ```

  The XML benchmarks need the two samples in `testdata/private/`, and skip without them (D65).

## Engine overhead per supplier response

`bench_test.go` at the repository root. One Connection's fake adapter yields one prebuilt batch, so the adapter costs nothing. Each iteration is a full `Search`: stamping, offer processors, JSON encoding, one `PutOffers` and the events. The offers table grows across the run, to 80,000 rows at 400 offers.

| Store | Offers | p50 | p99 | B/op | allocs/op |
|---|---|---|---|---|---|
| SQLite file, WAL (the standalone setup) | 400 | 16–17 ms | 31–34 ms | 1.79 MB | 10,495 |
| SQLite file, WAL | 50 | 0.9–1.2 ms | 12–13 ms | 228 KB | 1,383 |
| SQLite `:memory:` | 400 | 8 ms | 17–31 ms | 1.79 MB | 10,491 |
| SQLite `:memory:` | 50 | 0.9 ms | 2.5–2.7 ms | 228 KB | 1,383 |

- The cost grows roughly linearly with the number of offers.
- The file store costs about twice the in-memory store at 400 offers, because every offer of every search is written (D14).
- The file store's p99 at 50 offers (12 ms against a 1 ms p50) points to WAL checkpoints.
- Left as is for M0 (user decision). Revisit with the search cache in M3.

## XML decoding

`internal/xmlbench`. Each decoder fills the same typed structs with the fields an adapter would read. A test checks that every decoder gives `reflect.DeepEqual` results:

- MasterPricer: 44 recommendations and 142 flights.
- OrderReshop: 382 offers and 20 segments.

Amounts and dates stay strings, so number parsing is not measured.

| Sample | Decoder | MB/s | p50 | p99 | B/op | allocs/op |
|---|---|---|---|---|---|---|
| MasterPricer reply, 534 KB | `xml.Unmarshal` | 38–40 | 13 ms | 22 ms | 4.80 MB | 128,043 |
| | streaming, `Decoder.Token` | 42–43 | 12 ms | 19–20 ms | 4.10 MB | 113,942 |
| | streaming, `Decoder.RawToken` | 52 | 10 ms | 16 ms | 2.48 MB | 80,319 |
| OrderReshop reply, 1.6 MB | `xml.Unmarshal` | 38–39 | 40–41 ms | 62–63 ms | 12.47 MB | 325,817 |
| | streaming, `Decoder.Token` | 41–42 | 38 ms | 56–57 ms | 10.42 MB | 282,282 |
| | streaming, `Decoder.RawToken` | 50 | 32 ms | 47 ms | 6.67 MB | 204,026 |

- Nearly all the cost is in the standard library tokenizer, not in struct reflection. A streaming walker with `Token` is only 4 to 6% faster than `Unmarshal`.
- `RawToken` skips namespace translation and end-tag checks. It is about 20% faster than `Token`, with 30 to 40% fewer bytes and allocations. Matching on local names makes that safe.
- `encoding/xml` tops out around 50 MB/s on this machine.

## Against D19

The D19 budget was "engine overhead under 50 ms p99 per supplier response".

| Measure at p99 | Result | Fits 50 ms |
|---|---|---|
| Engine overhead alone, 400 offers, file store | 31–34 ms | Yes |
| MasterPricer decode (`RawToken`) plus engine overhead | about 16 + 34 = 50 ms | At the limit |
| OrderReshop decode (`RawToken`) alone | 47 ms | Yes, barely |
| OrderReshop decode plus engine overhead | about 47 + 34 = 81 ms | No |

## Decisions taken

- **D68.** Adapters decode XML with a streaming `encoding/xml` walker over `RawToken`, which needs no dependency. A faster parser comes after v1 (Open).
- **D19 revised.** The 50 ms p99 budget covers the engine's overhead per supplier response, measured at 400 offers. It does not cover the adapter's decoding. Decoding is measured and published per channel, and is revisited when it passes 5% of that channel's supplier latency.
- **Offer storage cost.** No change in M0. Revisit with the search cache in M3.
