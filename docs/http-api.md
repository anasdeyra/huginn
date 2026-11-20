# HTTP server

`huginn serve` makes the Go library usable from any language. It is deliberately thin: one tenant, one API key, and one endpoint per `air.Client` method. Odin's public API is a separate, richer design.

## Endpoints

| Method | Path | `air.Client` method |
|---|---|---|
| POST | `/v1/search` | `Search` |
| POST | `/v1/offers/{id}/price` | `Price` |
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
  "deadline_ms": 6000
}
```

- With `Accept: application/json`, the server waits until every connection answers or the deadline passes. It returns the offers plus a `coverage` block per connection.
- With `Accept: text/event-stream`, it streams `offers`, `merge`, `connection_failed` and `done` events as connections answer.

## Conventions

- **Errors** follow RFC 9457 problem details with a stable `code`, such as `offer_expired`, `price_changed` or `ambiguous_outcome`.
- **Idempotency.** Book, pay, reshop confirm, passenger update and cancel accept an `Idempotency-Key` header. Keys are kept in the store.
- **Money** is `{"amount": 12345, "currency": "EUR"}` in minor units.
- **Contract.** `httpapi/openapi.yaml` is checked in and tested against the server in CI.

## Configuration

```yaml
# huginn.yaml
listen: ":8080"
api_key: ${HUGINN_API_KEY}

storage:                    # engine not decided yet, see decisions.md
  orders: sqlite:///var/lib/huginn/huginn.db
  offers: redis://localhost:6379/0

connections:
  - id: afklm
    adapter: afklm-ndc
    credentials:
      api_key: ${AFKLM_API_KEY}
    vault_proxy: ${VAULT_PROXY_URL}   # optional, for card payments
  - id: amadeus-ndcx
    adapter: amadeus-ndcx
    environment: test
    credentials:
      office_id: ${AMADEUS_OFFICE_ID}
      user: ${AMADEUS_USER}
      password: ${AMADEUS_PASSWORD}
  - id: amadeus-gds
    adapter: amadeus-gds
    environment: test
    credentials:
      office_id: ${AMADEUS_OFFICE_ID}
      user: ${AMADEUS_USER}
      password: ${AMADEUS_PASSWORD}

routing:
  prefer: [afklm, amadeus-ndcx, amadeus-gds]   # direct NDC, then NDC[X], then GDS
```
