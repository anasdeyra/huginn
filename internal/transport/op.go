// Package transport builds the HTTP client every Connection gets: per limit
// key rate limiting with priority, retries on reads only, redacted recording
// and replay. Adapters receive the resulting client and never see the stack.
package transport

import "context"

// Kind classifies an operation for retries and limiter priority.
type Kind int

// Kinds are numbered from 1 so the zero value is not a read: anything
// unclassified is treated as a write and is never retried (D18).
const (
	// Shopping covers search, price, seat map and services. Retried, low priority.
	Shopping Kind = iota + 1
	// OrderRead covers retrieve. Retried, high priority (D27).
	OrderRead
	// Write covers book, pay, change and cancel. Never retried, high priority (D18, D27).
	Write
)

func (k Kind) retryable() bool { return k == Shopping || k == OrderRead }

func (k Kind) priority() Priority {
	if k == Shopping {
		return PriorityLow
	}
	return PriorityHigh
}

// Op names the engine operation behind an HTTP request.
type Op struct {
	Name string
	Kind Kind
}

type opKey struct{}

// WithOp returns a context carrying op. The engine sets it before calling an adapter.
func WithOp(ctx context.Context, op Op) context.Context {
	return context.WithValue(ctx, opKey{}, op)
}

// OpFrom returns the operation in ctx. With none it returns a Write, the
// safest reading: no retry, high priority.
func OpFrom(ctx context.Context) Op {
	if op, ok := ctx.Value(opKey{}).(Op); ok && op.Kind != 0 {
		return op
	}
	return Op{Kind: Write}
}
