// Package adaptertest is a scriptable fake adapter for engine tests and
// benchmarks. The zero Fake works: it declares every order-flow operation,
// generates realistic return-trip offers and keeps no state of its own besides
// call counters. Replace one operation with a function field, or make any
// operation slow, failing or blocking with Script.
package adaptertest

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"strconv"
	"sync"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// stateVersion is the format version of the fake's state blobs (D44).
const stateVersion = 1

// DefaultName is the adapter name of a Fake that sets none.
const DefaultName = "fake"

// DefaultDescriptor returns the descriptor YAML a Fake ships for the adapter
// called name. It declares shop, price, book with hold, pay and retrieve, and
// lists no shop filter, so the engine applies cabin, carriers and direct_only
// itself (D58).
func DefaultDescriptor(name string) []byte {
	return []byte(`adapter: ` + name + `
schema: 1
operations:
  shop:
    trip_types: [one_way, return, multi_city]
    max_passengers: 9
    passenger_types: [ADT, CHD, INF]
  price: {guarantee: until-deadline}
  book: {hold: true, payment: separate}
  pay: {methods: [cash, card]}
  retrieve: {}
content:
  fare_families: true
  fare_types: [published]
`)
}

// Behavior scripts what happens at the start of an operation, before the
// operation's own logic. Delay runs first, then Block, then Err.
type Behavior struct {
	Delay time.Duration // wait this long, or until the context ends
	Block bool          // wait until the context ends, then return its error
	Err   error         // fail with this error
}

// Fake is a scriptable adapter that implements adapter.Shopper and
// adapter.Booker. Set its exported fields before use. A Fake is safe for
// concurrent use once configured.
type Fake struct {
	// AdapterName is the adapter name. Empty means DefaultName.
	AdapterName string
	// YAML is the descriptor. Empty means DefaultDescriptor(Name()). Replace
	// it to drop operations or declare filters.
	YAML []byte
	// Offers is how many offers the default Shop yields in its one batch.
	// Zero means 3.
	Offers int

	// ShopFunc, PriceFunc, BookFunc, PayFunc and RetrieveFunc replace an
	// operation's default. Scripted behavior and call counting still run first.
	ShopFunc     func(ctx context.Context, c adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error]
	PriceFunc    func(ctx context.Context, c adapter.Conn, offer adapter.OfferState) (adapter.OfferState, error)
	BookFunc     func(ctx context.Context, c adapter.Conn, offer adapter.OfferState, req air.BookRequest) (adapter.OrderState, error)
	PayFunc      func(ctx context.Context, c adapter.Conn, order adapter.OrderState, req air.PayRequest) (adapter.OrderState, error)
	RetrieveFunc func(ctx context.Context, c adapter.Conn, order adapter.OrderState) (adapter.OrderState, error)

	mu       sync.Mutex
	calls    map[adapter.Operation]int
	behavior map[adapter.Operation]Behavior
	orders   int
	conns    []adapter.Conn // the Conn of every call, in order
}

var (
	_ adapter.Adapter = (*Fake)(nil)
	_ adapter.Shopper = (*Fake)(nil)
	_ adapter.Booker  = (*Fake)(nil)
)

// Name returns AdapterName, or DefaultName when empty.
func (f *Fake) Name() string {
	if f.AdapterName == "" {
		return DefaultName
	}
	return f.AdapterName
}

// Descriptor returns YAML, or the default descriptor when empty.
func (f *Fake) Descriptor() []byte {
	if len(f.YAML) == 0 {
		return DefaultDescriptor(f.Name())
	}
	return f.YAML
}

// Script sets the behavior of op, replacing any earlier one. Behavior{} clears it.
func (f *Fake) Script(op adapter.Operation, b Behavior) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.behavior == nil {
		f.behavior = map[adapter.Operation]Behavior{}
	}
	f.behavior[op] = b
}

// Calls returns how many times op has been called. A Shop call counts when its
// iterator starts.
func (f *Fake) Calls(op adapter.Operation) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[op]
}

// Conns returns the adapter.Conn of every call so far, in call order, so a
// test can check the credentials and descriptor the engine passed.
func (f *Fake) Conns() []adapter.Conn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]adapter.Conn(nil), f.conns...)
}

// enter counts the call and applies its scripted behavior.
func (f *Fake) enter(ctx context.Context, op adapter.Operation, c adapter.Conn) error {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[adapter.Operation]int{}
	}
	f.calls[op]++
	f.conns = append(f.conns, c)
	b := f.behavior[op]
	f.mu.Unlock()

	if b.Delay > 0 {
		t := time.NewTimer(b.Delay)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if b.Block {
		<-ctx.Done()
		return ctx.Err()
	}
	return b.Err
}

// Shop yields one batch of Offers generated offers, or what ShopFunc yields.
func (f *Fake) Shop(ctx context.Context, c adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
	return func(yield func([]adapter.OfferState, error) bool) {
		if err := f.enter(ctx, adapter.OpShop, c); err != nil {
			yield(nil, err)
			return
		}
		if f.ShopFunc != nil {
			for b, err := range f.ShopFunc(ctx, c, req) {
				if !yield(b, err) {
					return
				}
			}
			return
		}
		n := f.Offers
		if n == 0 {
			n = 3
		}
		batch := make([]adapter.OfferState, n)
		for i := range batch {
			batch[i] = f.Offer(req, i)
		}
		yield(batch, nil)
	}
}

// Price returns the offer unchanged, or what PriceFunc returns.
func (f *Fake) Price(ctx context.Context, c adapter.Conn, offer adapter.OfferState) (adapter.OfferState, error) {
	if err := f.enter(ctx, adapter.OpPrice, c); err != nil {
		return adapter.OfferState{}, err
	}
	if f.PriceFunc != nil {
		return f.PriceFunc(ctx, c, offer)
	}
	return offer, nil
}

// Book returns an order whose flight items mirror the offer's items, held or
// issued per req.Hold, or what BookFunc returns. The default items carry no
// Fares, as many suppliers return none, so the engine's fare copy (D31) has
// something to fill.
func (f *Fake) Book(ctx context.Context, c adapter.Conn, offer adapter.OfferState, req air.BookRequest) (adapter.OrderState, error) {
	if err := f.enter(ctx, adapter.OpBook, c); err != nil {
		return adapter.OrderState{}, err
	}
	if f.BookFunc != nil {
		return f.BookFunc(ctx, c, offer, req)
	}
	f.mu.Lock()
	f.orders++
	n := f.orders
	f.mu.Unlock()

	status, item := air.OrderIssued, air.ItemIssued
	if req.Hold {
		status, item = air.OrderOnHold, air.ItemHeld
	}
	o := air.Order{
		ConnectionID:   c.ID,
		SupplierRef:    fmt.Sprintf("PNR%03d", n),
		DescriptorHash: offer.Offer.DescriptorHash,
		Status:         status,
		Passengers:     req.Passengers,
		Journeys:       offer.Offer.Journeys,
	}
	if req.Hold {
		o.PaymentTimeLimit = time.Now().Add(2 * time.Hour)
	}
	for i, it := range offer.Offer.Items {
		oi := air.OrderItem{
			ID:            "I" + strconv.Itoa(i+1),
			Kind:          air.KindFlight,
			Status:        item,
			Price:         it.Price,
			PassengerRefs: it.PassengerRefs,
		}
		for _, fc := range it.Fares {
			oi.SegmentRefs = append(oi.SegmentRefs, fc.SegmentRefs...)
		}
		o.Items = append(o.Items, oi)
	}
	return f.orderState(o)
}

// Pay marks the flight items issued, adds one ticket per passenger and item,
// and sets the order issued, or returns what PayFunc returns.
func (f *Fake) Pay(ctx context.Context, c adapter.Conn, order adapter.OrderState, req air.PayRequest) (adapter.OrderState, error) {
	if err := f.enter(ctx, adapter.OpPay, c); err != nil {
		return adapter.OrderState{}, err
	}
	if f.PayFunc != nil {
		return f.PayFunc(ctx, c, order, req)
	}
	o, err := f.decode(order)
	if err != nil {
		return adapter.OrderState{}, err
	}
	o.Status = air.OrderIssued
	o.PaymentTimeLimit = time.Time{}
	for i := range o.Items {
		it := &o.Items[i]
		it.Status = air.ItemIssued
		for _, p := range it.PassengerRefs {
			d := air.TravelDocument{
				Number:       fmt.Sprintf("057%010d", len(it.Documents)+1+i*100),
				Kind:         air.DocTicket,
				PassengerRef: p,
			}
			for j, s := range it.SegmentRefs {
				d.Coupons = append(d.Coupons, air.Coupon{Number: j + 1, SegmentRef: s, Status: air.CouponOpen})
			}
			it.Documents = append(it.Documents, d)
		}
	}
	return f.orderState(o)
}

// Retrieve returns the order decoded from its state, or what RetrieveFunc returns.
func (f *Fake) Retrieve(ctx context.Context, c adapter.Conn, order adapter.OrderState) (adapter.OrderState, error) {
	if err := f.enter(ctx, adapter.OpRetrieve, c); err != nil {
		return adapter.OrderState{}, err
	}
	if f.RetrieveFunc != nil {
		return f.RetrieveFunc(ctx, c, order)
	}
	o, err := f.decode(order)
	if err != nil {
		return adapter.OrderState{}, err
	}
	return f.orderState(o)
}

// orderState encodes o into a state blob. The state is the order itself, so
// Retrieve and Pay can rebuild it.
func (f *Fake) orderState(o air.Order) (adapter.OrderState, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return adapter.OrderState{}, err
	}
	return adapter.OrderState{Order: o, State: adapter.EncodeState(f.Name(), stateVersion, b)}, nil
}

// decode reads the order out of in's state. The engine's order ID, which the
// adapter never states, is carried over from in.Order.
func (f *Fake) decode(in adapter.OrderState) (air.Order, error) {
	b, err := adapter.DecodeState(in.State, f.Name(), stateVersion)
	if err != nil {
		return air.Order{}, err
	}
	var o air.Order
	if err := json.Unmarshal(b, &o); err != nil {
		return air.Order{}, fmt.Errorf("%w: %v", adapter.ErrStateUnreadable, err)
	}
	o.ID = in.Order.ID
	return o, nil
}

// Offer generates offer number i for req: one journey per slice, two segments
// each through a fixed hub, and one offer item for every passenger with one
// fare component per journey. Offer i costs more than offer i-1, and its fare
// family cycles LIGHT, STANDARD, FLEX. Tests use it to build a ShopFunc that
// changes a few fields.
func (f *Fake) Offer(req air.SearchRequest, i int) adapter.OfferState {
	cabin := req.Cabin
	if cabin == "" {
		cabin = air.CabinEconomy
	}
	families := [...]struct{ code, name, class string }{
		{"LIGHT", "Light", "K"}, {"STANDARD", "Standard", "M"}, {"FLEX", "Flex", "Y"},
	}
	fam := families[i%len(families)]

	var refs []string
	for j, p := range req.Passengers {
		r := p.Ref
		if r == "" {
			r = "P" + strconv.Itoa(j+1)
		}
		refs = append(refs, r)
	}

	var journeys []air.Journey
	var fares []air.FareComponent
	seg := 0
	for _, s := range req.Slices {
		day := time.Date(s.Date.Year, s.Date.Month, s.Date.Day, 7+i%6, 0, 0, 0, time.UTC)
		hops := [2][2]string{{s.Origin, "FRA"}, {"FRA", s.Destination}}
		var j air.Journey
		var segRefs []string
		for k, h := range hops {
			seg++
			ref := "S" + strconv.Itoa(seg)
			segRefs = append(segRefs, ref)
			dep := day.Add(time.Duration(k) * 3 * time.Hour)
			j.Segments = append(j.Segments, air.Segment{
				Ref:         ref,
				Marketing:   air.Flight{Carrier: "HG", Number: strconv.Itoa(100 + seg)},
				Origin:      h[0],
				Destination: h[1],
				DepartureAt: dep,
				ArrivalAt:   dep.Add(2 * time.Hour),
			})
		}
		journeys = append(journeys, j)
		fares = append(fares, air.FareComponent{
			SegmentRefs:    segRefs,
			FareBasis:      fam.class + "LGT" + strconv.Itoa(i),
			BookingClass:   fam.class,
			Cabin:          cabin,
			FareFamily:     fam.code,
			FareFamilyName: fam.name,
			FareType:       air.FarePublished,
			Conditions: air.Conditions{
				Change: []air.Penalty{{Status: air.PenaltyAllowed, Fee: &air.Money{Amount: 5000, Currency: "EUR"}, Applies: air.BeforeDeparture}},
				Cancel: []air.Penalty{{Status: air.PenaltyNotAllowed, Applies: air.AnyTime}},
			},
		})
	}

	n := int64(len(refs))
	base := air.Money{Amount: (10000 + int64(i)*1500) * n, Currency: "EUR"}
	tax := air.Money{Amount: 2500 * n, Currency: "EUR"}
	total := air.Money{Amount: base.Amount + tax.Amount, Currency: "EUR"}
	price := air.Price{Base: base, Taxes: []air.TaxLine{{Code: "YQ", Amount: tax}}, Total: total}

	state, _ := json.Marshal(map[string]int{"seq": i}) // a map of ints cannot fail
	return adapter.OfferState{
		Offer: air.Offer{
			ExpiresAt: time.Now().Add(30 * time.Minute),
			Total:     total,
			Journeys:  journeys,
			Items:     []air.OfferItem{{PassengerRefs: refs, Price: price, Fares: fares}},
		},
		State: adapter.EncodeState(f.Name(), stateVersion, state),
	}
}
