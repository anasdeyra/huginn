# M1 benchmarks

Measured on 2026-11-26, in the phase 3 review. They measure how long the Air France-KLM adapter takes to decode a shopping response, for D19's per-channel decoding rule.

## Setup

- **Machine.** The same as M0: 13th Gen Intel Core i3-1315U laptop, 8 logical cores, Linux.
- **Go.** go1.27.4 linux/amd64.
- **Runs.** 200 iterations per benchmark (`-benchtime 200x`), `-benchmem`, run twice. The two runs agreed within 1% on p50. p99 is the 198th of 200 sorted samples, so one slow run moves it, and it varied by up to 20%.
- **What one iteration does.** `decode(data, shopHandlers)` (the D68 `RawToken` walker) and then `mapOffers` into `air` offers, with drop warnings silenced. This is the adapter's whole cost per AirShopping response, not only the tokenizer that M0 measured.
- **Reproduce.**

  ```sh
  go test -run '^$' -bench DecodeAirShopping -benchtime 200x -benchmem ./adapters/afklm/
  ```

  The benchmark needs the portal samples in `testdata/private/afklm/portal/`, and skips without them (D65).

## AirShopping decoding

`adapters/afklm/bench_test.go`, `BenchmarkDecodeAirShopping`.

| Sample | Size | Offers returned | MB/s | p50 | p99 | B/op | allocs/op |
|---|---|---|---|---|---|---|---|
| One Way | 520 KB | 84 | 62 | 8.0 ms | 12–15 ms | 1.78 MB | 51,658 |
| Open Jaw | 1.9 MB | 168 | 60–61 | 30 ms | 41–50 ms | 6.58 MB | 184,512 |
| Credit Card without surcharge | 4.7 MB | 694 | 64–65 | 72–73 ms | 86–90 ms | 15.93 MB | 458,454 |

- Cost grows linearly with size, at about 62 MB/s and about 100 allocations per KB.
- M0 measured the `RawToken` tokenizer alone at about 50 MB/s on Amadeus samples. The figures are not directly comparable: the payloads differ, and this benchmark includes mapping. Decoding and mapping were not timed apart.

## Against D19

D19 asks for decoding to be revisited when it passes 5% of the channel's supplier latency. The only AF-KLM latency figure so far is its own deck (`NDC Service Response Time and TimeOut.pptx`): AirShopping averages 0.53 s, p95 1.64 s, across all requests. There is no live measurement by response size yet.

| Sample | Decode p50 | 5% of 0.53 s (26 ms) | 5% of 1.64 s (82 ms) |
|---|---|---|---|
| One Way, 520 KB | 8 ms | Inside | Inside |
| Open Jaw, 1.9 MB | 30 ms | Just over | Inside |
| Credit Card, 4.7 MB | 72 ms | Over | Inside at p50, over at p99 |

- A typical one-way search decodes well inside 5% of the average latency.
- Multi-journey and wide responses pass 5% of the average. Their own latency is likely higher than the average, because they are larger to build and to send, but that is not measured yet.
- **Verdict for M1.** D68 stands: no faster parser before v1. D19 is neither confirmed nor revised for AF-KLM until phase 4 gives live latency per response size. Phase 4 logs the size and duration of each live exchange, and the close-out compares them with these figures.
- For scale: M0 measured the engine's own overhead at 31–34 ms p99 for 400 offers on the SQLite file store. A 694-offer response adds that overhead on top of its decoding.

## Live latency (phase 4)

Run 2 on the AF-KLM sandbox, 2026-11-26, one adult, one way CDG to AMS. Sizes are the recorded responses. Durations are the recorder's: from sending the request to the response headers, per attempt.

| Operation | Response | Duration |
|---|---|---|
| AirShopping, AF | 136 KB, 44 offers | 1.8 s |
| AirShopping, KL | 1.9 KB, NDC error 72G | not logged |
| OfferPrice | 17 KB | 1.7 s |
| OrderCreate (hold) | 28 KB | 8 s |
| OrderChange (cash pay, issuance) | 12 KB | 8.8 s |
| OrderRetrieve | 12 KB | 4 s |

The live AF search response decodes and maps in 2.9 ms p50 and 5.4 ms p99, measured on the same machine with the benchmark's method (200 iterations). It runs at 44 MB/s, below the samples' 62 MB/s, because fixed costs weigh more in a small response.

## D19 outcome for AF-KLM

- **Measured.** Decoding is 0.2% of the live search's 1.8 s, far inside 5%.
- **Projected.** At 62 MB/s, a response passes 5% of 1.8 s only above about 5.6 MB. The largest sample, 4.7 MB, takes 72 ms p50, 4% of 1.8 s, even if it came back as fast as a 136 KB one.
- **Against production.** AF-KLM's published average is 0.53 s. Against it, responses above about 1.6 MB pass 5%. Larger responses take longer to build and send, but production latency per size is not measured.
- **Verdict.** D19 holds for the measured AF-KLM search, a 136 KB response. It is not shown for larger responses: they pass 5% of the published average, and their live latency is not measured. D68 stands for now: no faster parser before v1. Revisit if production shows responses above 1.6 MB answered in under 20 times their decoding time.
- **Writes are slow, not decoding.** Book and Pay took 8 to 9 s on the sandbox for responses under 30 KB, which decode in well under 1 ms. They stay inside AF-KLM's 35 s and 30 s gateway timeouts and the descriptor's 45 s write limit.
