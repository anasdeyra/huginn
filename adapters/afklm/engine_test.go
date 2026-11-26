package afklm_test

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/anasdeyra/huginn"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
)

// recorder keeps the recorded exchanges, which arrive already redacted.
type recorder struct {
	mu sync.Mutex
	xs []huginn.Exchange
}

func (r *recorder) Record(_ context.Context, x huginn.Exchange) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.xs = append(r.xs, x)
}

func TestSearchThroughEngine(t *testing.T) {
	rt := newTransport().serve(actionShopping, 200, readSample(t, oneWay, "1_AirShoppingRS.xml"))
	rec := &recorder{}
	e, err := huginn.New(
		huginn.WithAdapter(afklm.New()),
		huginn.WithCredentials(huginn.StaticCredentials{"afklm": creds()}),
		huginn.WithTransport(func(string) http.RoundTripper { return rt }),
		huginn.WithRecorder(rec),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	c := e.For(huginn.Scope{Owner: "test", Connections: []huginn.ConnectionRef{{ID: "afklm", Adapter: afklm.Name}}})
	req := search("ADT", "ADT")
	req.Passengers[0].Ref, req.Passengers[1].Ref = "", ""

	var kinds []air.EventKind
	var offers int
	var done air.SearchEvent
	for ev, err := range c.Search(t.Context(), req) {
		if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, ev.Kind)
		offers += len(ev.Offers)
		done = ev
	}
	if len(kinds) != 2 || kinds[0] != air.EventOffers || kinds[1] != air.EventDone {
		t.Fatalf("events %v", kinds)
	}
	// The adapter keeps 68 offers; the engine filters the cabin itself (D58)
	// and drops the 17 whose fare components are business.
	if offers != 51 {
		t.Errorf("%d offers, want 51", offers)
	}
	if len(done.Coverage) != 1 || done.Coverage[0].Status != air.StatusOK {
		t.Errorf("coverage %+v", done.Coverage)
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.xs) != 2 { // one request per airline
		t.Fatalf("%d exchanges recorded", len(rec.xs))
	}
	for _, x := range rec.xs {
		for _, secret := range []string{"test-password", "test-user", "TESTPARTY"} {
			if bytes.Contains(x.Request, []byte(secret)) {
				t.Errorf("recorded request contains %q", secret)
			}
		}
	}
}

// flow is one search-to-ticket run through the engine.
type flow struct {
	name, dir, issuance string
	slices              func(t *testing.T) []air.Slice
	child               bool   // the second passenger is a child aged 8
	retrieved           string // the retrieve served after pay
	beforePay           string // when set, retrieve once between book and pay
	tickets             []string
}

var flows = []flow{
	{name: "one way", dir: oneWay, issuance: "4_OrderChange(Issuance)RS.xml", retrieved: "5_OrderRetrieveRS.xml",
		slices: func(t *testing.T) []air.Slice {
			return []air.Slice{{Origin: "NCE", Destination: "AMS", Date: mustDate(t, "2024-02-25")}}
		}, tickets: []string{"0572304200264", "0572304200265"}},
	{name: "instant payment", dir: instant, issuance: "4_OrderChange(Issuance)RS.xml", retrieved: "5_OrderRetrieveRS.xml", child: true,
		slices: func(t *testing.T) []air.Slice {
			return []air.Slice{{Origin: "CDG", Destination: "FRA", Date: mustDate(t, "2024-03-16")}}
		}, tickets: []string{"0572304328572", "0572304328573"}},
	{name: "differ payment", dir: differ, issuance: "5_OrderChange(Issuance)RS.xml", retrieved: differAfter, beforePay: differBefore, child: true,
		slices: func(t *testing.T) []air.Slice {
			return []air.Slice{
				{Origin: "AMS", Destination: "VIE", Date: mustDate(t, "2024-03-16")},
				{Origin: "VIE", Destination: "AMS", Date: mustDate(t, "2024-03-21")},
			}
		}, tickets: []string{"0742102661505", "0742102661506"}},
}

func (f flow) request(t *testing.T) air.SearchRequest {
	age := 8
	second := air.PassengerSpec{Type: "ADT"}
	if f.child {
		second = air.PassengerSpec{Type: "CHD", Age: &age}
	}
	return air.SearchRequest{Slices: f.slices(t), Passengers: []air.PassengerSpec{{Type: "ADT"}, second}, Cabin: air.CabinEconomy}
}

// engineFor runs the adapter through huginn.New over rt, recording into rec.
func engineFor(t *testing.T, rt http.RoundTripper, rec *recorder) air.Client {
	t.Helper()
	e, err := huginn.New(
		huginn.WithAdapter(afklm.New()),
		huginn.WithCredentials(huginn.StaticCredentials{"afklm": creds()}),
		huginn.WithTransport(func(string) http.RoundTripper { return rt }),
		huginn.WithRecorder(rec),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e.For(huginn.Scope{Owner: "test", Connections: []huginn.ConnectionRef{{ID: "afklm", Adapter: afklm.Name}}})
}

// heldThroughEngine runs search, price and hold Book of the flow and returns the held order.
// The sample's offer, as the adapter decodes it, is found among the engine's offers by itinerary key and total.
func heldThroughEngine(t *testing.T, c air.Client, f flow) air.Order {
	t.Helper()
	sample := offerState(t, shopSample(t, f.dir), sampleOfferID(t, f.dir)).Offer
	var segs []air.Segment
	for _, j := range sample.Journeys {
		segs = append(segs, j.Segments...)
	}
	key := air.ItineraryKey(segs)

	var matches []air.Offer
	for ev, err := range c.Search(t.Context(), f.request(t)) {
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range ev.Offers {
			var s []air.Segment
			for _, j := range o.Journeys {
				s = append(s, j.Segments...)
			}
			if air.ItineraryKey(s) == key && o.Total == sample.Total {
				matches = append(matches, o)
			}
		}
	}
	if len(matches) != 1 {
		t.Fatalf("%d engine offers match the sample's offer", len(matches))
	}
	priced, err := c.Price(t.Context(), air.PriceRequest{OfferID: matches[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	h, err := c.Book(t.Context(), air.BookRequest{OfferID: priced.ID, Hold: true, Passengers: samplePassengers(t, f.dir)})
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != air.OrderOnHold {
		t.Fatalf("booked %s %s", h.SupplierRef, h.Status)
	}
	return h
}

// serveFlow queues the responses up to the held order.
func serveFlow(t *testing.T, f flow) *fakeTransport {
	return newTransport().
		serve(actionShopping, 200, unexpired(readSample(t, f.dir, "1_AirShoppingRS.xml"))).
		serve(actionPrice, 200, unexpired(readSample(t, f.dir, "2_OfferPriceRS.xml"))).
		serve(actionCreate, 200, readSample(t, f.dir, "3_OrderCreateRS.xml"))
}

// heldTotal sums the item totals of an order, the amount a caller pays.
func heldTotal(o air.Order) air.Money {
	var sum air.Money
	for _, it := range o.Items {
		sum.Currency = it.Price.Total.Currency
		sum.Amount += it.Price.Total.Amount
	}
	return sum
}

// TestFlowThroughEngine runs search, price, hold Book, cash Pay and Retrieve
// through the engine on three samples. The engine stores orders and copies
// fares (D31).
func TestFlowThroughEngine(t *testing.T) {
	for _, f := range flows {
		t.Run(f.name, func(t *testing.T) {
			rt := serveFlow(t, f)
			if f.beforePay != "" {
				rt.serve(actionRetrieve, 200, readSample(t, f.dir, f.beforePay))
			}
			rt.serve(actionChange, 200, readSample(t, f.dir, f.issuance)).
				serve(actionRetrieve, 200, readSample(t, f.dir, f.retrieved))
			rec := &recorder{}
			c := engineFor(t, rt, rec)
			h := heldThroughEngine(t, c, f)
			if f.beforePay != "" {
				got, err := c.Retrieve(t.Context(), air.OrderRef{OrderID: h.ID})
				if err != nil {
					t.Fatal(err)
				}
				if got.Status != air.OrderOnHold || got.ID != h.ID {
					t.Fatalf("retrieved %s %s", got.ID, got.Status)
				}
			}
			total := heldTotal(h)
			payReq := air.PayRequest{OrderID: h.ID, Payment: air.Payment{Kind: air.PaymentCash}, ExpectedTotal: &total, IdempotencyKey: "pay-1"}
			paid, err := c.Pay(t.Context(), payReq)
			if err != nil {
				t.Fatal(err)
			}
			// A replay with the same key returns the stored order and sends nothing (D40).
			again, err := c.Pay(t.Context(), payReq)
			if err != nil || again.ID != paid.ID || again.Status != air.OrderIssued || changes(rt) != 1 {
				t.Errorf("replay %s %s, err %v, %d OrderChange requests", again.ID, again.Status, err, changes(rt))
			}
			got, err := c.Retrieve(t.Context(), air.OrderRef{OrderID: h.ID})
			if err != nil {
				t.Fatal(err)
			}
			for name, o := range map[string]air.Order{"paid": paid, "retrieved": got} {
				if o.Status != air.OrderIssued || o.ID != h.ID {
					t.Errorf("%s: %s %s, want %s issued", name, o.ID, o.Status, h.ID)
				}
				if tk := tickets(t, o); !slices.Equal(tk, f.tickets) {
					t.Errorf("%s: tickets %v, want %v", name, tk, f.tickets)
				}
			}
			if len(got.Items) == 0 {
				t.Fatal("no items")
			}
			for _, it := range got.Items {
				if len(it.Fares) == 0 {
					t.Fatalf("item %s has no fares", it.ID)
				}
				for _, fc := range it.Fares {
					if fc.FareBasis == "" || fc.FareFamily == "" {
						t.Errorf("item %s fare %+v", it.ID, fc)
					}
					// OrderView states no bags, so they come from the priced offer. The copy
					// matches by segment refs, so this fails if orders number segments
					// unlike offers (D31). Any other field listed means the order lost it.
					if !slices.Equal(fc.FromBooking, []string{"inclusions"}) || len(fc.Inclusions) == 0 {
						t.Errorf("item %s fare %v: from booking %v, %d inclusions", it.ID, fc.SegmentRefs, fc.FromBooking, len(fc.Inclusions))
					}
				}
			}
			assertRedacted(t, rec, "pay")
		})
	}
}

// assertRedacted checks that rec saw op and that no recorded exchange carries
// a credential value: the OrderChange body holds the agency's email and phone.
func assertRedacted(t *testing.T, rec *recorder, op string) {
	t.Helper()
	rec.mu.Lock()
	defer rec.mu.Unlock()
	seen := false
	for _, x := range rec.xs {
		seen = seen || x.Operation == op
		for k, v := range creds() {
			if bytes.Contains(x.Request, []byte(v)) || bytes.Contains(x.Response, []byte(v)) {
				t.Errorf("%s exchange carries credential %s", x.Operation, k)
			}
		}
	}
	if !seen {
		t.Errorf("no %s exchange recorded", op)
	}
}

// TestPayTransportFailureThroughEngine queues no OrderChange response: the
// transport fails the Pay, and the engine retrieves the order and returns it
// with ambiguous_outcome (D18).
func TestPayTransportFailureThroughEngine(t *testing.T) {
	f := flows[0]
	rt := serveFlow(t, f).serve(actionRetrieve, 200, readSample(t, f.dir, f.retrieved))
	c := engineFor(t, rt, &recorder{})
	h := heldThroughEngine(t, c, f)
	total := heldTotal(h)
	req := air.PayRequest{OrderID: h.ID, Payment: air.Payment{Kind: air.PaymentCash}, ExpectedTotal: &total, IdempotencyKey: "pay-1"}
	got, err := c.Pay(t.Context(), req)
	if errCode(err) != air.CodeAmbiguousOutcome {
		t.Fatalf("err %v", err)
	}
	// One OrderChange attempt: the transport never retries a write (D18).
	if got.Status != air.OrderIssued || got.ID != h.ID || changes(rt) != 1 {
		t.Errorf("order %s %s, want %s issued; %d OrderChange requests", got.ID, got.Status, h.ID, changes(rt))
	}
	// The replay returns the same pair and sends nothing, not even the retrieve (D40).
	n := len(rt.reqs)
	again, err := c.Pay(t.Context(), req)
	if errCode(err) != air.CodeAmbiguousOutcome || again.ID != h.ID || again.Status != air.OrderIssued || len(rt.reqs) != n {
		t.Errorf("replay %s %s, err %v, %d new requests", again.ID, again.Status, err, len(rt.reqs)-n)
	}
}

var expiry = regexp.MustCompile(`(<(?:\w+:)?OfferExpirationDateTime>)[^<]*`) // the sandbox prefixes it

// unexpired moves the samples' 2024 offer expiry ahead, so the engine keeps the offers.
func unexpired(body []byte) []byte {
	return expiry.ReplaceAll(body, []byte("${1}"+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)))
}

func mustDate(t *testing.T, s string) air.Date {
	t.Helper()
	d, err := air.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
