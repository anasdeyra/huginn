package adaptertest

import (
	"context"
	"errors"
	"testing"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

func TestFakeIsValid(t *testing.T) {
	if err := adapter.Check(&Fake{}); err != nil {
		t.Fatal(err)
	}
}

func TestFakeOrderFlow(t *testing.T) {
	f := &Fake{}
	ctx := context.Background()
	req := air.SearchRequest{
		Slices:     []air.Slice{{Origin: "CDG", Destination: "JFK", Date: air.Date{Year: 2027, Month: 3, Day: 10}}, {Origin: "JFK", Destination: "CDG", Date: air.Date{Year: 2027, Month: 3, Day: 17}}},
		Passengers: []air.PassengerSpec{{Type: "ADT", Ref: "P1"}, {Type: "ADT", Ref: "P2"}},
	}
	var offers []adapter.OfferState
	for b, err := range f.Shop(ctx, adapter.Conn{ID: "c"}, req) {
		if err != nil {
			t.Fatal(err)
		}
		offers = b
	}
	o := offers[0].Offer
	if len(offers) != 3 || len(o.Journeys) != 2 || len(o.Journeys[0].Segments) != 2 || len(o.Items) != 1 {
		t.Fatalf("offers %d, journeys %d", len(offers), len(o.Journeys))
	}
	if err := o.Items[0].Price.Validate(); err != nil || o.Items[0].Price.Total != o.Total {
		t.Fatalf("price: %v", err)
	}
	if o.ExpiresAt.IsZero() || o.Items[0].Fares[0].FareBasis == "" || o.Items[0].Fares[0].FareFamily == "" {
		t.Fatal("offer is missing realistic fields")
	}

	book, err := f.Book(ctx, adapter.Conn{ID: "c"}, offers[0], air.BookRequest{Hold: true})
	if err != nil || book.Order.Status != air.OrderOnHold || book.Order.Items[0].Status != air.ItemHeld {
		t.Fatalf("book %+v, %v", book.Order.Status, err)
	}
	book.Order.ID = "engine-id"
	paid, err := f.Pay(ctx, adapter.Conn{ID: "c"}, book, air.PayRequest{})
	if err != nil || paid.Order.Status != air.OrderIssued || paid.Order.Items[0].Status != air.ItemIssued || len(paid.Order.Items[0].Documents) != 2 || paid.Order.ID != "engine-id" {
		t.Fatalf("pay %+v, %v", paid.Order, err)
	}
	got, err := f.Retrieve(ctx, adapter.Conn{ID: "c"}, paid)
	if err != nil || got.Order.Status != air.OrderIssued {
		t.Fatalf("retrieve %+v, %v", got.Order, err)
	}
	if _, err := f.Retrieve(ctx, adapter.Conn{}, adapter.OrderState{State: []byte("junk")}); !errors.Is(err, adapter.ErrStateUnreadable) {
		t.Fatalf("junk state: %v", err)
	}
	for op, want := range map[adapter.Operation]int{adapter.OpShop: 1, adapter.OpBook: 1, adapter.OpPay: 1, adapter.OpRetrieve: 2} {
		if f.Calls(op) != want {
			t.Fatalf("%s calls %d", op, f.Calls(op))
		}
	}
}
