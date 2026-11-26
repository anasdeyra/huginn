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
	if len(rec.xs) != 1 {
		t.Fatalf("%d exchanges recorded", len(rec.xs))
	}
	for _, secret := range []string{"test-password", "test-user", "TESTPARTY"} {
		if bytes.Contains(rec.xs[0].Request, []byte(secret)) {
			t.Errorf("recorded request contains %q", secret)
		}
	}
}

// TestFlowThroughEngine runs Differ Payment's search, price, hold Book and
// Retrieve through the engine, which stores the order and copies fares (D31).
func TestFlowThroughEngine(t *testing.T) {
	// The sample's offer as the adapter decodes it: its itinerary key and total find it among the engine's offers.
	sample := offerState(t, shopSample(t, differ), sampleOfferID(t, differ)).Offer
	var segs []air.Segment
	for _, j := range sample.Journeys {
		segs = append(segs, j.Segments...)
	}
	key := air.ItineraryKey(segs)

	rt := newTransport().
		serve(actionShopping, 200, unexpired(readSample(t, differ, "1_AirShoppingRS.xml"))).
		serve(actionPrice, 200, unexpired(readSample(t, differ, "2_OfferPriceRS.xml"))).
		serve(actionCreate, 200, readSample(t, differ, "3_OrderCreateRS.xml")).
		serve(actionRetrieve, 200, readSample(t, differ, differBefore))
	e, err := huginn.New(
		huginn.WithAdapter(afklm.New()),
		huginn.WithCredentials(huginn.StaticCredentials{"afklm": creds()}),
		huginn.WithTransport(func(string) http.RoundTripper { return rt }),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	c := e.For(huginn.Scope{Owner: "test", Connections: []huginn.ConnectionRef{{ID: "afklm", Adapter: afklm.Name}}})

	out, back := mustDate(t, "2024-03-16"), mustDate(t, "2024-03-21")
	age := 8
	req := air.SearchRequest{
		Slices:     []air.Slice{{Origin: "AMS", Destination: "VIE", Date: out}, {Origin: "VIE", Destination: "AMS", Date: back}},
		Passengers: []air.PassengerSpec{{Type: "ADT"}, {Type: "CHD", Age: &age}},
		Cabin:      air.CabinEconomy,
	}
	var matches []air.Offer
	for ev, err := range c.Search(t.Context(), req) {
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
	held, err := c.Book(t.Context(), air.BookRequest{OfferID: priced.ID, Hold: true, Passengers: samplePassengers(t, differ)})
	if err != nil {
		t.Fatal(err)
	}
	if held.Status != air.OrderOnHold || held.SupplierRef != "KL074U241B4BA" {
		t.Fatalf("booked %s %s", held.SupplierRef, held.Status)
	}
	got, err := c.Retrieve(t.Context(), air.OrderRef{OrderID: held.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != air.OrderOnHold || got.ID != held.ID || len(got.Items) != 2 {
		t.Fatalf("retrieved %s %s, %d items", got.ID, got.Status, len(got.Items))
	}
	for _, it := range got.Items {
		if len(it.Fares) == 0 {
			t.Fatalf("item %s has no fares", it.ID)
		}
		for _, f := range it.Fares {
			if f.FareBasis == "" || f.FareFamily == "" {
				t.Errorf("item %s fare %+v", it.ID, f)
			}
			// OrderView states no bags, so they come from the priced offer. The copy
			// matches by segment refs, so this fails if orders number segments
			// unlike offers (D31).
			if !slices.Equal(f.FromBooking, []string{"inclusions"}) || len(f.Inclusions) == 0 {
				t.Errorf("item %s fare %v: from booking %v, %d inclusions", it.ID, f.SegmentRefs, f.FromBooking, len(f.Inclusions))
			}
		}
	}
}

var expiry = regexp.MustCompile(`<OfferExpirationDateTime>[^<]*`)

// unexpired moves the samples' 2024 offer expiry ahead, so the engine keeps the offers.
func unexpired(body []byte) []byte {
	return expiry.ReplaceAll(body, []byte("<OfferExpirationDateTime>"+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)))
}

func mustDate(t *testing.T, s string) air.Date {
	t.Helper()
	d, err := air.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
