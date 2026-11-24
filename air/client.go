package air

import (
	"context"
	"iter"
)

// Client is the public Go contract: every operation Huginn offers on air
// content. The engine implements it for a Scope, and Odin builds on it.
type Client interface {
	// Search streams events as Connections answer. The last event is done, with
	// one Coverage entry per Connection. The deadline is the context's.
	Search(ctx context.Context, req SearchRequest) iter.Seq2[SearchEvent, error]
	Price(ctx context.Context, req PriceRequest) (Offer, error)
	SeatMap(ctx context.Context, req SeatMapRequest) (SeatMap, error)
	Services(ctx context.Context, req ServicesRequest) ([]Service, error)

	Book(ctx context.Context, req BookRequest) (Order, error) // instant or hold
	Pay(ctx context.Context, req PayRequest) (Order, error)   // pays and issues
	Retrieve(ctx context.Context, ref OrderRef) (Order, error)
	AddServices(ctx context.Context, req AddServicesRequest) (Order, error)

	Reshop(ctx context.Context, req ReshopRequest) ([]Offer, error) // exchange alternatives
	ReshopQuote(ctx context.Context, req ReshopQuoteRequest) (Offer, error)
	ReshopConfirm(ctx context.Context, req ReshopConfirmRequest) (Order, error)

	PassengerUpdate(ctx context.Context, req PassengerUpdateRequest) (Order, error) // passenger info change

	QuoteCancel(ctx context.Context, req CancelRequest) (CancelQuote, error)
	Cancel(ctx context.Context, req CancelRequest) (Order, error) // void, cancel or refund
}
