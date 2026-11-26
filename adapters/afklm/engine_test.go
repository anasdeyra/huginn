package afklm_test

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"testing"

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
