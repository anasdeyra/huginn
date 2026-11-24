<img src="assets/icon.svg" width="64" height="64" alt="">

# Huginn

Open-source airline content aggregator in Go. One canonical air model over NDC and GDS channels, from search to ticketing, seats, changes and refunds.

> **Status:** design phase, no code yet.
> **Module:** `github.com/anasdeyra/huginn`.
> **License:** Apache-2.0.

Huginn is named after Odin's raven, which flies over the world and brings back what it sees. It is the open-source core of **Odin**, a commercial reservation platform that adds multi-product baskets, multi-tenancy, markup, webhooks and operations on top of it.

## What it does

- Searches several airline channels in parallel and streams normalised offers.
- Prices, books (instant or hold), pays and issues tickets.
- Sells seats and ancillaries before and after booking.
- Cancels, voids, refunds and exchanges.
- Reads each supplier's declared capabilities instead of hardcoding them.

## Two ways to use it

- **Go library.** Import `huginn/air` and call one `air.Client` for every channel.
- **HTTP server.** Run `huginn serve` and call a small JSON API from any language.

## Docs

| Doc | Contents |
|---|---|
| [Vision & scope](docs/vision.md) | Why Huginn exists, v1 scope, Huginn vs Odin, principles, milestones |
| [Architecture](docs/architecture.md) | Components, flows, extension points, performance |
| [Domain model](docs/domain-model.md) | Canonical air model and lifecycles |
| [Adapters](docs/adapters.md) | Adapter contract, capability descriptors, conformance |
| [HTTP server](docs/http-api.md) | The standalone server's API and config |
| [Decisions](docs/decisions.md) | Decision log and open questions |
| [Glossary](CONTEXT.md) | Scope, Owner, Connection, access credential, point of sale |
