package huginn

import (
	"context"

	"github.com/anasdeyra/huginn/air"
)

// shortcut: the servicing methods return unsupported, they are wired in M2.

func (c *client) SeatMap(ctx context.Context, req air.SeatMapRequest) (air.SeatMap, error) {
	return intercept(ctx, c, "seat_map", req, func(context.Context) (air.SeatMap, error) {
		return air.SeatMap{}, unsupported("seat_map")
	})
}

func (c *client) Services(ctx context.Context, req air.ServicesRequest) ([]air.Service, error) {
	return intercept(ctx, c, "services", req, func(context.Context) ([]air.Service, error) {
		return nil, unsupported("services")
	})
}

func (c *client) AddServices(ctx context.Context, req air.AddServicesRequest) (air.Order, error) {
	return intercept(ctx, c, "add_services", req, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("add_services")
	})
}

func (c *client) Reshop(ctx context.Context, req air.ReshopRequest) ([]air.Offer, error) {
	return intercept(ctx, c, "reshop", req, func(context.Context) ([]air.Offer, error) {
		return nil, unsupported("reshop")
	})
}

func (c *client) ReshopQuote(ctx context.Context, req air.ReshopQuoteRequest) (air.Offer, error) {
	return intercept(ctx, c, "reshop_quote", req, func(context.Context) (air.Offer, error) {
		return air.Offer{}, unsupported("reshop_quote")
	})
}

func (c *client) ReshopConfirm(ctx context.Context, req air.ReshopConfirmRequest) (air.Order, error) {
	return intercept(ctx, c, "reshop_confirm", req, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("reshop_confirm")
	})
}

func (c *client) PassengerUpdate(ctx context.Context, req air.PassengerUpdateRequest) (air.Order, error) {
	return intercept(ctx, c, "passenger_update", req, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("passenger_update")
	})
}

func (c *client) QuoteCancel(ctx context.Context, req air.CancelRequest) (air.CancelQuote, error) {
	return intercept(ctx, c, "quote_cancel", req, func(context.Context) (air.CancelQuote, error) {
		return air.CancelQuote{}, unsupported("quote_cancel")
	})
}

func (c *client) Cancel(ctx context.Context, req air.CancelRequest) (air.Order, error) {
	return intercept(ctx, c, "cancel", req, func(context.Context) (air.Order, error) {
		return air.Order{}, unsupported("cancel")
	})
}
