package huginn

import (
	"context"
	"iter"

	"github.com/anasdeyra/huginn/air"
)

// client is the air.Client For returns: an Engine plus the Scope of one call.
type client struct {
	e     *Engine
	scope Scope
}

// ref returns the Scope's Connection with the given ID.
func (c *client) ref(id string) (ConnectionRef, bool) {
	for _, r := range c.scope.Connections {
		if r.ID == id {
			return r, true
		}
	}
	return ConnectionRef{}, false
}

// intercept runs f inside the engine's interceptors, outermost first. Every
// air.Client method goes through it, so an interceptor sees them all.
func intercept[T any](ctx context.Context, c *client, op string, req any, f func(context.Context) (T, error)) (T, error) {
	next := func(ctx context.Context) (any, error) { return f(ctx) }
	for i := len(c.e.interceptors) - 1; i >= 0; i-- {
		ic, inner := c.e.interceptors[i], next
		next = func(ctx context.Context) (any, error) {
			return ic(ctx, Call{Operation: op, Scope: c.scope, Request: req}, inner)
		}
	}
	v, err := next(ctx)
	out, _ := v.(T) // an interceptor that returns another type, or nil, yields the zero value
	return out, err
}

// Search streams the offers of every Connection in the Scope. See search.go.
func (c *client) Search(ctx context.Context, req air.SearchRequest) iter.Seq2[air.SearchEvent, error] {
	return func(yield func(air.SearchEvent, error) bool) {
		stopped := false
		_, err := intercept(ctx, c, "search", req, func(ctx context.Context) (any, error) {
			if stopped {
				return nil, nil
			}
			for ev, err := range c.search(ctx, req) {
				if !yield(ev, err) {
					stopped = true
					break
				}
			}
			return nil, nil
		})
		if err != nil && !stopped {
			yield(air.SearchEvent{}, err)
		}
	}
}
