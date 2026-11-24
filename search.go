package huginn

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"iter"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/transport"
	"github.com/anasdeyra/huginn/store"
)

// defaultOfferTTL is the expiry the engine gives an offer whose supplier
// states none, so the caller sees when Huginn will refuse it.
const defaultOfferTTL = 20 * time.Minute

// msg is what a Connection goroutine sends the consuming goroutine: an event,
// or, when cov is set, its final coverage (and no event).
type msg struct {
	i   int
	ev  air.SearchEvent
	cov *air.Coverage
}

// plan is one Connection's part of a search after the refusal checks.
type plan struct {
	ref   ConnectionRef
	local []string // filters the engine applies (D58)
}

// search runs the whole search. It validates, refuses per Connection, fans out
// one goroutine per remaining Connection and streams their events until done.
// It returns only after every goroutine has finished (D13, D58).
func (c *client) search(ctx context.Context, req air.SearchRequest) iter.Seq2[air.SearchEvent, error] {
	return func(yield func(air.SearchEvent, error) bool) {
		if err := req.Validate(); err != nil {
			yield(air.SearchEvent{}, err)
			return
		}
		req.Passengers = slices.Clone(req.Passengers)
		refs := map[string]bool{}
		for i := range req.Passengers {
			if req.Passengers[i].Ref == "" {
				req.Passengers[i].Ref = "P" + strconv.Itoa(i+1)
			}
			if refs[req.Passengers[i].Ref] {
				yield(air.SearchEvent{}, &air.Error{Code: air.CodeInvalidRequest,
					Detail: "passenger ref " + req.Passengers[i].Ref + " is used twice: set every ref, or none"})
				return
			}
			refs[req.Passengers[i].Ref] = true
		}

		conns := c.scope.Connections
		cov := make([]air.Coverage, len(conns))
		plans := make([]*plan, len(conns))
		var refusals []air.SearchEvent
		for i, ref := range conns {
			cov[i] = air.Coverage{ConnectionID: ref.ID, Source: air.SourceLive}
			p, status := c.plan(ctx, ref, req)
			if p == nil {
				cov[i].Status = status
				refusals = append(refusals, failedEvent(cov[i]))
				continue
			}
			plans[i] = p
			cov[i].FilteredLocally = p.local
		}

		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		ch := make(chan msg)
		var wg sync.WaitGroup
		running := 0
		for i, p := range plans {
			if p == nil {
				continue
			}
			running++
			wg.Add(1)
			go func() {
				defer wg.Done()
				c.shop(ctx, i, p, req, cov[i], ch)
			}()
		}
		// Every exit path below waits for the goroutines, so none outlives the iterator.
		defer wg.Wait()

		stopped := false
		emit := func(ev air.SearchEvent) {
			if !stopped && !yield(ev, nil) {
				stopped = true
				cancel() // the goroutines unblock and finish, we keep draining ch
			}
		}
		for _, ev := range refusals {
			emit(ev)
		}
		for running > 0 {
			m := <-ch
			switch {
			case m.cov != nil:
				cov[m.i] = *m.cov
				running--
			default:
				emit(m.ev)
			}
		}
		emit(air.SearchEvent{Kind: air.EventDone, Coverage: cov})
	}
}

func failedEvent(cov air.Coverage) air.SearchEvent {
	return air.SearchEvent{Kind: air.EventConnectionFailed, ConnectionID: cov.ConnectionID, Coverage: []air.Coverage{cov}}
}

// plan applies the refusals that need no supplier call. It returns a nil plan
// and the coverage status when the Connection is refused.
func (c *client) plan(ctx context.Context, ref ConnectionRef, req air.SearchRequest) (*plan, air.CoverageStatus) {
	_, d, err := c.e.resolve(ctx, ref)
	if err != nil {
		return nil, air.StatusFailed // an unknown adapter, a bad Restrict or a Storage error
	}
	shop, ok := d.Shop(adapter.StateShop)
	if !ok || !fits(shop, req) {
		return nil, air.StatusUnsupported
	}
	for _, cc := range req.CorporateCodes {
		if cc.ConnectionID == ref.ID {
			// shortcut: corporate codes are deferred (D37), upgrade when an adapter needs one.
			// Searching without the code would show public fares as the company's deal.
			return nil, air.StatusCorporateUnsupported
		}
	}
	p := &plan{ref: ref}
	for _, f := range []struct {
		name string
		used bool
	}{{"cabin", req.Cabin != ""}, {"carriers", len(req.Carriers) > 0}, {"direct_only", req.DirectOnly}} {
		if f.used && !slices.Contains(shop.Filters, f.name) {
			p.local = append(p.local, f.name)
		}
	}
	return p, ""
}

// fits reports whether the request is inside what shop declares. A setting
// the descriptor leaves out is unknown, and the request passes (D61).
func fits(s adapter.ShopSettings, req air.SearchRequest) bool {
	if len(s.TripTypes) > 0 && !slices.Contains(s.TripTypes, tripType(req.Slices)) {
		return false
	}
	if s.MaxSlices != nil && len(req.Slices) > *s.MaxSlices {
		return false
	}
	if s.MaxPassengers != nil && len(req.Passengers) > *s.MaxPassengers {
		return false
	}
	if len(s.PassengerTypes) > 0 {
		for _, p := range req.Passengers {
			if !slices.Contains(s.PassengerTypes, p.Type) {
				return false
			}
		}
	}
	return true
}

// tripType names the trip: one slice is one_way, two slices where the second
// reverses the first is return, anything else is multi_city (D58).
func tripType(s []air.Slice) string {
	switch {
	case len(s) == 1:
		return "one_way"
	case len(s) == 2 && s[1].Origin == s[0].Destination && s[1].Destination == s[0].Origin:
		return "return"
	}
	return "multi_city"
}

// shop runs one Connection's shop and sends its events, then its final
// coverage. It always sends the final message, and sends it last.
func (c *client) shop(ctx context.Context, i int, p *plan, req air.SearchRequest, cov air.Coverage, ch chan<- msg) {
	start := time.Now()
	err := c.shopBatches(ctx, i, p, req, &cov, ch)
	cov.Latency = time.Since(start)
	cov.Status = air.StatusOK
	if err != nil {
		cov.Status = c.status(ctx, p.ref.ID, err)
		ch <- msg{i: i, ev: failedEvent(cov)} // the consumer loop drains ch until every goroutine's final message
	}
	ch <- msg{i: i, cov: &cov}
}

// status maps an error to a coverage status. An auth failure also drops the
// Connection's cached credentials, so the next call fetches them again (D25).
func (c *client) status(ctx context.Context, id string, err error) air.CoverageStatus {
	switch {
	case errors.Is(err, adapter.ErrAuth):
		c.e.drop(id)
		return air.StatusAuthFailed
	case errors.Is(err, transport.ErrRateLimited):
		return air.StatusRateLimited
	case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
		return air.StatusTimeout
	}
	return air.StatusFailed
}

func (c *client) shopBatches(ctx context.Context, i int, p *plan, req air.SearchRequest, cov *air.Coverage, ch chan<- msg) error {
	rt, err := c.e.open(ctx, p.ref)
	if err != nil {
		return err
	}
	shopper := rt.adapter.(adapter.Shopper) // adapter.Check guarantees it for a descriptor that declares shop
	callCtx, done := callContext(ctx, rt.conn.Descriptor, "search", transport.Shopping)
	defer done()

	for batch, err := range shopper.Shop(callCtx, rt.conn, req) {
		if err != nil {
			return err
		}
		offers, err := c.prepare(callCtx, rt.conn.Descriptor.Hash(), p, req, batch)
		if err != nil {
			return err
		}
		if len(offers) == 0 {
			continue
		}
		ch <- msg{i: i, ev: air.SearchEvent{Kind: air.EventOffers, ConnectionID: p.ref.ID, Offers: offers}}
		cov.Offers += len(offers)
	}
	return nil
}

// prepare turns one supplier batch into the offers to emit: it stamps them,
// applies the filters the engine owes, runs the offer processors and stores
// what is left with one PutOffers call.
func (c *client) prepare(ctx context.Context, hash string, p *plan, req air.SearchRequest, batch []adapter.OfferState) ([]air.Offer, error) {
	now := c.e.now()
	byID := make(map[string][]byte, len(batch))
	offers := make([]air.Offer, 0, len(batch))
	for _, os := range batch {
		o := os.Offer
		if !keep(o, req, p.local) {
			continue
		}
		o.ID = rand.Text()
		o.ConnectionID = p.ref.ID
		o.DescriptorHash = hash
		if o.ExpiresAt.IsZero() {
			o.ExpiresAt = now.Add(defaultOfferTTL)
		}
		byID[o.ID] = os.State
		offers = append(offers, o)
	}
	for _, proc := range c.e.processors {
		offers = proc.Process(ctx, c.scope, offers)
	}

	recs := make([]store.OfferRecord, 0, len(offers))
	kept := offers[:0:0]
	for _, o := range offers {
		state, ok := byID[o.ID]
		if !ok {
			continue // a processor may filter and sort, never invent an offer that cannot be booked (D49)
		}
		body, err := json.Marshal(o)
		if err != nil {
			return nil, err
		}
		recs = append(recs, store.OfferRecord{
			Owner: c.scope.Owner, ID: o.ID, ConnectionID: o.ConnectionID,
			ExpiresAt: o.ExpiresAt, Body: body, SupplierState: state,
		})
		kept = append(kept, o)
	}
	if len(recs) == 0 {
		return nil, nil
	}
	if err := c.e.storage.PutOffers(ctx, recs); err != nil {
		return nil, err
	}
	return kept, nil
}
