package adapter

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"

	"github.com/anasdeyra/huginn/air"
)

type stub struct{ desc string }

func (s stub) Name() string       { return "stub" }
func (s stub) Descriptor() []byte { return []byte("adapter: stub\nschema: 1\n" + s.desc) }

type shopOnly struct{ stub }

func (shopOnly) Shop(context.Context, Conn, air.SearchRequest) iter.Seq2[[]OfferState, error] {
	return nil
}
func (shopOnly) Price(context.Context, Conn, OfferState) (OfferState, error) {
	return OfferState{}, nil
}

type shopBook struct{ shopOnly }

func (shopBook) Book(context.Context, Conn, OfferState, air.BookRequest) (OrderState, error) {
	return OrderState{}, nil
}
func (shopBook) Pay(context.Context, Conn, OrderState, air.PayRequest) (OrderState, error) {
	return OrderState{}, nil
}
func (shopBook) Retrieve(context.Context, Conn, OrderState) (OrderState, error) {
	return OrderState{}, nil
}

func TestCheck(t *testing.T) {
	ops := "operations:\n  shop: {}\n  price: {}\n  book: {}\n  pay: {}\n  retrieve: {}\n"
	for _, tc := range []struct {
		name string
		a    Adapter
		want string // empty: passes
	}{
		{"lacks Booker", shopOnly{stub{ops}}, "does not implement Booker"},
		{"shop-only descriptor", shopOnly{stub{"operations:\n  shop: {}\n  price: {}\n"}}, ""},
		{"complete", shopBook{shopOnly{stub{ops}}}, ""},
		{"lacks ItineraryPricer", shopOnly{stub{"operations:\n  price: {by_itinerary: true}\n"}}, "ItineraryPricer"},
		{"held override by_itinerary", shopOnly{stub{"operations:\n  price: {held: {by_itinerary: true}}\n"}}, "ItineraryPricer"},
		{"lacks Ancillaries", shopOnly{stub{"operations:\n  seat_map: {}\n"}}, "Ancillaries"},
		{"lacks Exchanger", shopOnly{stub{"operations:\n  reshop: {}\n"}}, "Exchanger"},
		{"lacks PassengerUpdater", shopOnly{stub{"operations:\n  passenger_update: {}\n"}}, "PassengerUpdater"},
		{"lacks Canceller", shopOnly{stub{"operations:\n  cancel: {}\n"}}, "Canceller"},
		{"bad descriptor", shopOnly{stub{"bogus: 1\n"}}, "bogus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Check(tc.a)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCheckNameMismatch(t *testing.T) {
	err := Check(named{stub{}, "other"})
	if err == nil || !strings.Contains(err.Error(), "names adapter") {
		t.Fatal(err)
	}
}

type named struct {
	stub
	n string
}

func (n named) Name() string { return n.n }

func TestState(t *testing.T) {
	blob := EncodeState("afklm-ndc", 2, []byte("pay\x00load"))
	got, err := DecodeState(blob, "afklm-ndc", 2)
	if err != nil || string(got) != "pay\x00load" {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := DecodeState(EncodeState("a", 1, nil), "a", 1); err != nil || len(got) != 0 {
		t.Fatalf("empty payload: %q %v", got, err)
	}
	for _, tc := range []struct {
		name    string
		blob    []byte
		adapter string
		version int
	}{
		{"wrong adapter", blob, "iberia", 2},
		{"wrong version", blob, "afklm-ndc", 3},
		{"empty", nil, "afklm-ndc", 2},
		{"no header", []byte("raw"), "afklm-ndc", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeState(tc.blob, tc.adapter, tc.version); !errors.Is(err, ErrStateUnreadable) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
