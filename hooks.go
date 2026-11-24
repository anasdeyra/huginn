package huginn

import (
	"context"
	"net/http"

	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/transport"
)

// Limiter spends the request budget of a limit key (D26). The default is in
// memory. Odin plugs in a shared one.
type Limiter = transport.Limiter

// Priority orders waiting limiter callers: writes and order reads go first (D27).
type Priority = transport.Priority

// Limiter priorities.
const (
	PriorityLow  = transport.PriorityLow
	PriorityHigh = transport.PriorityHigh
)

// ErrRateLimited is what a Limiter returns when the call's deadline passes
// before a request slot frees up. A search reports it as coverage rate_limited (D27).
var ErrRateLimited = transport.ErrRateLimited

// ExchangeRecorder receives each supplier exchange, already redacted.
type ExchangeRecorder = transport.ExchangeRecorder

// Exchange is one recorded supplier request and response.
type Exchange = transport.Exchange

// Transport returns the RoundTripper for a Connection, for example one that
// sends card payments through a PCI vault proxy. Nil, or a nil result, means
// direct HTTPS.
type Transport func(connectionID string) http.RoundTripper

// Interceptor wraps every air.Client call, like HTTP middleware. The first
// one registered is outermost. It may change the context passed to next,
// return without calling next, or replace the result. next returns the
// method's result as `any`: for Search it runs the whole search, yielding
// events to the consumer as they arrive, and returns nil.
type Interceptor func(ctx context.Context, call Call, next func(context.Context) (any, error)) (any, error)

// Call describes the air.Client call an Interceptor sees.
type Call struct {
	Operation string // search, price, book, pay, retrieve…
	Scope     Scope
	Request   any // the method's request value
}

// OfferProcessor filters and sorts the offers of a search for a Scope, after
// the engine's own local filters. It must never change an amount (D49).
type OfferProcessor interface {
	Process(ctx context.Context, scope Scope, offers []air.Offer) []air.Offer
}
