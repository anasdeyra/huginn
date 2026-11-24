package huginn

import (
	"context"

	"github.com/anasdeyra/huginn/air"
)

// The order-flow methods are unsupported until phase 5b. Each body is one
// intercept call, so 5b replaces the func literal and nothing else.

func unsupported(what string) error {
	return &air.Error{Code: air.CodeUnsupported, Detail: what + " is not wired yet"}
}

func (c *client) Price(ctx context.Context, req air.PriceRequest) (air.Offer, error) {
	return intercept(ctx, c, "price", req, func(context.Context) (air.Offer, error) {
		return air.Offer{}, unsupported("price")
	})
}

func (c *client) Book(ctx context.Context, req air.BookRequest) (air.Order, error) {
	return intercept(ctx, c, "book", req, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("book")
	})
}

func (c *client) Pay(ctx context.Context, req air.PayRequest) (air.Order, error) {
	return intercept(ctx, c, "pay", req, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("pay")
	})
}

func (c *client) Retrieve(ctx context.Context, ref air.OrderRef) (air.Order, error) {
	return intercept(ctx, c, "retrieve", ref, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("retrieve")
	})
}
