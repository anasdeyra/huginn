# Phase 4 brief: sandbox run

Draft, refined from the phase 3 code on 2026-11-26. Do not dispatch until the user has answered open items 1 to 3 of the plan (side effects, agency identity, certificate) and has exported the environment variables below. The planner saves the prompt it sends verbatim here.

---

You are implementing phase 4 of milestone M1 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m1`. Another engineer plans and reviews; you write the code.

## Goal

Run the Air France-KLM adapter once against the AF-KLM sandbox, from search to ticket, through `huginn.New`. Record the exchanges, make the recording replay in a test, and fix what the live channel shows the samples got wrong. This is the only phase that calls a real system, and its Pay moves (sandbox) money.

## Read first

1. `docs/milestones/m1/plan.md`, the phase 3 entry of `docs/milestones/m1/log.md`, and `docs/milestones/m1/benchmarks.md`.
2. `docs/decisions.md`: D18, D19, D40, D43, D46, D65, D70.
3. The code:
   - `adapters/afklm/soap.go`: the service table (`svcAirShopping`, `svcOfferPrice`, `svcOrderCreate`, `svcOrderChange`, `svcOrderRetrieve`, each with `path` and `action`) and its `shortcut:` mark. `adapters/afklm/shop.go`: the two-ORA search (`shopRecipients`) and its `shortcut:` mark.
   - `adapters/afklm/settings.go`: the credential keys.
   - Tests in package `afklm_test`: `engine_test.go` (`recorder`, `engineFor`, `heldTotal`, `assertRedacted`, `unexpired`, `TestFlowThroughEngine`), `pay_test.go` (`tickets`, `errCode`, `changes`), `helpers_test.go` (`creds`).
   - `hooks.go` at the root: `huginn.Transport` is `func(connectionID string) http.RoundTripper`; `huginn.Exchange` and `huginn.ExchangeRecorder`.
   - `internal/transport/recorder.go`: `NewDirRecorder(dir)` writes `<dir>/<connection ID>/NNNN-<operation>.req.http` and `.res.http`, numbered from `0001` per recorder. `NewReplay(dir)` serves one connection directory's `.res.http` files in order, checks only the operation name, and never reads request bodies. `internal/transport/redact.go`: credential values shorter than 4 characters are not masked.

## Toolchain

Go is at `/usr/local/go/bin` and is not on `PATH`. Start every shell command with `export PATH=$PATH:/usr/local/go/bin`. Standard library only: no new dependency, and do not run `go get` or `go mod tidy`.

## Side effects, agreed with the user

- One live run creates one sandbox order and issues one sandbox ticket with BSP cash. Nothing cancels it in M1.
- At most five live runs in this phase, one per fix. The test enforces the cap (task 3). Never run it in a loop, in CI, or with retries added by you.
- Run it only with `go test -count=1 -run '^TestLiveSandbox$' ./adapters/afklm/`. Never run `go test ./...` or any other pattern while `AFKLM_LIVE` is set.
- Search one adult, economy, one way from CDG to AMS, 45 days after today (never fewer than 30), and book only an offer whose segments are all marketed and operated by AF or KL.
- After a Pay that returns any error, stop. Never pay again in the same run or the next one before the planner has read your report. `price_changed` and `ambiguous_outcome` are findings, not failures to work around.

## Security

- Credentials, the client certificate and its key reach you only through the environment variables below. Read them only inside the tests. Never print, log, copy or write a value anywhere: not in code, tests, test output, files, commit-ready text or your report. That includes the certificate paths.
- Do not open `.env` files, `.pfx` files or any file outside the repo.
- The passenger is made up: a plain name such as `TEST TRAVELLER`, an email at `example.com` and a made-up phone. Never real personal data.
- Recordings go to the gitignored `testdata/private/afklm/sandbox/` (D65). The transport masks credential values of 4 or more characters and the adapter's `Redaction` fields.

Environment variables (the user sets them; a missing required one skips the live test):

| Variable | Use |
|---|---|
| `AFKLM_LIVE` | Must be `1` to run the live test |
| `AFKLM_ENDPOINT`, `AFKLM_USER`, `AFKLM_PASSWORD`, `AFKLM_PARTY_ID`, `AFKLM_IATA_NUMBER`, `AFKLM_PSEUDO_CITY`, `AFKLM_AGENCY_NAME`, `AFKLM_AGENCY_EMAIL`, `AFKLM_AGENCY_PHONE` | Required. The credential keys `endpoint`, `user`, `password`, `party_id`, `iata_number`, `pseudo_city`, `agency_name`, `agency_email`, `agency_phone` |
| `AFKLM_AGGREGATOR_ID`, `AFKLM_AGGREGATOR_NAME` | Optional. `aggregator_id`, `aggregator_name` |
| `AFKLM_CERT_PEM`, `AFKLM_KEY_PEM` | Required. Paths to the client certificate and key, PEM, outside the repo (D70) |
| `AFKLM_PATH_AIRSHOPPING`, `AFKLM_PATH_OFFERPRICE`, `AFKLM_PATH_ORDERCREATE`, `AFKLM_PATH_ORDERCHANGE`, `AFKLM_PATH_ORDERRETRIEVE` | Optional: the service paths of the user's working setup, to check the table |

## Tasks

1. **mTLS through the `Transport` hook (D70).** In the live test, load the PEM pair with `tls.LoadX509KeyPair`, build one `http.Transport` with that client certificate in `TLSClientConfig` (`MinVersion: tls.VersionTLS12`), `ForceAttemptHTTP2: true` and keep-alive pooling, and pass `huginn.WithTransport(func(string) http.RoundTripper { return tr })`. The adapter never sees the certificate. A load error fails the test with a message that names no path.
2. **Path check.** An internal test (package `afklm`, `paths_internal_test.go`, `TestServicePaths`) skips unless an `AFKLM_PATH_*` variable is set, and compares each one set with the table's `path`. A mismatch names only the operation. Fix the table to match. Remove the `soap.go` `shortcut:` mark when all five agree, and the `shop.go` one when the live two-ORA search succeeds.
3. **Live test** (`adapters/afklm/live_test.go`, `TestLiveSandbox`). It skips unless `AFKLM_LIVE=1` and every required variable is set. Before any call:
   - It counts the `run-*` directories under `../../testdata/private/afklm/sandbox/`, and fails at five or more, naming the cap: the user deletes old runs to allow more.
   - It records into a new `run-<UTC time as 20060102T150405Z>` directory there, through `huginn.WithRecorder`, with a recorder that forwards each exchange to `transport.NewDirRecorder(runDir)` and logs with `t.Logf` only its operation, response size in bytes, duration and transport error. Phase 4 needs those sizes and durations to settle D19.
   - The whole flow runs under one 3-minute context.

   Write the flow as one function shared with task 5, taking an `air.Client` and the search date:
   - Search with `PassengerSpec{Ref: "P1", Type: "ADT"}` and `Cabin: air.CabinEconomy`.
   - Pick the cheapest offer whose every segment has `Marketing.Carrier` and a non-nil `Operating.Carrier` in AF or KL. Break ties by `air.ItineraryKey`, so replay picks the same offer. Fail when none qualifies.
   - Price it. Book it on hold with passenger `P1`, and assert `on_hold`.
   - Pay with `air.PaymentCash`, `ExpectedTotal` set to the priced offer's `Total`, and an `IdempotencyKey`.
   - Retrieve. Assert `issued`, at least one ticket, and every coupon `open` (`tickets`).

   Log only statuses, counts, totals and timings: never an order ID, a ticket number or a name.
4. **Fix what differs.** Where the sandbox rejects a request or answers in a shape the samples did not show, change the adapter, add a fixture-free unit test for the new shape, and list each difference in your report. Look for differences in the two-ORA search, header fields, paths, element order, error shapes and time zones. If the sandbox airports are missing from `internal/airport/zones.tsv`, add them.
5. **Replay test** (`TestSandboxReplay`, in `live_test.go`). It uses the newest `run-*` directory that holds a `*-pay.res.http` file, and skips when there is none. It runs the task 3 flow through `huginn.New` with `creds()` and a transport that wraps `transport.NewReplay(filepath.Join(runDir, "afklm"))` and passes each response body through `unexpired`, because the engine drops offers whose recorded expiry has passed. The search date is 45 days after the replay day: replay ignores request bodies. It needs `AFKLM_LIVE` unset and runs in the normal suite.
6. **Redaction check.** After the live flow, read every file in the run directory and assert that no credential value appears. A failure names the credential key, never the value. A required value shorter than 4 characters, which the transport does not mask, fails the check by key name.

## Rules

- Edit only `adapters/afklm/`, and `internal/airport/zones.tsv` if a sandbox airport is missing. Do not edit `docs/`, `go.mod`, `go.sum` or any other package. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...` with `AFKLM_LIVE` unset. All must pass, and `TestSandboxReplay` must pass, not skip.

## Report

Reply with at most 400 words:

- the files you changed;
- how many live runs you made, and each run's outcome in one line;
- every difference between the sandbox and the samples, with its fix;
- per operation of the last run: response size and duration;
- the redaction check result (pass or fail, and failing keys by name);
- the last lines of the test output.

Include no credential value, certificate path, passenger data, order ID or ticket number.
