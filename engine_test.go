package huginn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapter/adaptertest"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/store"
)

func newEngine(t *testing.T, opts ...Option) (*Engine, store.Storage) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e, err := New(append([]Option{WithStorage(st)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return e, st
}

func fake(name string) *adaptertest.Fake { return &adaptertest.Fake{AdapterName: name} }

func withAdapters(t *testing.T, fs ...*adaptertest.Fake) []Option {
	var o []Option
	for _, f := range fs {
		o = append(o, WithAdapter(f))
	}
	return o
}

func ref(id, adapterName string) ConnectionRef { return ConnectionRef{ID: id, Adapter: adapterName} }

func scope(refs ...ConnectionRef) Scope { return Scope{Owner: "agency:1", Connections: refs} }

func date(d int) air.Date { return air.Date{Year: 2027, Month: 3, Day: d} }

func returnReq() air.SearchRequest {
	return air.SearchRequest{
		Slices: []air.Slice{
			{Origin: "CDG", Destination: "JFK", Date: date(10)},
			{Origin: "JFK", Destination: "CDG", Date: date(17)},
		},
		Passengers: []air.PassengerSpec{{Type: "ADT"}},
	}
}

// run collects a whole search. err is the first error the stream yielded.
func run(ctx context.Context, c air.Client, req air.SearchRequest) (evs []air.SearchEvent, err error) {
	for ev, e := range c.Search(ctx, req) {
		if e != nil {
			return evs, e
		}
		evs = append(evs, ev)
	}
	return evs, nil
}

func kinds(evs []air.SearchEvent) []air.EventKind {
	var k []air.EventKind
	for _, e := range evs {
		k = append(k, e.Kind)
	}
	return k
}

func doneCoverage(t *testing.T, evs []air.SearchEvent) []air.Coverage {
	t.Helper()
	if len(evs) == 0 || evs[len(evs)-1].Kind != air.EventDone {
		t.Fatalf("last event is not done: %v", kinds(evs))
	}
	return evs[len(evs)-1].Coverage
}

func shopYAML(shop string) []byte {
	return []byte("adapter: fake\nschema: 1\noperations:\n  shop: " + shop + "\n")
}

func TestSearchOneConnection(t *testing.T) {
	f := fake("fake")
	e, st := newEngine(t, withAdapters(t, f)...)
	evs, err := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(evs); !slices.Equal(got, []air.EventKind{air.EventOffers, air.EventDone}) {
		t.Fatalf("kinds %v", got)
	}
	cov := doneCoverage(t, evs)
	if len(cov) != 1 || cov[0].Status != air.StatusOK || cov[0].Source != air.SourceLive || cov[0].Offers != 3 || cov[0].Latency <= 0 {
		t.Fatalf("coverage %+v", cov)
	}
	d, _ := adapter.Load(f.Descriptor())
	for _, o := range evs[0].Offers {
		rec, err := st.GetOffer(context.Background(), "agency:1", o.ID)
		if err != nil {
			t.Fatal(err)
		}
		var body air.Offer
		if err := json.Unmarshal(rec.Body, &body); err != nil || body.ID != o.ID || body.ConnectionID != "c1" || body.DescriptorHash != d.Hash() {
			t.Fatalf("stored body %+v, err %v", body, err)
		}
		if !strings.HasPrefix(string(rec.SupplierState), "fake\x00") {
			t.Fatalf("state %q", rec.SupplierState)
		}
		if d := rec.ExpiresAt.Sub(o.ExpiresAt); d > time.Second || d < -time.Second {
			t.Fatal("expiry differs")
		}
		if _, err := st.GetOffer(context.Background(), "agency:2", o.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("other owner got %v", err)
		}
	}
}

func TestDefaultExpiry(t *testing.T) {
	f := fake("fake")
	f.ShopFunc = func(_ context.Context, _ adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		return func(yield func([]adapter.OfferState, error) bool) {
			o := f.Offer(req, 0)
			o.Offer.ExpiresAt = time.Time{}
			yield([]adapter.OfferState{o}, nil)
		}
	}
	e, _ := newEngine(t, withAdapters(t, f)...)
	now := time.Now()
	e.now = func() time.Time { return now }
	evs, _ := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if got := evs[0].Offers[0].ExpiresAt; !got.Equal(now.Add(20 * time.Minute)) {
		t.Fatalf("expiry %v", got)
	}
}

func TestSlowConnectionTimesOut(t *testing.T) {
	fast, slow := fake("fast"), fake("slow")
	slow.Script(adapter.OpShop, adaptertest.Behavior{Block: true})
	e, _ := newEngine(t, withAdapters(t, fast, slow)...)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	var evs []air.SearchEvent
	var firstAt time.Duration
	for ev, err := range e.For(scope(ref("c-slow", "slow"), ref("c-fast", "fast"))).Search(ctx, returnReq()) {
		if err != nil {
			t.Fatal(err)
		}
		if len(evs) == 0 {
			firstAt = time.Since(start)
		}
		evs = append(evs, ev)
	}
	if firstAt > 150*time.Millisecond || evs[0].Kind != air.EventOffers || evs[0].ConnectionID != "c-fast" {
		t.Fatalf("first event %v at %v", evs[0].Kind, firstAt)
	}
	if got := kinds(evs); !slices.Equal(got, []air.EventKind{air.EventOffers, air.EventConnectionFailed, air.EventDone}) {
		t.Fatalf("kinds %v", got)
	}
	cov := doneCoverage(t, evs)
	// Coverage is in Scope order, not completion order.
	if cov[0].ConnectionID != "c-slow" || cov[0].Status != air.StatusTimeout || cov[1].Status != air.StatusOK {
		t.Fatalf("coverage %+v", cov)
	}
	if evs[1].Coverage[0].Status != air.StatusTimeout {
		t.Fatalf("connection_failed %+v", evs[1])
	}
}

func TestDescriptorTimeout(t *testing.T) {
	f := fake("fake")
	f.YAML = []byte("adapter: fake\nschema: 1\noperations:\n  shop: {}\nlimits:\n  timeout_ms: {read: 50}\n")
	f.Script(adapter.OpShop, adaptertest.Behavior{Block: true})
	e, _ := newEngine(t, withAdapters(t, f)...)
	start := time.Now()
	evs, _ := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if cov := doneCoverage(t, evs); cov[0].Status != air.StatusTimeout || time.Since(start) > 2*time.Second {
		t.Fatalf("coverage %+v after %v", cov, time.Since(start))
	}
}

func TestRefusals(t *testing.T) {
	multi := returnReq()
	multi.Slices = append(multi.Slices, air.Slice{Origin: "CDG", Destination: "LHR", Date: date(20)})
	twoPax := returnReq()
	twoPax.Passengers = append(twoPax.Passengers, air.PassengerSpec{Type: "ADT"})
	corp := returnReq()
	corp.CorporateCodes = []air.CorporateCode{{ConnectionID: "c1", Fields: map[string]string{"corporate_id": "X"}}}
	infant := returnReq()
	infant.Passengers = []air.PassengerSpec{{Type: "INF", Age: new(int)}}

	for _, tc := range []struct {
		name    string
		yaml    []byte
		adapter string
		req     air.SearchRequest
		want    air.CoverageStatus
		calls   int
	}{
		{"shop not offered in shop state", shopYAML("{when: [held]}"), "fake", returnReq(), air.StatusUnsupported, 0},
		{"multi-city", shopYAML("{trip_types: [one_way, return]}"), "fake", multi, air.StatusUnsupported, 0},
		{"max slices", shopYAML("{max_slices: 2}"), "fake", multi, air.StatusUnsupported, 0},
		{"too many passengers", shopYAML("{max_passengers: 1}"), "fake", twoPax, air.StatusUnsupported, 0},
		{"passenger type", shopYAML("{passenger_types: [ADT]}"), "fake", infant, air.StatusUnsupported, 0},
		{"corporate code", nil, "fake", corp, air.StatusCorporateUnsupported, 0},
		{"unknown adapter", nil, "nope", returnReq(), air.StatusFailed, 0},
		{"return fits", shopYAML("{trip_types: [return]}"), "fake", returnReq(), air.StatusOK, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake("fake")
			f.YAML = tc.yaml
			e, _ := newEngine(t, withAdapters(t, f)...)
			evs, err := run(context.Background(), e.For(scope(ref("c1", tc.adapter))), tc.req)
			if err != nil {
				t.Fatal(err)
			}
			cov := doneCoverage(t, evs)
			if len(cov) != 1 || cov[0].Status != tc.want || f.Calls(adapter.OpShop) != tc.calls {
				t.Fatalf("coverage %+v, calls %d", cov, f.Calls(adapter.OpShop))
			}
			if tc.want != air.StatusOK && (evs[0].Kind != air.EventConnectionFailed || evs[0].Coverage[0].Status != tc.want) {
				t.Fatalf("first event %+v", evs[0])
			}
		})
	}
}

func TestRefusalDoesNotStopOthers(t *testing.T) {
	f := fake("fake")
	e, _ := newEngine(t, withAdapters(t, f)...)
	evs, _ := run(context.Background(), e.For(scope(ref("bad", "nope"), ref("ok", "fake"))), returnReq())
	cov := doneCoverage(t, evs)
	if cov[0].Status != air.StatusFailed || cov[1].Status != air.StatusOK {
		t.Fatalf("coverage %+v", cov)
	}
}

// mixedShop yields an economy and a business offer, and one with a connection-free journey.
func mixedShop(f *adaptertest.Fake) {
	f.ShopFunc = func(_ context.Context, _ adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		return func(yield func([]adapter.OfferState, error) bool) {
			eco, biz := f.Offer(req, 0), f.Offer(req, 1)
			for i := range eco.Offer.Items[0].Fares {
				eco.Offer.Items[0].Fares[i].Cabin = air.CabinEconomy
			}
			for i := range biz.Offer.Items[0].Fares {
				biz.Offer.Items[0].Fares[i].Cabin = air.CabinBusiness
			}
			unstated := f.Offer(req, 2)
			for i := range unstated.Offer.Items[0].Fares {
				unstated.Offer.Items[0].Fares[i].Cabin = ""
			}
			yield([]adapter.OfferState{eco, biz, unstated}, nil)
		}
	}
}

func TestLocalFiltering(t *testing.T) {
	cabinReq := returnReq()
	cabinReq.Cabin = air.CabinBusiness
	direct := returnReq()
	direct.DirectOnly = true
	carriers := func(c ...string) air.SearchRequest { r := returnReq(); r.Carriers = c; return r }

	for _, tc := range []struct {
		name   string
		yaml   []byte
		req    air.SearchRequest
		offers int
		local  []string
	}{
		{"cabin local", nil, cabinReq, 2, []string{"cabin"}}, // business, and the one with no cabin stated
		{"cabin by supplier", shopYAML("{filters: [cabin]}"), cabinReq, 3, nil},
		{"direct_only local", nil, direct, 0, []string{"direct_only"}},
		{"direct_only by supplier", shopYAML("{filters: [direct_only]}"), direct, 3, nil},
		{"carriers keep", nil, carriers("hg"), 3, []string{"carriers"}},
		{"carriers drop", nil, carriers("AF"), 0, []string{"carriers"}},
		{"carriers by supplier", shopYAML("{filters: [carriers]}"), carriers("AF"), 3, nil},
		{"no filter requested", nil, returnReq(), 3, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake("fake")
			f.YAML = tc.yaml
			mixedShop(f)
			e, st := newEngine(t, withAdapters(t, f)...)
			evs, err := run(context.Background(), e.For(scope(ref("c1", "fake"))), tc.req)
			if err != nil {
				t.Fatal(err)
			}
			cov := doneCoverage(t, evs)[0]
			if cov.Offers != tc.offers || !slices.Equal(cov.FilteredLocally, tc.local) || cov.Status != air.StatusOK {
				t.Fatalf("coverage %+v", cov)
			}
			if tc.offers == 0 && len(evs) != 1 {
				t.Fatalf("empty batch emitted: %v", kinds(evs))
			}
			for _, o := range evs[0 : len(evs)-1] {
				for _, offer := range o.Offers {
					if _, err := st.GetOffer(context.Background(), "agency:1", offer.ID); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestRestrict(t *testing.T) {
	f := fake("fake")
	e, _ := newEngine(t, withAdapters(t, f)...)
	base, _ := adapter.Load(f.Descriptor())
	narrow := []byte("operations:\n  shop:\n    max_passengers: 4\n")
	want, err := base.Narrow(narrow)
	if err != nil {
		t.Fatal(err)
	}

	noShop := ConnectionRef{ID: "no-shop", Adapter: "fake", Restrict: []byte("operations:\n  shop: false\n")}
	narrowed := ConnectionRef{ID: "narrowed", Adapter: "fake", Restrict: narrow}
	plain := ref("plain", "fake")
	evs, err := run(context.Background(), e.For(scope(noShop, narrowed, plain)), returnReq())
	if err != nil {
		t.Fatal(err)
	}
	cov := doneCoverage(t, evs)
	if cov[0].Status != air.StatusUnsupported || cov[1].Status != air.StatusOK || cov[2].Status != air.StatusOK {
		t.Fatalf("coverage %+v", cov)
	}
	if f.Calls(adapter.OpShop) != 2 {
		t.Fatalf("shop calls %d", f.Calls(adapter.OpShop))
	}
	for _, ev := range evs {
		for _, o := range ev.Offers {
			wantHash := base.Hash()
			if ev.ConnectionID == "narrowed" {
				wantHash = want.Hash()
			}
			if o.DescriptorHash != wantHash {
				t.Fatalf("%s offer hash %q, want %q", ev.ConnectionID, o.DescriptorHash, wantHash)
			}
		}
	}
	if want.Hash() == base.Hash() {
		t.Fatal("restrict did not change the hash")
	}
	if len(e.descs) != 3 { // plain, no-shop and narrowed
		t.Fatalf("descriptor cache has %d entries", len(e.descs))
	}
	// The Conn the adapter saw carries the merged descriptor.
	for _, c := range f.Conns() {
		if c.ID == "narrowed" && c.Descriptor.Hash() != want.Hash() {
			t.Fatal("adapter got the unmerged descriptor")
		}
	}
}

type countingCreds struct{ n atomic.Int32 }

func (c *countingCreds) Credentials(_ context.Context, id string) (map[string]string, error) {
	c.n.Add(1)
	return map[string]string{"api_key": "secret-" + id}, nil
}

func TestAuthFailureRefetchesCredentials(t *testing.T) {
	f := fake("fake")
	creds := &countingCreds{}
	e, _ := newEngine(t, append(withAdapters(t, f), WithCredentials(creds))...)
	c := e.For(scope(ref("c1", "fake")))
	status := func() air.CoverageStatus {
		evs, err := run(context.Background(), c, returnReq())
		if err != nil {
			t.Fatal(err)
		}
		return doneCoverage(t, evs)[0].Status
	}

	f.Script(adapter.OpShop, adaptertest.Behavior{Err: fmt.Errorf("login: %w", adapter.ErrAuth)})
	if s := status(); s != air.StatusAuthFailed || creds.n.Load() != 1 {
		t.Fatalf("status %s, fetches %d", s, creds.n.Load())
	}
	f.Script(adapter.OpShop, adaptertest.Behavior{})
	if s := status(); s != air.StatusOK || creds.n.Load() != 2 {
		t.Fatalf("status %s, fetches %d", s, creds.n.Load())
	}
	if status(); creds.n.Load() != 2 {
		t.Fatalf("credentials were not cached: %d fetches", creds.n.Load())
	}
	if got := f.Conns()[0].Credentials["api_key"]; got != "secret-c1" {
		t.Fatalf("adapter got credentials %v", f.Conns()[0].Credentials)
	}
}

func TestFailureStatuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want air.CoverageStatus
	}{
		{"rate limited", ErrRateLimited, air.StatusRateLimited},
		{"other", errors.New("boom"), air.StatusFailed},
		{"deadline", context.DeadlineExceeded, air.StatusTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake("fake")
			f.Script(adapter.OpShop, adaptertest.Behavior{Err: tc.err})
			e, _ := newEngine(t, withAdapters(t, f)...)
			evs, _ := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
			if got := doneCoverage(t, evs)[0].Status; got != tc.want {
				t.Fatalf("status %s", got)
			}
		})
	}
}

type failingCreds struct{}

func (failingCreds) Credentials(context.Context, string) (map[string]string, error) {
	return nil, errors.New("vault down")
}

func TestCredentialErrorFailsConnection(t *testing.T) {
	f := fake("fake")
	e, _ := newEngine(t, append(withAdapters(t, f), WithCredentials(failingCreds{}))...)
	evs, _ := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if cov := doneCoverage(t, evs)[0]; cov.Status != air.StatusFailed || f.Calls(adapter.OpShop) != 0 {
		t.Fatalf("coverage %+v", cov)
	}
}

func TestOffersBeforeFailureStayValid(t *testing.T) {
	f := fake("fake")
	f.ShopFunc = func(_ context.Context, _ adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		return func(yield func([]adapter.OfferState, error) bool) {
			if yield([]adapter.OfferState{f.Offer(req, 0)}, nil) {
				yield(nil, errors.New("second page failed"))
			}
		}
	}
	e, st := newEngine(t, withAdapters(t, f)...)
	evs, _ := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if got := kinds(evs); !slices.Equal(got, []air.EventKind{air.EventOffers, air.EventConnectionFailed, air.EventDone}) {
		t.Fatalf("kinds %v", got)
	}
	cov := doneCoverage(t, evs)[0]
	if cov.Status != air.StatusFailed || cov.Offers != 1 {
		t.Fatalf("coverage %+v", cov)
	}
	if _, err := st.GetOffer(context.Background(), "agency:1", evs[0].Offers[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerBreak(t *testing.T) {
	var active atomic.Int32
	fast, blocked := fake("fast"), fake("blocked")
	blocked.ShopFunc = func(ctx context.Context, _ adapter.Conn, _ air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		return func(yield func([]adapter.OfferState, error) bool) {
			active.Add(1)
			defer active.Add(-1)
			<-ctx.Done()
			yield(nil, ctx.Err())
		}
	}
	e, _ := newEngine(t, withAdapters(t, fast, blocked)...)
	c := e.For(scope(ref("c1", "fast"), ref("c2", "blocked")))
	// Warm up so lazily started pool goroutines are in the baseline.
	f2 := e.For(scope(ref("c1", "fast")))
	run(context.Background(), f2, returnReq())
	base := runtime.NumGoroutine()

	for ev, err := range c.Search(context.Background(), returnReq()) {
		if err != nil || ev.Kind != air.EventOffers {
			t.Fatalf("first event %+v, %v", ev, err)
		}
		break
	}
	if n := active.Load(); n != 0 {
		t.Fatalf("%d adapter calls still running after the iterator returned", n)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > base && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > base {
		t.Fatalf("%d goroutines, baseline %d", n, base)
	}
}

func TestInterceptors(t *testing.T) {
	var mu sync.Mutex
	var log []string
	note := func(s string) { mu.Lock(); log = append(log, s); mu.Unlock() }
	outer := func(ctx context.Context, call Call, next func(context.Context) (any, error)) (any, error) {
		note("outer>" + call.Operation)
		v, err := next(ctx)
		note("outer<" + call.Operation)
		return v, err
	}
	inner := func(ctx context.Context, call Call, next func(context.Context) (any, error)) (any, error) {
		note("inner>" + call.Operation)
		if call.Scope.Owner == "blocked" {
			return nil, &air.Error{Code: air.CodeUnsupported, Detail: "quota"}
		}
		return next(ctx)
	}
	f := fake("fake")
	e, _ := newEngine(t, append(withAdapters(t, f), WithInterceptor(outer), WithInterceptor(inner))...)

	evs, err := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if err != nil || len(evs) != 2 {
		t.Fatalf("%v %v", evs, err)
	}
	// The interceptor sees the whole search: outer< comes after done was yielded.
	if want := []string{"outer>search", "inner>search", "outer<search"}; !slices.Equal(log, want) {
		t.Fatalf("log %v", log)
	}

	blocked := Scope{Owner: "blocked", Connections: []ConnectionRef{ref("c1", "fake")}}
	_, err = run(context.Background(), e.For(blocked), returnReq())
	var ae *air.Error
	if !errors.As(err, &ae) || ae.Detail != "quota" || f.Calls(adapter.OpShop) != 1 {
		t.Fatalf("err %v, shop calls %d", err, f.Calls(adapter.OpShop))
	}

	// Other methods go through interceptors too, and are unsupported for now.
	log = nil
	_, err = e.For(scope()).Retrieve(context.Background(), air.OrderRef{OrderID: "x"})
	if !errors.Is(err, &air.Error{Code: air.CodeUnsupported}) || len(log) != 3 || log[0] != "outer>retrieve" {
		t.Fatalf("err %v, log %v", err, log)
	}
}

func TestInterceptorChangesContext(t *testing.T) {
	type key struct{}
	f := fake("fake")
	var seen atomic.Bool
	f.ShopFunc = func(ctx context.Context, _ adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		seen.Store(ctx.Value(key{}) == "v")
		return func(yield func([]adapter.OfferState, error) bool) {}
	}
	e, _ := newEngine(t, append(withAdapters(t, f), WithInterceptor(func(ctx context.Context, _ Call, next func(context.Context) (any, error)) (any, error) {
		return next(context.WithValue(ctx, key{}, "v"))
	}))...)
	run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if !seen.Load() {
		t.Fatal("adapter did not see the interceptor's context")
	}
}

type dropOwner struct {
	drop string
	mu   sync.Mutex
	got  []string
}

func (d *dropOwner) Process(_ context.Context, s Scope, offers []air.Offer) []air.Offer {
	d.mu.Lock()
	d.got = append(d.got, s.Owner)
	d.mu.Unlock()
	if s.Owner == d.drop {
		return nil
	}
	slices.Reverse(offers)
	return offers
}

func TestOfferProcessorRunsPerScope(t *testing.T) {
	f := fake("fake")
	p := &dropOwner{drop: "a"}
	e, st := newEngine(t, append(withAdapters(t, f), WithOfferProcessor(p))...)

	a := Scope{Owner: "a", Connections: []ConnectionRef{ref("c1", "fake")}}
	b := Scope{Owner: "b", Connections: []ConnectionRef{ref("c1", "fake")}}
	evsA, _ := run(context.Background(), e.For(a), returnReq())
	evsB, _ := run(context.Background(), e.For(b), returnReq())

	if cov := doneCoverage(t, evsA)[0]; cov.Offers != 0 || len(evsA) != 1 {
		t.Fatalf("scope a: %v, %+v", kinds(evsA), cov)
	}
	if cov := doneCoverage(t, evsB)[0]; cov.Offers != 3 {
		t.Fatalf("scope b: %+v", cov)
	}
	if !slices.Equal(p.got, []string{"a", "b"}) {
		t.Fatalf("processor scopes %v", p.got)
	}
	// Reversed by the processor: the cheapest offer comes last.
	o := evsB[0].Offers
	if o[0].Total.Amount < o[2].Total.Amount {
		t.Fatal("processor order was lost")
	}
	if _, err := st.GetOffer(context.Background(), "b", o[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestPassengerRefsAssigned(t *testing.T) {
	f := fake("fake")
	var got []air.PassengerSpec
	f.ShopFunc = func(_ context.Context, _ adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		got = req.Passengers
		return func(yield func([]adapter.OfferState, error) bool) { yield([]adapter.OfferState{f.Offer(req, 0)}, nil) }
	}
	e, _ := newEngine(t, withAdapters(t, f)...)
	req := returnReq()
	req.Passengers = []air.PassengerSpec{{Type: "ADT"}, {Type: "ADT"}, {Type: "ADT", Ref: "mine"}}
	evs, err := run(context.Background(), e.For(scope(ref("c1", "fake"))), req)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Ref != "P1" || got[1].Ref != "P2" || got[2].Ref != "mine" {
		t.Fatalf("refs %+v", got)
	}
	if req.Passengers[0].Ref != "" {
		t.Fatal("the caller's request was modified")
	}
	if refs := evs[0].Offers[0].Items[0].PassengerRefs; !slices.Equal(refs, []string{"P1", "P2", "mine"}) {
		t.Fatalf("offer refs %v", refs)
	}
}

func TestPassengerRefCollision(t *testing.T) {
	e, _ := newEngine(t, withAdapters(t, fake("fake"))...)
	req := returnReq()
	req.Passengers = []air.PassengerSpec{{Type: "ADT", Ref: "P2"}, {Type: "ADT"}}
	_, err := run(context.Background(), e.For(scope(ref("c1", "fake"))), req)
	if !errors.Is(err, &air.Error{Code: air.CodeInvalidRequest}) {
		t.Fatalf("got %v, want invalid_request", err)
	}
}

func TestInvalidRequest(t *testing.T) {
	f := fake("fake")
	e, _ := newEngine(t, withAdapters(t, f)...)
	var n int
	var gotErr error
	for ev, err := range e.For(scope(ref("c1", "fake"))).Search(context.Background(), air.SearchRequest{}) {
		n++
		gotErr = err
		_ = ev
	}
	var ae *air.Error
	if n != 1 || !errors.As(gotErr, &ae) || ae.Code != air.CodeInvalidRequest || f.Calls(adapter.OpShop) != 0 {
		t.Fatalf("%d events, err %v", n, gotErr)
	}
}

func TestNewOptions(t *testing.T) {
	if _, err := New(WithAdapter(fake("a")), WithAdapter(fake("a"))); err == nil {
		t.Fatal("duplicate adapter accepted")
	}
	bad := fake("bad")
	bad.YAML = []byte("adapter: other\nschema: 1\n")
	if _, err := New(WithAdapter(bad)); err == nil {
		t.Fatal("adapter failing Check accepted")
	}
	e, err := New(WithAdapter(fake("fake")))
	if err != nil {
		t.Fatal(err)
	}
	evs, _ := run(context.Background(), e.For(scope(ref("c1", "fake"))), returnReq())
	if doneCoverage(t, evs)[0].Status != air.StatusOK {
		t.Fatal("default engine does not search")
	}
}

func TestStaticCredentials(t *testing.T) {
	s := StaticCredentials{"a": {"k": "v"}}
	got, _ := s.Credentials(context.Background(), "a")
	got["k"] = "changed"
	if again, _ := s.Credentials(context.Background(), "a"); again["k"] != "v" {
		t.Fatal("provider handed out its own map")
	}
	if m, err := s.Credentials(context.Background(), "missing"); err != nil || m == nil || len(m) != 0 {
		t.Fatalf("%v %v", m, err)
	}
}

func TestIdleConnectionsReleased(t *testing.T) {
	f := fake("fake")
	creds := &countingCreds{}
	e, _ := newEngine(t, append(withAdapters(t, f), WithCredentials(creds))...)
	now := time.Now()
	e.now = func() time.Time { return now }
	c := e.For(scope(ref("c1", "fake")))
	run(context.Background(), c, returnReq())
	now = now.Add(5 * time.Minute)
	run(context.Background(), c, returnReq())
	if creds.n.Load() != 1 {
		t.Fatalf("fetches %d", creds.n.Load())
	}
	now = now.Add(11 * time.Minute)
	run(context.Background(), e.For(scope(ref("c2", "fake"))), returnReq()) // sweeps c1
	if _, ok := e.conns["c1"]; ok {
		t.Fatal("idle connection kept")
	}
	run(context.Background(), c, returnReq())
	if creds.n.Load() != 3 {
		t.Fatalf("fetches %d", creds.n.Load())
	}
}
