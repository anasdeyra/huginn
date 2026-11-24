# Phase 4 brief: transport

Dispatched to a Sonnet agent on 2026-11-24. This is the prompt it received, verbatim.

---

You are implementing phase 4 of milestone M0 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m0`. Another engineer plans and reviews; you write the code.

## Goal

Create package `internal/transport`: the HTTP client stack every Connection gets. It rate-limits per limit key with priority, retries reads only, records each exchange with redaction, and replays recorded exchanges in tests. Adapters receive the resulting `*http.Client` in `adapter.Conn.HTTP` and never see any of this.

## Read first

1. `docs/milestones/m0/plan.md`, especially "Choices fixed for M0": redaction, exchange format, cassette, operation in context, timeouts.
2. `docs/architecture.md`: "Many users, one engine", "Extension points" (the `Limiter`, `ExchangeRecorder`, `Exchange` and `Transport` sketches) and "Performance and resilience".
3. `docs/decisions.md`: D18, D26, D27.
4. `adapter/adapter.go`: `Redaction` is what an adapter lists for masking.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. Standard library only: no new dependency, and do not run `go get` or `go mod tidy`.

## Tasks

1. **Operation in context.** `Op{Name string, Kind Kind}` with kinds `Shopping` (search, price, seat map, services), `OrderRead` (retrieve) and `Write` (book, pay, change, cancel). `WithOp(ctx, Op)` and `OpFrom(ctx)`. The engine sets it before calling an adapter. A request with no `Op` is treated as a write: never retried, high priority.
2. **Limiter** (D26, D27). The `Limiter` interface as sketched: `Take(ctx, limitKey string, maxTPS float64, p Priority) error`, with `PriorityHigh` (writes and order reads) and `PriorityLow` (shopping), and `ErrRateLimited`. The default `NewMemoryLimiter()` keeps one budget per limit key in memory. `maxTPS <= 0` means no limit. Waiting high-priority callers are always served before waiting low-priority ones, even if they arrived later. Any caller waits at most until its context's deadline and then gets `ErrRateLimited`, not a context error. Release the state of idle limit keys so thousands of keys cost nothing while unused (D25).
3. **Recorder.** The `ExchangeRecorder` interface (`Record(ctx, Exchange)`) and `Exchange` as sketched, plus `Error string` for a transport error when no response arrived. `Exchange.Request` and `Exchange.Response` hold the redacted HTTP/1.1 wire text (`net/http/httputil` dumps, bodies included). Recording must not consume the body the adapter reads.
4. **Redaction**, applied to the recorded copy only, never to the real request:
   - headers `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, plus the adapter's `Redaction.Headers`;
   - every occurrence of each credential value of the Connection (values shorter than 4 characters are skipped);
   - the text content of XML elements whose local name is in `Redaction.Fields` (with or without a namespace prefix), and the values of JSON keys in that list;
   - any run of 13 to 19 digits that passes the Luhn check (card numbers).
   Replace with `***`.
5. **Dir recorder and replay**, one format for both:
   - `NewDirRecorder(dir string) ExchangeRecorder` writes each exchange to `<dir>/<connection ID>/NNNN-<operation>.req.http` and `.res.http`, numbered from `0001` per connection, safe for concurrent use.
   - `NewReplay(dir string) http.RoundTripper` serves the `.res.http` files of one connection directory in order, with `http.ReadResponse`. It fails clearly when the request's operation differs from the next file's, or when the files run out.
6. **Client stack.** `New(c Config) *http.Client` with fields for the connection ID, limit key, max TPS, credential values, the adapter's `Redaction`, the base `http.RoundTripper` (nil: one shared default transport with keep-alive pooling and HTTP/2), the `Limiter` and the `ExchangeRecorder` (nil: no recording). Each HTTP attempt takes a limiter token at the priority of its `Op` kind, and is recorded. Reads (`Shopping`, `OrderRead`) are retried at most twice on a network error or a 429, 502, 503 or 504, with jittered exponential backoff that honours `Retry-After` and never sleeps past the context's deadline. A request whose body cannot be replayed (`GetBody` nil) is not retried. Writes are never retried (D18). Errors stay matchable with `errors.Is` through the `*url.Error` that `http.Client` wraps them in.
7. **Tests**, standard library only, using `httptest.Server`:
   - a read retried after a 503 and succeeding; a write sent once after a 503; no retry past the deadline;
   - limiter: the rate is respected, a high-priority caller that arrives later is served before waiting low-priority ones, and `ErrRateLimited` arrives at the deadline;
   - redaction: one recorded exchange covering each rule above (header, credential value, namespaced XML element, JSON key, a Luhn-valid card number, and a 13-digit number that fails Luhn and stays readable);
   - a cassette written by the dir recorder replays the same responses in order, and an operation mismatch fails.

## Style

- A doc comment on every exported identifier, citing decision numbers where they apply. Comment only the why the code cannot show.
- Keep it lean. No circuit breakers: they are deferred to M3. No options nobody asked for.
- The root package `huginn` will re-export `Limiter`, `Priority`, `ExchangeRecorder` and `Exchange` as type aliases in phase 5, so keep those types self-contained: they may import only the standard library.

## Rules

- Do not edit anything outside `internal/transport/`. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...`. All must pass.

## Report

Reply with at most 300 words: the files you created, the public API of `transport` (one line per exported identifier), how the limiter orders priorities, every choice you made where the docs were silent (with the reason), anything you could not do, and the last lines of the test output.
