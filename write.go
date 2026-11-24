package huginn

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/store"
)

const (
	idempotencyTTL = 24 * time.Hour // D40
	leaseMargin    = 10 * time.Second
	leaseCap       = 2 * time.Minute // D41
)

// outcome is what an idempotency key stores: the first call's order and error.
type outcome struct {
	Order *air.Order `json:"order,omitempty"`
	Error *air.Error `json:"error,omitempty"`
}

// writeCall is a write prepared to run: the record to lease, the descriptor
// that sets the lease length, and the supplier call.
type writeCall struct {
	leaseID string
	d       adapter.Descriptor
	run     func(context.Context) (air.Order, error)
}

// write runs one write call (Book or Pay) the way D40 and D41 require. Steps,
// in order:
//  1. With a key, BeginIdempotent. A stored outcome is returned as it was, with
//     no other step. This comes first, so a retry still gets the first call's
//     order after the offer has expired or the order has changed.
//  2. prepare loads the record and runs the refusals that need no supplier call.
//  3. Take the lease on the record. A busy record fails at once with order_busy.
//  4. Run the supplier call.
//  5. With a key, store the outcome, errors included, then release the lease.
//
// A failure in steps 2 or 3 never reached the supplier, so it aborts the key
// instead of storing it, and a retry with the same key runs again.
// hashReq is the request with its key cleared. The operation name is hashed
// with it, so one key cannot be reused across operations.
func (c *client) write(ctx context.Context, op, key string, hashReq any, prepare func(context.Context) (writeCall, error)) (air.Order, error) {
	e, owner := c.e, c.scope.Owner
	// The record of the call must survive a caller who gave up, so the store
	// writes after the supplier call ignore the caller's cancellation.
	bg := context.WithoutCancel(ctx)
	if key != "" {
		body, err := json.Marshal(hashReq)
		if err != nil {
			return air.Order{}, err
		}
		sum := sha256.Sum256(append([]byte(op+"\x00"), body...))
		stored, err := e.storage.BeginIdempotent(ctx, owner, key, sum[:], idempotencyTTL)
		switch {
		case errors.Is(err, store.ErrInProgress):
			return air.Order{}, &air.Error{Code: air.CodeRequestInProgress, Detail: "the first call with this idempotency key has not finished"}
		case errors.Is(err, store.ErrKeyReused):
			return air.Order{}, &air.Error{Code: air.CodeIdempotencyKeyReused, Detail: "this idempotency key was used with a different request"}
		case err != nil:
			return air.Order{}, err
		case stored != nil:
			return decodeOutcome(stored)
		}
	}
	abort := func(err error) (air.Order, error) {
		if key != "" {
			if aerr := e.storage.AbortIdempotent(bg, owner, key); aerr != nil {
				slog.WarnContext(ctx, "huginn: abort idempotency key", "op", op, "err", aerr)
			}
		}
		return air.Order{}, err
	}

	w, err := prepare(ctx)
	if err != nil {
		return abort(err)
	}
	release, err := e.storage.Lease(ctx, owner, w.leaseID, c.leaseUntil(ctx, w.d))
	if errors.Is(err, store.ErrBusy) {
		return abort(&air.Error{Code: air.CodeOrderBusy, Detail: "another write holds this record"})
	}
	if err != nil {
		return abort(err)
	}
	defer func() { _ = release(bg) }() // a lease that cannot be released expires by itself (D41)

	order, err := w.run(ctx)
	var ae *air.Error
	if key != "" && (err == nil || errors.As(err, &ae)) {
		out := outcome{Error: ae}
		if err == nil || order.ID != "" {
			out.Order = &order // with an error: the order reconciled beside ambiguous_outcome (D18)
		}
		b, merr := json.Marshal(out)
		if merr == nil {
			merr = e.storage.FinishIdempotent(bg, owner, key, b)
		}
		if merr != nil {
			// The key then answers request_in_progress until its TTL, which never runs the call twice.
			slog.WarnContext(ctx, "huginn: store idempotency outcome", "op", op, "err", merr)
		}
	}
	return order, err
}

func decodeOutcome(b []byte) (air.Order, error) {
	var out outcome
	if err := json.Unmarshal(b, &out); err != nil {
		return air.Order{}, err
	}
	var order air.Order
	if out.Order != nil {
		order = *out.Order
	}
	if out.Error != nil {
		return order, out.Error
	}
	return order, nil
}

// leaseUntil is the write deadline plus a margin, capped at 2 minutes (D41).
// The deadline is the earlier of the caller's and the descriptor's write timeout.
func (c *client) leaseUntil(ctx context.Context, d adapter.Descriptor) time.Time {
	now := c.e.now()
	wait := leaseCap
	if t := d.Limits.TimeoutMS; t != nil && t.Write != nil && *t.Write > 0 {
		wait = min(wait, time.Duration(*t.Write)*time.Millisecond)
	}
	if dl, ok := ctx.Deadline(); ok {
		wait = min(wait, dl.Sub(now))
	}
	return now.Add(min(max(wait, 0)+leaseMargin, leaseCap))
}
