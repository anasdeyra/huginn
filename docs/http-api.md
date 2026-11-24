# HTTP server

`huginn serve` makes the Go library usable from any language. It is deliberately thin: one tenant, one API key, and one endpoint per `air.Client` method. Every call runs with a fixed Owner, `default`, and may use every configured Connection. Odin's public API is a separate, richer design.

## Endpoints

| Method | Path | `air.Client` method |
|---|---|---|
| POST | `/v1/search` | `Search` |
| POST | `/v1/offers/{id}/price` | `Price` |
| POST | `/v1/offers/price` | `Price` of a shared price (D51) |
| GET | `/v1/offers/{id}/seatmap` | `SeatMap` |
| GET | `/v1/offers/{id}/services` | `Services` |
| POST | `/v1/orders` | `Book` |
| GET | `/v1/orders/{id}` | `Retrieve` |
| POST | `/v1/orders/{id}/pay` | `Pay` |
| GET | `/v1/orders/{id}/seatmap` | `SeatMap` |
| GET | `/v1/orders/{id}/services` | `Services` |
| POST | `/v1/orders/{id}/services` | `AddServices` |
| PATCH | `/v1/orders/{id}/passengers` | `PassengerUpdate` |
| POST | `/v1/orders/{id}/reshop` | `Reshop` |
| POST | `/v1/orders/{id}/reshop/quote` | `ReshopQuote` |
| POST | `/v1/orders/{id}/reshop/confirm` | `ReshopConfirm` |
| POST | `/v1/orders/{id}/cancel/quote` | `QuoteCancel` |
| POST | `/v1/orders/{id}/cancel` | `Cancel` |
| GET | `/v1/connections` | Configured connections and their descriptors |
| GET | `/healthz`, `/metrics` | Health and Prometheus metrics |

## Search: wait or stream

```http
POST /v1/search
Content-Type: application/json
Accept: application/json

{
  "slices": [{ "origin": "PAR", "destination": "NYC", "date": "2027-03-14" }],
  "passengers": [{ "type": "ADT" }],
  "deadline_ms": 6000,
  "allow_shared_prices": false,
  "corporate_codes": [
    { "connection": "afklm", "carrier": "AF", "fields": { "corporate_id": "…", "osin": "…" } }
  ]
}
```

- With `Accept: application/json`, the server waits until every connection answers or the deadline passes. It returns the offers plus a `coverage` block per connection.
- With `Accept: text/event-stream`, it streams `offers`, `merge`, `connection_failed` and `done` events as connections answer.
- `allow_shared_prices` (default `false`) lets the search return shared prices (D30) from Connections that set `share_public_prices`. They arrive as `shared_prices` events or items, with no offer ID, and `coverage` shows `source: shared` for that connection. Leave it off on checkout screens. To buy a shared price, call `POST /v1/offers/price` with its `itinerary_key`, `connection`, `passengers`, `fare_family` and `booking_classes` (D51). It returns a normal offer, whose total may differ.
- `corporate_codes` (optional) unlocks corporate fares (D37). Each entry targets one connection, and its `fields` must match the connection's descriptor (`GET /v1/connections`). `carrier` is needed only on aggregator channels. Any code problem fails that connection alone: it returns no offers, and `coverage` gives `corporate_unsupported`, `corporate_invalid` or `corporate_rejected`. Price, book and pay reuse the code from the offer, so later calls never resend it.

## Conventions

- **Errors** follow RFC 9457 problem details with a stable `code` (D20). The codes are listed in [Errors](#errors).
- **Idempotency.** Book, pay, add services, reshop confirm, passenger update and cancel accept an optional `Idempotency-Key` header (D40). Keys are kept in the store per Owner for 24 hours.
  - Same key and same body: the stored result is returned, including a stored `ambiguous_outcome`. The call never runs twice.
  - Same key and a different body: `422 idempotency_key_reused`.
  - Same key while the first call still runs: `409 request_in_progress`.
  - After an `ambiguous_outcome`, check the order with the supplier, then use a new key to try again.
- **Money** is `{"amount": 12345, "currency": "EUR"}` in minor units.
- **Times.** Flight times are RFC 3339 with the airport's local offset, such as `2027-03-14T10:25:00+01:00`. Calendar dates are `YYYY-MM-DD`.
- **Contract.** `httpapi/openapi.yaml` is checked in and tested against the server in CI.

## Errors

Every error carries one of these codes. In Go, the same code is on `*air.Error`, found with `errors.As`. Search does not fail per Connection: a Connection's problem appears in its coverage `status` instead.

| Code | HTTP | Meaning |
|---|---|---|
| `invalid_request` | 400 | The request is malformed, such as a CHD passenger without an age |
| `not_found` | 404 | No such offer or order for this Owner. Another Owner's record is also `not_found` (D28) |
| `offer_expired` | 410 | The offer passed its TTL, or its supplier state cannot be decoded (D44). Price again |
| `unsupported` | 422 | The Connection's descriptor does not allow this operation or this partial selection (D35, D39) |
| `idempotency_key_reused` | 422 | Same idempotency key, different request (D40) |
| `price_changed` | 409 | The supplier's amount differs from `ExpectedTotal`, or a reprice moved. The body gives the new total (D46) |
| `order_busy` | 409 | Another write holds the order's lease (D41) |
| `request_in_progress` | 409 | The first call with this idempotency key is still running (D40) |
| `rate_limited` | 429 | The limit key's budget is spent and the call could not wait (D27) |
| `supplier_rejected` | 422 | The supplier refused the request. The body keeps the supplier's code and text |
| `supplier_unavailable` | 503 | Timeout, open breaker or auth failure before the supplier acted. Safe to retry a read |
| `ambiguous_outcome` | 502 | A write timed out and the supplier may have acted. Check the order before trying again (D18) |

## Configuration

```yaml
# huginn.yaml
listen: ":8080"
api_key: ${HUGINN_API_KEY}

storage: sqlite:///var/lib/huginn/huginn.db   # offers and orders, see D15

connections:
  - id: afklm
    adapter: afklm-ndc
    credentials:
      api_key: ${AFKLM_API_KEY}
    vault_proxy: ${VAULT_PROXY_URL}   # optional, for card payments
    restrict:                         # optional: narrows the adapter's descriptor, never widens it (D50, D54)
      operations:
        pay:
          methods: [cash]
  - id: iberia
    adapter: iberia-ndc
    credentials:
      api_key: ${IBERIA_API_KEY}
  - id: transavia
    adapter: transavia
    credentials:
      api_key: ${TRANSAVIA_API_KEY}
  - id: amadeus-gds
    adapter: amadeus-gds
    environment: test
    share_public_prices: false   # default. true: this Connection feeds and reads the shared price tier (D30)
    credentials:
      office_id: ${AMADEUS_OFFICE_ID}
      user: ${AMADEUS_USER}
      password: ${AMADEUS_PASSWORD}

routing:
  prefer: [afklm, iberia, transavia, amadeus-gds]   # direct channels, then GDS
```
