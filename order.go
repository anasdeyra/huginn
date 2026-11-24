package huginn

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/transport"
	"github.com/anasdeyra/huginn/store"
)

// reconcileReadTimeout bounds the retrieve after a pay timeout when the
// descriptor states no read timeout.
const reconcileReadTimeout = 30 * time.Second

func unsupported(what string) error {
	return &air.Error{Code: air.CodeUnsupported, Detail: what + " is not wired yet"}
}

// refuse is an unsupported error with a reason, for a request the descriptor rules out.
func refuse(reason string) error { return &air.Error{Code: air.CodeUnsupported, Detail: reason} }

func notFound(what string) error {
	return &air.Error{Code: air.CodeNotFound, Detail: what + " not found"}
}

// loadOffer reads an offer by the Scope's Owner and the Connection it belongs to.
// An offer on a Connection outside the Scope is not found (D28).
func (c *client) loadOffer(ctx context.Context, id string) (store.OfferRecord, air.Offer, ConnectionRef, error) {
	rec, err := c.e.storage.GetOffer(ctx, c.scope.Owner, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return rec, air.Offer{}, ConnectionRef{}, notFound("offer")
	case errors.Is(err, store.ErrExpired):
		return rec, air.Offer{}, ConnectionRef{}, &air.Error{Code: air.CodeOfferExpired, Detail: "the offer has expired: search again"}
	case err != nil:
		return rec, air.Offer{}, ConnectionRef{}, err
	}
	ref, ok := c.ref(rec.ConnectionID)
	if !ok {
		return rec, air.Offer{}, ConnectionRef{}, notFound("offer")
	}
	var o air.Offer
	if err := json.Unmarshal(rec.Body, &o); err != nil {
		return rec, o, ref, err
	}
	return rec, o, ref, nil
}

// loadOrder is loadOffer for orders.
func (c *client) loadOrder(ctx context.Context, id string) (store.OrderRecord, air.Order, ConnectionRef, error) {
	rec, err := c.e.storage.GetOrder(ctx, c.scope.Owner, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return rec, air.Order{}, ConnectionRef{}, notFound("order")
	case err != nil:
		return rec, air.Order{}, ConnectionRef{}, err
	}
	ref, ok := c.ref(rec.ConnectionID)
	if !ok {
		return rec, air.Order{}, ConnectionRef{}, notFound("order")
	}
	var o air.Order
	if err := json.Unmarshal(rec.Body, &o); err != nil {
		return rec, o, ref, err
	}
	return rec, o, ref, nil
}

// saveOrder writes an order with its supplier state. The Connection ID,
// supplier reference and status are copied out as index fields (D45).
func (c *client) saveOrder(ctx context.Context, o air.Order, state []byte) error {
	body, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return c.e.storage.PutOrder(ctx, store.OrderRecord{
		Owner: c.scope.Owner, ID: o.ID, ConnectionID: o.ConnectionID,
		SupplierRef: o.SupplierRef, Status: string(o.Status), Body: body, SupplierState: state,
	})
}

// settle completes an order the adapter returned: derives a missing status
// (D42), fills the fare fields from src (D31), and stores it. The caller sets
// ID, Connection ID and descriptor hash first.
func (c *client) settle(ctx context.Context, o air.Order, state []byte, src fareSource) (air.Order, error) {
	if o.Status == "" {
		o.Status = air.DeriveOrderStatus(o.Items)
	}
	copyFares(o.Items, src)
	if err := c.saveOrder(ctx, o, state); err != nil {
		return air.Order{}, err
	}
	return o, nil
}

// settleStored settles what the adapter returned for an order already stored:
// the order keeps its identity, descriptor hash and, if the adapter states
// none, its supplier reference.
func (c *client) settleStored(ctx context.Context, stored air.Order, os adapter.OrderState) (air.Order, error) {
	o := os.Order
	o.ID, o.ConnectionID, o.DescriptorHash = stored.ID, stored.ConnectionID, stored.DescriptorHash
	if o.SupplierRef == "" {
		o.SupplierRef = stored.SupplierRef
	}
	return c.settle(ctx, o, os.State, orderFares(stored))
}

// payMethod refuses a payment kind outside a declared, non-empty pay.methods (D61).
func payMethod(m []string, p *air.Payment) error {
	if p != nil && len(m) > 0 && !slices.Contains(m, string(p.Kind)) {
		return refuse("payment kind " + string(p.Kind) + " is not accepted by this connection")
	}
	return nil
}

// Price reprices an offer on its supplier. The result is a new offer with a new
// ID, and the old one stays as it was, because offers are immutable. See D46 for
// the price guard, which Price does not use: it moves no money.
func (c *client) Price(ctx context.Context, req air.PriceRequest) (air.Offer, error) {
	return intercept(ctx, c, "price", req, func(ctx context.Context) (air.Offer, error) {
		if req.Shared != nil {
			// shortcut: the shared price tier is deferred (D30, D51), upgrade in M3.
			return air.Offer{}, refuse("shared prices are not supported yet")
		}
		if req.OfferID == "" {
			return air.Offer{}, &air.Error{Code: air.CodeInvalidRequest, Detail: "offer_id is required"}
		}
		rec, old, ref, err := c.loadOffer(ctx, req.OfferID)
		if err != nil {
			return air.Offer{}, err
		}
		rt, err := c.e.open(ctx, ref)
		if err != nil {
			return air.Offer{}, err
		}
		d := rt.conn.Descriptor
		if !d.Offered(adapter.OpPrice, adapter.StateShop) {
			return air.Offer{}, refuse("price is not offered by this connection")
		}
		callCtx, done := callContext(ctx, d, "price", transport.Shopping)
		defer done()
		os, err := rt.adapter.(adapter.Shopper).Price(callCtx, rt.conn, adapter.OfferState{Offer: old, State: rec.SupplierState})
		if err != nil {
			return air.Offer{}, c.callErr(err, ref.ID, false, true)
		}
		o := os.Offer
		o.ID, o.ConnectionID, o.DescriptorHash = rand.Text(), ref.ID, d.Hash()
		if o.ExpiresAt.IsZero() {
			o.ExpiresAt = c.e.now().Add(defaultOfferTTL)
		}
		body, err := json.Marshal(o)
		if err != nil {
			return air.Offer{}, err
		}
		err = c.e.storage.PutOffers(ctx, []store.OfferRecord{{
			Owner: c.scope.Owner, ID: o.ID, ConnectionID: o.ConnectionID,
			ExpiresAt: o.ExpiresAt, Body: body, SupplierState: os.State,
		}})
		return o, err
	})
}

// Book creates an order from an offer, held or instant (D18, D40, D41, D57).
// Every refusal that needs no supplier call comes first. A timeout gives
// ambiguous_outcome with no lookup and no retry, because no order ID exists yet.
func (c *client) Book(ctx context.Context, req air.BookRequest) (air.Order, error) {
	return intercept(ctx, c, "book", req, func(ctx context.Context) (air.Order, error) {
		if err := req.Validate(); err != nil {
			return air.Order{}, err
		}
		hashReq := req
		hashReq.IdempotencyKey = ""
		return c.write(ctx, "book", req.IdempotencyKey, hashReq, func(ctx context.Context) (writeCall, error) {
			rec, offer, ref, err := c.loadOffer(ctx, req.OfferID)
			if err != nil {
				return writeCall{}, err
			}
			rt, err := c.e.open(ctx, ref)
			if err != nil {
				return writeCall{}, err
			}
			d := rt.conn.Descriptor
			bs, ok := d.Book(adapter.StateShop)
			switch {
			case !ok:
				return writeCall{}, refuse("book is not offered by this connection")
			case req.Hold && bs.Hold != nil && !*bs.Hold:
				return writeCall{}, refuse("this connection does not hold orders: book with payment")
			case bs.Payment == "with-book" && req.Hold:
				return writeCall{}, refuse("this connection books and pays in one call and has no hold")
			case bs.Payment == "with-book" && req.ExpectedTotal != nil:
				return writeCall{}, refuse("expected_total cannot be checked on a connection that books and pays in one call (D57)")
			}
			if d.Operations.Pay != nil {
				if err := payMethod(d.Operations.Pay.Methods, req.Payment); err != nil {
					return writeCall{}, err
				}
			}
			return writeCall{leaseID: req.OfferID, d: d, run: func(ctx context.Context) (air.Order, error) {
				callCtx, done := callContext(ctx, d, "book", transport.Write)
				defer done()
				os, err := rt.adapter.(adapter.Booker).Book(callCtx, rt.conn, adapter.OfferState{Offer: offer, State: rec.SupplierState}, req)
				if err != nil {
					return air.Order{}, c.callErr(err, ref.ID, true, true)
				}
				o := os.Order
				o.ID, o.ConnectionID, o.DescriptorHash = rand.Text(), ref.ID, d.Hash()
				o, err = c.settle(context.WithoutCancel(ctx), o, os.State, offerFares(offer))
				if err != nil {
					// The supplier holds the order but Huginn could not record it.
					return air.Order{}, &air.Error{Code: air.CodeAmbiguousOutcome, Detail: "the order was booked but could not be stored: " + err.Error()}
				}
				return o, nil
			}}, nil
		})
	})
}

// Pay pays and issues an order (D18, D40, D41). After a timeout it retrieves the
// order and returns it together with ambiguous_outcome.
func (c *client) Pay(ctx context.Context, req air.PayRequest) (air.Order, error) {
	return intercept(ctx, c, "pay", req, func(ctx context.Context) (air.Order, error) {
		if err := req.Validate(); err != nil {
			return air.Order{}, err
		}
		hashReq := req
		hashReq.IdempotencyKey = ""
		return c.write(ctx, "pay", req.IdempotencyKey, hashReq, func(ctx context.Context) (writeCall, error) {
			rec, stored, ref, err := c.loadOrder(ctx, req.OrderID)
			if err != nil {
				return writeCall{}, err
			}
			rt, err := c.e.open(ctx, ref)
			if err != nil {
				return writeCall{}, err
			}
			d := rt.conn.Descriptor
			var state adapter.State
			switch stored.Status {
			case air.OrderOnHold, air.OrderUnknown:
				// An unknown status is not guessed closed: the supplier decides (D42, D43).
				state = adapter.StateHeld
			case air.OrderIssued:
				state = adapter.StateIssued
			default:
				return writeCall{}, refuse("an order that is " + string(stored.Status) + " cannot be paid")
			}
			ps, ok := d.Pay(state)
			if !ok {
				return writeCall{}, refuse("pay is not offered by this connection for an order that is " + string(stored.Status))
			}
			if err := payMethod(ps.Methods, &req.Payment); err != nil {
				return writeCall{}, err
			}
			return writeCall{leaseID: req.OrderID, d: d, run: func(ctx context.Context) (air.Order, error) {
				callCtx, done := callContext(ctx, d, "pay", transport.Write)
				defer done()
				os, err := rt.adapter.(adapter.Booker).Pay(callCtx, rt.conn, adapter.OrderState{Order: stored, State: rec.SupplierState}, req)
				if err != nil {
					err = c.callErr(err, ref.ID, true, false)
					var ae *air.Error
					if errors.As(err, &ae) && ae.Code == air.CodeAmbiguousOutcome {
						return c.reconcile(ctx, rt, ref, rec, stored), err
					}
					return air.Order{}, err
				}
				o, err := c.settleStored(context.WithoutCancel(ctx), stored, os)
				if err != nil {
					return air.Order{}, &air.Error{Code: air.CodeAmbiguousOutcome, Detail: "the order was paid but could not be stored: " + err.Error()}
				}
				return o, nil
			}}, nil
		})
	})
}

// reconcile retrieves an order right after an ambiguous write, on a context
// that outlives the caller's, and stores the result (D18). It returns the zero
// order when the retrieve fails too.
func (c *client) reconcile(ctx context.Context, rt connRuntime, ref ConnectionRef, rec store.OrderRecord, stored air.Order) air.Order {
	ctx = context.WithoutCancel(ctx)
	if t := rt.conn.Descriptor.Limits.TimeoutMS; t == nil || t.Read == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, reconcileReadTimeout)
		defer cancel()
	}
	o, err := c.retrieve(ctx, rt, ref, rec, stored)
	if err != nil {
		return air.Order{}
	}
	return o
}

// retrieve asks the supplier for an order's current state and stores it. It is
// an order read: retried by the transport, never leased (D29).
func (c *client) retrieve(ctx context.Context, rt connRuntime, ref ConnectionRef, rec store.OrderRecord, stored air.Order) (air.Order, error) {
	callCtx, done := callContext(ctx, rt.conn.Descriptor, "retrieve", transport.OrderRead)
	defer done()
	os, err := rt.adapter.(adapter.Booker).Retrieve(callCtx, rt.conn, adapter.OrderState{Order: stored, State: rec.SupplierState})
	if err != nil {
		return air.Order{}, c.callErr(err, ref.ID, false, false)
	}
	return c.settleStored(ctx, stored, os)
}

// Retrieve refreshes an order from its supplier (D31, D42).
func (c *client) Retrieve(ctx context.Context, ref air.OrderRef) (air.Order, error) {
	return intercept(ctx, c, "retrieve", ref, func(ctx context.Context) (air.Order, error) {
		if ref.OrderID == "" {
			return air.Order{}, &air.Error{Code: air.CodeInvalidRequest, Detail: "order_id is required"}
		}
		rec, stored, cref, err := c.loadOrder(ctx, ref.OrderID)
		if err != nil {
			return air.Order{}, err
		}
		rt, err := c.e.open(ctx, cref)
		if err != nil {
			return air.Order{}, err
		}
		if rt.conn.Descriptor.Operations.Retrieve == nil {
			return air.Order{}, refuse("retrieve is not offered by this connection")
		}
		return c.retrieve(ctx, rt, cref, rec, stored)
	})
}
