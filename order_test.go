package huginn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapter/adaptertest"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/store"
)

func pax() []air.Passenger {
	return []air.Passenger{{Ref: "P1", Type: "ADT", FirstName: "Ada", LastName: "Lovelace"}}
}

func cash() *air.Payment { return &air.Payment{Kind: air.PaymentCash} }

// orderYAML is a descriptor for the fake with the given book and pay entries.
func orderYAML(book, pay string) []byte {
	y := "adapter: fake\nschema: 1\noperations:\n  shop: {}\n  price: {}\n  retrieve: {}\n"
	if book != "" {
		y += "  book: " + book + "\n"
	}
	if pay != "" {
		y += "  pay: " + pay + "\n"
	}
	return []byte(y)
}

type env struct {
	f  *adaptertest.Fake
	e  *Engine
	st store.Storage
	c  air.Client
}

func newEnv(t *testing.T, f *adaptertest.Fake) env {
	t.Helper()
	e, st := newEngine(t, withAdapters(t, f)...)
	return env{f, e, st, e.For(scope(ref("c1", "fake")))}
}

func (v env) offer(t *testing.T) air.Offer {
	t.Helper()
	evs, err := run(context.Background(), v.c, returnReq())
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Kind == air.EventOffers {
			return ev.Offers[0]
		}
	}
	t.Fatal("no offers")
	return air.Offer{}
}

func (v env) hold(t *testing.T) air.Order {
	t.Helper()
	o, err := v.c.Book(context.Background(), air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func code(err error) air.ErrorCode {
	var ae *air.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func wantCode(t *testing.T, err error, want air.ErrorCode) {
	t.Helper()
	if code(err) != want {
		t.Fatalf("error %v, want code %s", err, want)
	}
}

func TestFullFlow(t *testing.T) {
	v := newEnv(t, fake("fake"))
	ctx := context.Background()
	found := v.offer(t)

	priced, err := v.c.Price(ctx, air.PriceRequest{OfferID: found.ID})
	if err != nil {
		t.Fatal(err)
	}
	if priced.ID == "" || priced.ID == found.ID || priced.ConnectionID != "c1" || priced.DescriptorHash == "" {
		t.Fatalf("priced offer %+v", priced)
	}
	if _, err := v.st.GetOffer(ctx, "agency:1", found.ID); err != nil {
		t.Fatalf("the old offer must stay: %v", err)
	}

	held, err := v.c.Book(ctx, air.BookRequest{OfferID: priced.ID, Passengers: pax(), Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	if held.Status != air.OrderOnHold || held.ID == "" || held.ConnectionID != "c1" || held.DescriptorHash != priced.DescriptorHash {
		t.Fatalf("held order %+v", held)
	}
	paid, err := v.c.Pay(ctx, air.PayRequest{OrderID: held.ID, Payment: *cash()})
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != air.OrderIssued || paid.ID != held.ID || paid.Items[0].Documents == nil {
		t.Fatalf("paid order %+v", paid)
	}
	got, err := v.c.Retrieve(ctx, air.OrderRef{OrderID: held.ID})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := v.st.GetOrder(ctx, "agency:1", held.ID)
	if err != nil {
		t.Fatal(err)
	}
	var stored air.Order
	if err := json.Unmarshal(rec.Body, &stored); err != nil {
		t.Fatal(err)
	}
	if got.Status != air.OrderIssued || stored.Status != air.OrderIssued || rec.Status != "issued" || rec.SupplierRef != "PNR001" || len(rec.SupplierState) == 0 {
		t.Fatalf("retrieved %s, stored %s, record %+v", got.Status, stored.Status, rec)
	}
}

func TestInstantBook(t *testing.T) {
	v := newEnv(t, fake("fake"))
	o, err := v.c.Book(context.Background(), air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Payment: cash()})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != air.OrderIssued {
		t.Fatalf("status %s", o.Status)
	}
	if _, err := v.st.GetOrder(context.Background(), "agency:1", o.ID); err != nil {
		t.Fatal(err)
	}
}

func TestStatusDerivedWhenEmpty(t *testing.T) {
	f := fake("fake")
	f.BookFunc = func(ctx context.Context, c adapter.Conn, offer adapter.OfferState, req air.BookRequest) (adapter.OrderState, error) {
		return adapter.OrderState{Order: air.Order{Items: []air.OrderItem{{ID: "I1", Kind: air.KindFlight, Status: air.ItemHeld}}}}, nil
	}
	v := newEnv(t, f)
	o, err := v.c.Book(context.Background(), air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Hold: true})
	if err != nil || o.Status != air.OrderOnHold {
		t.Fatalf("%v %+v", err, o)
	}
}

func TestOrderRefusals(t *testing.T) {
	total := air.Money{Amount: 1, Currency: "EUR"}
	// Each case sets up, calls mark, then makes the call that must be refused.
	bookWith := func(mod func(*air.BookRequest)) func(env, func()) error {
		return func(v env, mark func()) error {
			r := air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Payment: cash()}
			mod(&r)
			mark()
			_, err := v.c.Book(context.Background(), r)
			return err
		}
	}
	for _, tc := range []struct {
		name string
		yaml []byte
		do   func(v env, mark func()) error
	}{
		{"shared price", nil, func(v env, mark func()) error {
			mark()
			_, err := v.c.Price(context.Background(), air.PriceRequest{Shared: &air.SharedPriceRequest{ItineraryKey: "x", ConnectionID: "c1"}})
			return err
		}},
		{"price not offered", nil, func(v env, mark func()) error {
			mark()
			_, err := v.c.Price(context.Background(), air.PriceRequest{OfferID: v.offer(t).ID})
			return err
		}},
		{"book not offered", orderYAML("", ""), bookWith(func(*air.BookRequest) {})},
		{"hold refused", orderYAML("{hold: false}", ""), bookWith(func(r *air.BookRequest) { r.Hold = true })},
		{"with-book hold", orderYAML("{payment: with-book}", ""), bookWith(func(r *air.BookRequest) { r.Hold = true })},
		{"with-book expected total", orderYAML("{payment: with-book}", ""), bookWith(func(r *air.BookRequest) { r.ExpectedTotal = &total })},
		{"book payment kind", orderYAML("{}", "{methods: [card]}"), bookWith(func(*air.BookRequest) {})},
		{"pay payment kind", orderYAML("{hold: true}", "{methods: [card]}"), func(v env, mark func()) error {
			id := v.hold(t).ID
			mark()
			_, err := v.c.Pay(context.Background(), air.PayRequest{OrderID: id, Payment: *cash()})
			return err
		}},
		{"pay not offered when issued", orderYAML("{}", "{when: [held]}"), func(v env, mark func()) error {
			o, err := v.c.Book(context.Background(), air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Payment: cash()})
			if err != nil {
				t.Fatal(err)
			}
			mark()
			_, err = v.c.Pay(context.Background(), air.PayRequest{OrderID: o.ID, Payment: *cash()})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake("fake")
			f.YAML = tc.yaml
			if tc.name == "price not offered" {
				f.YAML = []byte("adapter: fake\nschema: 1\noperations:\n  shop: {}\n")
			}
			v := newEnv(t, f)
			calls := func() int {
				return f.Calls(adapter.OpPrice) + f.Calls(adapter.OpBook) + f.Calls(adapter.OpPay) + f.Calls(adapter.OpRetrieve)
			}
			var before int
			err := tc.do(v, func() { before = calls() })
			wantCode(t, err, air.CodeUnsupported)
			if calls() != before {
				t.Fatal("the adapter was called")
			}
		})
	}
}

func TestOwnerAndScope(t *testing.T) {
	v := newEnv(t, fake("fake"))
	ctx := context.Background()
	offer := v.offer(t)
	held := v.hold(t)

	other := v.e.For(Scope{Owner: "agency:2", Connections: []ConnectionRef{ref("c1", "fake")}})
	outside := v.e.For(scope(ref("c2", "fake")))
	for name, c := range map[string]air.Client{"owner": other, "scope": outside} {
		t.Run(name, func(t *testing.T) {
			_, err := c.Price(ctx, air.PriceRequest{OfferID: offer.ID})
			wantCode(t, err, air.CodeNotFound)
			_, err = c.Book(ctx, air.BookRequest{OfferID: offer.ID, Passengers: pax(), Hold: true})
			wantCode(t, err, air.CodeNotFound)
			_, err = c.Pay(ctx, air.PayRequest{OrderID: held.ID, Payment: *cash()})
			wantCode(t, err, air.CodeNotFound)
			_, err = c.Retrieve(ctx, air.OrderRef{OrderID: held.ID})
			wantCode(t, err, air.CodeNotFound)
		})
	}
	if v.f.Calls(adapter.OpPrice) != 0 || v.f.Calls(adapter.OpPay) != 0 || v.f.Calls(adapter.OpRetrieve) != 0 {
		t.Fatal("the adapter ran for a foreign record")
	}
}

func TestOfferExpired(t *testing.T) {
	t.Run("past expiry", func(t *testing.T) {
		f := fake("fake")
		f.ShopFunc = func(ctx context.Context, c adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
			return func(yield func([]adapter.OfferState, error) bool) {
				os := f.Offer(req, 0)
				os.Offer.ExpiresAt = time.Now().Add(-time.Minute)
				yield([]adapter.OfferState{os}, nil)
			}
		}
		v := newEnv(t, f)
		id := v.offer(t).ID
		_, err := v.c.Price(context.Background(), air.PriceRequest{OfferID: id})
		wantCode(t, err, air.CodeOfferExpired)
		_, err = v.c.Book(context.Background(), air.BookRequest{OfferID: id, Passengers: pax(), Hold: true})
		wantCode(t, err, air.CodeOfferExpired)
	})
	t.Run("unreadable state", func(t *testing.T) {
		f := fake("fake")
		bad := fmt.Errorf("decode: %w", adapter.ErrStateUnreadable)
		f.PriceFunc = func(context.Context, adapter.Conn, adapter.OfferState) (adapter.OfferState, error) {
			return adapter.OfferState{}, bad
		}
		f.BookFunc = func(context.Context, adapter.Conn, adapter.OfferState, air.BookRequest) (adapter.OrderState, error) {
			return adapter.OrderState{}, bad
		}
		v := newEnv(t, f)
		id := v.offer(t).ID
		_, err := v.c.Price(context.Background(), air.PriceRequest{OfferID: id})
		wantCode(t, err, air.CodeOfferExpired)
		_, err = v.c.Book(context.Background(), air.BookRequest{OfferID: id, Passengers: pax(), Hold: true})
		wantCode(t, err, air.CodeOfferExpired)
	})
}

func TestReadErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want air.ErrorCode
	}{
		{errors.New("boom"), air.CodeSupplierUnavailable},
		{ErrRateLimited, air.CodeRateLimited},
		{adapter.ErrAuth, air.CodeSupplierUnavailable},
		{&air.Error{Code: air.CodeSupplierRejected, SupplierCode: "42"}, air.CodeSupplierRejected},
	} {
		f := fake("fake")
		f.PriceFunc = func(context.Context, adapter.Conn, adapter.OfferState) (adapter.OfferState, error) {
			return adapter.OfferState{}, tc.err
		}
		v := newEnv(t, f)
		_, err := v.c.Price(context.Background(), air.PriceRequest{OfferID: v.offer(t).ID})
		wantCode(t, err, tc.want)
	}
}

func TestBookTimeoutIsAmbiguousAndReplays(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	f.Script(adapter.OpBook, adaptertest.Behavior{Block: true})
	req := air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Hold: true, IdempotencyKey: "k1"}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	o, err := v.c.Book(ctx, req)
	wantCode(t, err, air.CodeAmbiguousOutcome)
	if o.ID != "" || f.Calls(adapter.OpBook) != 1 || f.Calls(adapter.OpRetrieve) != 0 {
		t.Fatalf("order %+v, book calls %d, retrieve calls %d", o, f.Calls(adapter.OpBook), f.Calls(adapter.OpRetrieve))
	}

	f.Script(adapter.OpBook, adaptertest.Behavior{})
	_, err = v.c.Book(context.Background(), req)
	wantCode(t, err, air.CodeAmbiguousOutcome)
	if f.Calls(adapter.OpBook) != 1 {
		t.Fatalf("replay called the adapter: %d", f.Calls(adapter.OpBook))
	}
}

func TestPayTimeoutReconciles(t *testing.T) {
	f := fake("fake")
	f.RetrieveFunc = func(_ context.Context, _ adapter.Conn, in adapter.OrderState) (adapter.OrderState, error) {
		o := in.Order
		o.Status = air.OrderIssued // the supplier did issue it
		return adapter.OrderState{Order: o, State: in.State}, nil
	}
	v := newEnv(t, f)
	held := v.hold(t)
	f.Script(adapter.OpPay, adaptertest.Behavior{Block: true})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req := air.PayRequest{OrderID: held.ID, Payment: *cash(), IdempotencyKey: "p1"}
	o, err := v.c.Pay(ctx, req)
	wantCode(t, err, air.CodeAmbiguousOutcome)
	if o.ID != held.ID || o.Status != air.OrderIssued || f.Calls(adapter.OpRetrieve) != 1 {
		t.Fatalf("order %+v, retrieves %d", o, f.Calls(adapter.OpRetrieve))
	}
	rec, _ := v.st.GetOrder(context.Background(), "agency:1", held.ID)
	if rec.Status != "issued" {
		t.Fatalf("stored status %s", rec.Status)
	}
	// The replay returns the same pair with no new call.
	o2, err := v.c.Pay(context.Background(), req)
	wantCode(t, err, air.CodeAmbiguousOutcome)
	if o2.Status != air.OrderIssued || f.Calls(adapter.OpPay) != 1 {
		t.Fatalf("replay %+v, pay calls %d", o2, f.Calls(adapter.OpPay))
	}
}

func TestPayTimeoutWithFailedRetrieve(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	held := v.hold(t)
	f.Script(adapter.OpPay, adaptertest.Behavior{Block: true})
	f.Script(adapter.OpRetrieve, adaptertest.Behavior{Err: errors.New("down")})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	o, err := v.c.Pay(ctx, air.PayRequest{OrderID: held.ID, Payment: *cash()})
	wantCode(t, err, air.CodeAmbiguousOutcome)
	if o.ID != "" {
		t.Fatalf("want the zero order, got %+v", o)
	}
}

func TestIdempotency(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	ctx := context.Background()
	req := air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Hold: true, IdempotencyKey: "k"}
	first, err := v.c.Book(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := v.c.Book(ctx, req)
	if err != nil || again.ID != first.ID || f.Calls(adapter.OpBook) != 1 {
		t.Fatalf("replay %+v %v, calls %d", again, err, f.Calls(adapter.OpBook))
	}
	req.Passengers[0].LastName = "Other"
	_, err = v.c.Book(ctx, req)
	wantCode(t, err, air.CodeIdempotencyKeyReused)

	pay := air.PayRequest{OrderID: first.ID, Payment: *cash(), IdempotencyKey: "k"}
	_, err = v.c.Pay(ctx, pay) // same key, another operation
	wantCode(t, err, air.CodeIdempotencyKeyReused)
	pay.IdempotencyKey = "kp"
	p1, err := v.c.Pay(ctx, pay)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := v.c.Pay(ctx, pay)
	if err != nil || p2.ID != p1.ID || f.Calls(adapter.OpPay) != 1 {
		t.Fatalf("pay replay %v, calls %d", err, f.Calls(adapter.OpPay))
	}
}

// blockPay starts a Pay that waits until the returned func is called, and
// returns once the adapter has been entered.
func blockPay(t *testing.T, f *adaptertest.Fake, c air.Client, req air.PayRequest) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	f.PayFunc = func(ctx context.Context, _ adapter.Conn, in adapter.OrderState, _ air.PayRequest) (adapter.OrderState, error) {
		<-gate
		o := in.Order
		o.Status = air.OrderIssued
		return adapter.OrderState{Order: o, State: in.State}, nil
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := c.Pay(context.Background(), req); err != nil {
			t.Error(err)
		}
	}()
	for f.Calls(adapter.OpPay) == 0 {
		time.Sleep(time.Millisecond)
	}
	return func() { close(gate); wg.Wait() }
}

func TestRequestInProgress(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	held := v.hold(t)
	req := air.PayRequest{OrderID: held.ID, Payment: *cash(), IdempotencyKey: "k"}
	release := blockPay(t, f, v.c, req)
	_, err := v.c.Pay(context.Background(), req)
	wantCode(t, err, air.CodeRequestInProgress)
	release()
}

func TestOrderBusy(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	held := v.hold(t)
	release := blockPay(t, f, v.c, air.PayRequest{OrderID: held.ID, Payment: *cash()})
	_, err := v.c.Pay(context.Background(), air.PayRequest{OrderID: held.ID, Payment: *cash()})
	wantCode(t, err, air.CodeOrderBusy)
	release()
	if _, err := v.c.Pay(context.Background(), air.PayRequest{OrderID: held.ID, Payment: *cash()}); err != nil {
		t.Fatalf("the lease must be released: %v", err)
	}
}

func TestFareCopyAtBook(t *testing.T) {
	v := newEnv(t, fake("fake"))
	offer := v.offer(t)
	o, err := v.c.Book(context.Background(), air.BookRequest{OfferID: offer.ID, Passengers: pax(), Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	fares := o.Items[0].Fares
	if len(fares) != len(offer.Items[0].Fares) {
		t.Fatalf("fares %+v", fares)
	}
	for i, fc := range fares {
		want := offer.Items[0].Fares[i]
		for _, n := range []string{"fare_basis", "booking_class", "cabin", "fare_family", "fare_family_name", "fare_type", "conditions"} {
			if !slices.Contains(fc.FromBooking, n) {
				t.Errorf("fare %d: %s not marked: %v", i, n, fc.FromBooking)
			}
		}
		if fc.FareBasis != want.FareBasis || fc.FareType != air.FarePublished || len(fc.Conditions.Change) == 0 {
			t.Errorf("fare %d not copied: %+v", i, fc)
		}
	}
}

func TestFareCopyAtRetrieve(t *testing.T) {
	f := fake("fake")
	// The supplier keeps only the fare basis of the first component, with a new value.
	f.RetrieveFunc = func(_ context.Context, _ adapter.Conn, in adapter.OrderState) (adapter.OrderState, error) {
		o := in.Order
		o.Items = slices.Clone(o.Items)
		fc := air.FareComponent{SegmentRefs: slices.Clone(o.Items[0].Fares[0].SegmentRefs), FareBasis: "NEWBASIS", FareType: air.FareUnknown}
		o.Items[0].Fares = []air.FareComponent{fc}
		return adapter.OrderState{Order: o, State: in.State}, nil
	}
	v := newEnv(t, f)
	held := v.hold(t)
	got, err := v.c.Retrieve(context.Background(), air.OrderRef{OrderID: held.ID})
	if err != nil {
		t.Fatal(err)
	}
	fc := got.Items[0].Fares[0]
	if fc.FareBasis != "NEWBASIS" || slices.Contains(fc.FromBooking, "fare_basis") {
		t.Errorf("a supplier field must win and stay unmarked: %+v", fc)
	}
	if fc.BookingClass == "" || !slices.Contains(fc.FromBooking, "booking_class") || fc.FareType != air.FarePublished || !slices.Contains(fc.FromBooking, "fare_type") {
		t.Errorf("dropped fields must be filled and marked: %+v", fc)
	}
	rec, _ := v.st.GetOrder(context.Background(), "agency:1", held.ID)
	var stored air.Order
	_ = json.Unmarshal(rec.Body, &stored)
	if stored.Items[0].Fares[0].FareBasis != "NEWBASIS" {
		t.Errorf("the refreshed order must be stored: %+v", stored.Items[0].Fares)
	}
}

func TestFareCopyKeepsEarlierMark(t *testing.T) {
	src := []air.FareComponent{{SegmentRefs: []string{"S1", "S2"}, BookingClass: "K", Net: true, FareType: air.FarePrivate, FromBooking: []string{"booking_class"}}}
	items := []air.OrderItem{{ID: "I1", Kind: air.KindFlight, Fares: []air.FareComponent{{SegmentRefs: []string{"S2", "S1"}}}}}
	copyFares(items, func(air.OrderItem) []air.FareComponent { return src })
	fc := items[0].Fares[0]
	if fc.BookingClass != "K" || !fc.Net || !slices.Equal(fc.FromBooking, []string{"booking_class", "fare_type", "net"}) {
		t.Fatalf("%+v", fc)
	}
}

func TestPriceGuard(t *testing.T) {
	f := fake("fake")
	changed := air.Money{Amount: 99999, Currency: "EUR"}
	f.BookFunc = func(_ context.Context, _ adapter.Conn, _ adapter.OfferState, req air.BookRequest) (adapter.OrderState, error) {
		return adapter.OrderState{}, air.CheckExpectedTotal(req.ExpectedTotal, changed)
	}
	v := newEnv(t, f)
	expected := air.Money{Amount: 1, Currency: "EUR"}
	_, err := v.c.Book(context.Background(), air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Payment: cash(), ExpectedTotal: &expected})
	wantCode(t, err, air.CodePriceChanged)
	var ae *air.Error
	if !errors.As(err, &ae) || ae.NewTotal == nil || *ae.NewTotal != changed {
		t.Fatalf("new total missing: %v", err)
	}
}

// A retry must get the first call's order even after the offer expired, or a
// client whose response was lost would book twice (D40).
func TestReplayAfterOfferExpired(t *testing.T) {
	f := fake("fake")
	f.ShopFunc = func(ctx context.Context, c adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		return func(yield func([]adapter.OfferState, error) bool) {
			os := f.Offer(req, 0)
			os.Offer.ExpiresAt = time.Now().Add(300 * time.Millisecond)
			yield([]adapter.OfferState{os}, nil)
		}
	}
	v := newEnv(t, f)
	req := air.BookRequest{OfferID: v.offer(t).ID, Passengers: pax(), Hold: true, IdempotencyKey: "k1"}
	first, err := v.c.Book(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	again, err := v.c.Book(context.Background(), req)
	if err != nil || again.ID != first.ID {
		t.Fatalf("replay = %q, %v; want order %q", again.ID, err, first.ID)
	}
	if n := f.Calls(adapter.OpBook); n != 1 {
		t.Fatalf("book calls = %d, want 1", n)
	}
}

// A write refused before it reaches the supplier frees its key, so a retry
// with the same key runs (D40).
func TestRefusalFreesKey(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	held := v.hold(t)
	release := blockPay(t, f, v.c, air.PayRequest{OrderID: held.ID, Payment: *cash()})
	req := air.PayRequest{OrderID: held.ID, Payment: *cash(), IdempotencyKey: "k2"}
	_, err := v.c.Pay(context.Background(), req)
	wantCode(t, err, air.CodeOrderBusy)
	release()
	if _, err := v.c.Pay(context.Background(), req); err != nil {
		t.Fatalf("retry with the same key after order_busy: %v", err)
	}
}

// An order whose status the adapter could not map is still sent to the
// supplier on Pay (D42, D43).
func TestPayUnknownStatus(t *testing.T) {
	f := fake("fake")
	v := newEnv(t, f)
	held := v.hold(t)
	rec, err := v.st.GetOrder(context.Background(), "agency:1", held.ID)
	if err != nil {
		t.Fatal(err)
	}
	held.Status = air.OrderUnknown
	rec.Body, _ = json.Marshal(held)
	if err := v.st.PutOrder(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	if _, err := v.c.Pay(context.Background(), air.PayRequest{OrderID: held.ID, Payment: *cash()}); err != nil {
		t.Fatalf("pay on unknown status: %v", err)
	}
}
