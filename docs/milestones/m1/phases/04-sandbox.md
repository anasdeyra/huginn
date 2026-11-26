# Phase 4 brief: sandbox run

Draft, refine after the phase 3 review. Do not dispatch until the user has answered open items 1 to 3 of the plan (side effects, agency identity, certificate) and has exported the environment variables below. The planner saves the prompt it sends verbatim here.

---

You are implementing phase 4 of milestone M1 of Huginn, an open-source airline content aggregator in Go. Repo: `/home/anas/.t3/projects/huggin`, branch `m1`. Another engineer plans and reviews; you write the code.

## Goal

Run the Air France-KLM adapter once against the AF-KLM sandbox, from search to ticket, through `huginn.New`. Record the exchanges, make the recording replay in a test, and fix what the live channel shows the samples got wrong. This is the only phase that calls a real system.

## Side effects, agreed with the user

- One live run creates one sandbox order and issues one sandbox ticket with BSP cash. Nothing cancels it in M1.
- Run the live test at most once per fix, and never more than five times in this phase. Never in a loop, never in CI, never with retries added by you.
- Search only AF- or KL-operated flights, at least 30 days out, one adult.

## Security

- Credentials, the client certificate and its key reach you only through environment variables the user has exported. Read them only inside the test. Never print, log, copy or write a value anywhere: not in code, tests, test output, files, commit-ready text or your report.
- Do not open `.env` files, `.pfx` files or any file outside the repo.
- Recordings go to the gitignored `testdata/private/afklm/sandbox/` (D65). The transport redacts credential values and the adapter's `Redaction` fields. A test checks that no credential value appears in any recorded file, and reports only pass or fail.

Environment variables (the user sets them; a missing one skips the live test):

| Variable | Use |
|---|---|
| `AFKLM_LIVE` | Must be `1` to run the live test |
| `AFKLM_ENDPOINT`, `AFKLM_USER`, `AFKLM_PASSWORD`, `AFKLM_PARTY_ID`, `AFKLM_IATA_NUMBER`, `AFKLM_PSEUDO_CITY`, `AFKLM_AGENCY_NAME`, `AFKLM_AGENCY_EMAIL`, `AFKLM_AGENCY_PHONE` | The Connection settings, mapped to the adapter's credential fields |
| `AFKLM_AGGREGATOR_ID`, `AFKLM_AGGREGATOR_NAME` | Optional |
| `AFKLM_CERT_PEM`, `AFKLM_KEY_PEM` | Paths to the client certificate and key, PEM, outside the repo (D70) |
| `AFKLM_PATH_AIRSHOPPING`, `AFKLM_PATH_OFFERPRICE`, `AFKLM_PATH_ORDERCREATE`, `AFKLM_PATH_ORDERCHANGE`, `AFKLM_PATH_ORDERRETRIEVE` | Optional: the service paths of the user's working setup, to check the adapter's table |

## Tasks

1. **mTLS through the `Transport` hook (D70).** In the live test, load the PEM pair with `tls.LoadX509KeyPair`, build an `http.Transport` with that client certificate, `ForceAttemptHTTP2` and keep-alive pooling, and return it from `huginn.WithTransport`. The adapter never sees the certificate.
2. **Path check.** When the `AFKLM_PATH_*` variables are set, compare each with the adapter's service table, and fail naming only the operation that differs. Fix the table to match, and remove its `shortcut:` mark when all five agree.
3. **Live test** (`adapters/afklm/live_test.go`, `TestLiveSandbox`, skipped unless `AFKLM_LIVE=1` and every required variable is set). With `huginn.WithRecorder(transport.NewDirRecorder("../../testdata/private/afklm/sandbox"))`: search one adult on an AF-operated route (for example CDG to AMS) 45 days out; pick the cheapest offer whose segments are all marketed and operated by AF or KL; price it; book on hold with a made-up passenger name the sandbox accepts; pay `cash` with `ExpectedTotal` set to the priced total; retrieve. Assert the final order is `issued` with at least one ticket. Log only statuses, counts and timings.
4. **Fix what differs.** Where the sandbox rejects a request or answers in a shape the samples did not show, change the adapter, add a fixture-free unit test for the new shape, and list each difference in your report: the two-ORA search, header fields, paths, element order, error shapes, time zones.
5. **Replay test** (`TestSandboxReplay`): run the same flow through `huginn.WithTransport` returning `transport.NewReplay` on the recorded Connection directory, with made-up credentials. It skips when the recording is missing. Make the live test's offer choice deterministic, so replay picks the same offer.
6. **Redaction check:** after the live run, read every recorded file and assert that no credential value appears. Report pass or fail only.

## Rules

- Edit only `adapters/afklm/`, and `internal/airport/zones.tsv` if a sandbox airport is missing. Do not edit `docs/`, `go.mod`, `go.sum` or any other package. Do not commit.
- Before finishing, run `gofmt -l .` (must print nothing), `go vet ./...` and `go test -race ./...` with `AFKLM_LIVE` unset. All must pass.

## Report

Reply with at most 400 words: the files you changed, how many live runs you made, every difference between the sandbox and the samples with the fix, the redaction check result, and the last lines of the test output. Include no credential value, passenger data or order reference.
