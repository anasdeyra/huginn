package adapter

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

const base = `
adapter: t
schema: 1
operations:
  shop:
    trip_types: [one_way, return, multi_city]
    max_passengers: 9
    currency_override: true
  price: {guarantee: until-deadline, by_itinerary: false}
  book: {hold: true, payment: separate}
  pay: {methods: [cash, card]}
  retrieve: {}
  services:
    kinds: [seat, meal, checked_bag]
    when: [shop, held, issued]
    held: {kinds: [seat, meal]}
  reshop: {when: [held, issued]}
limits: {max_tps: 10}
carriers:
  XX:
    operations:
      book: {hold: false}
      reshop: false
`

func load(t *testing.T, y string) Descriptor {
	t.Helper()
	d, err := Load([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLoadExample(t *testing.T) {
	raw, err := os.ReadFile("testdata/example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	if d.Adapter != "amadeus-ndcx" || len(d.Hash()) != 64 {
		t.Fatalf("adapter %q hash %q", d.Adapter, d.Hash())
	}
	if !d.Offered(OpSeatMap, StateShop) || d.Offered(OpReshop, StateShop) || !d.Offered(OpReshop, StateHeld) {
		t.Fatal("when not honoured")
	}
	// held: {kinds: [seat, meal]} overrides only kinds.
	held := Effective(d.Operations.Services.ServicesSettings, d.Operations.Services.Scope, StateHeld)
	if !reflect.DeepEqual(held.Kinds, []string{"seat", "meal"}) || held.ByPassenger == nil || !*held.ByPassenger {
		t.Fatalf("held settings %+v", held)
	}
	if s, ok := d.Shop(StateShop); !ok || *s.MaxSlices != 6 {
		t.Fatalf("shop %+v", s)
	}
	if d.Operations.Book.Payment != "separate" || *d.Limits.TimeoutMS.Write != 30000 {
		t.Fatal("typed reads")
	}
	// Absent flag is unknown (nil), not false (D61).
	if d.Content.Commissions == nil || *d.Content.Commissions {
		t.Fatal("commissions should be false")
	}
	if d.Operations.Price.ByItinerary == nil || *d.Operations.Price.ByItinerary {
		t.Fatal("by_itinerary should be false")
	}
}

func TestLoadRefuses(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"typo", "adapter: a\nschema: 1\noperations:\n  shop: {max_passangers: 1}\n", "max_passangers"},
		{"unknown top key", "adapter: a\nschema: 1\nbogus: 1\n", "bogus"},
		{"bad vocab state", "adapter: a\nschema: 1\noperations:\n  retrieve: {when: [flying]}\n", "flying"},
		{"bad vocab filter", "adapter: a\nschema: 1\noperations:\n  shop: {filters: [colour]}\n", "colour"},
		{"bad payment", "adapter: a\nschema: 1\noperations:\n  book: {payment: later}\n", "later"},
		{"bad held override", "adapter: a\nschema: 1\noperations:\n  cancel: {held: {modes: [vanish]}}\n", "vanish"},
		{"bad sessions", "adapter: a\nschema: 1\nlimits: {sessions: shared}\n", "shared"},
		{"schema 2", "adapter: a\nschema: 2\n", "schema 2"},
		{"no schema", "adapter: a\n", "schema 0"},
		{"no adapter", "schema: 1\n", "adapter is required"},
		{"reserved", "adapter: a\nschema: 1\noperations:\n  split: {}\n", "reserved"},
		{"with-book and pay", "adapter: a\nschema: 1\noperations:\n  book: {payment: with-book}\n  pay: {methods: [card]}\n", "with-book"},
		{"false op in base", "adapter: a\nschema: 1\noperations:\n  reshop: false\n", "must be an object"},
		{"bad carrier key", "adapter: a\nschema: 1\ncarriers:\n  XXX: {}\n", "two-character"},
		{"bad carrier value", "adapter: a\nschema: 1\ncarriers:\n  XX:\n    operations:\n      shop: {filters: [colour]}\n", "colour"},
		{"nested carriers", "adapter: a\nschema: 1\ncarriers:\n  XX:\n    carriers: {YY: {}}\n", "nest"},
		{"duplicate key", "adapter: a\nadapter: b\nschema: 1\n", "already defined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestNarrow(t *testing.T) {
	b := load(t, base)
	for _, tc := range []struct {
		name, restrict string
		check          func(*testing.T, Descriptor)
		wantErr        string
	}{
		{"list intersection keeps base order", "operations: {shop: {trip_types: [return, one_way, bogus]}}", func(t *testing.T, d Descriptor) {
			if got := d.Operations.Shop.TripTypes; !reflect.DeepEqual(got, []string{"one_way", "return"}) {
				t.Fatal(got)
			}
		}, ""},
		{"maps merge key by key", "operations: {pay: {methods: [cash]}, shop: {max_passengers: 4}}", func(t *testing.T, d Descriptor) {
			s := d.Operations.Shop
			if *s.MaxPassengers != 4 || !*s.CurrencyOverride || len(s.TripTypes) != 3 || len(d.Operations.Pay.Methods) != 1 {
				t.Fatalf("%+v", s)
			}
		}, ""},
		{"true to false", "operations: {shop: {currency_override: false}}", func(t *testing.T, d Descriptor) {
			if *d.Operations.Shop.CurrencyOverride {
				t.Fatal("still true")
			}
		}, ""},
		{"false stays false", "operations: {price: {by_itinerary: true}}", func(t *testing.T, d Descriptor) {
			if *d.Operations.Price.ByItinerary {
				t.Fatal("widened")
			}
		}, ""},
		{"operation removed", "operations: {reshop: false}", func(t *testing.T, d Descriptor) {
			if d.Operations.Reshop != nil || d.Offered(OpReshop, StateHeld) {
				t.Fatal("still offered")
			}
		}, ""},
		{"false on absent operation stays absent", "operations: {cancel: false}", func(t *testing.T, d Descriptor) {
			if d.Operations.Cancel != nil {
				t.Fatal("added")
			}
		}, ""},
		{"number takes min", "operations: {shop: {max_passengers: 4}}\nlimits: {max_tps: 50}", func(t *testing.T, d Descriptor) {
			if *d.Operations.Shop.MaxPassengers != 4 || *d.Limits.MaxTPS != 10 {
				t.Fatal("min")
			}
		}, ""},
		{"string mismatch fails", "operations: {book: {payment: with-book}}", nil, "with-book"},
		{"adapter mismatch fails", "adapter: other", nil, "other"},
		{"absent key dropped", "operations: {shop: {max_slices: 3}, cancel: {modes: [void]}}", func(t *testing.T, d Descriptor) {
			if d.Operations.Shop.MaxSlices != nil || d.Operations.Cancel != nil {
				t.Fatal("not dropped")
			}
		}, ""},
		{"false on absent flag kept", "operations: {reshop: {by_passenger: false}}", func(t *testing.T, d Descriptor) {
			if f := d.Operations.Reshop.ByPassenger; f == nil || *f {
				t.Fatal("unknown not turned to unsupported")
			}
		}, ""},
		{"top-level list narrows the held override", "operations: {services: {kinds: [seat, checked_bag]}}", func(t *testing.T, d Descriptor) {
			sv := d.Operations.Services
			if !reflect.DeepEqual(sv.Kinds, []string{"seat", "checked_bag"}) || !reflect.DeepEqual(sv.Held.Kinds, []string{"seat"}) {
				t.Fatalf("%+v held %+v", sv.ServicesSettings, sv.Held)
			}
		}, ""},
		{"held override narrowed", "operations: {services: {held: {kinds: [meal, pet]}}}", func(t *testing.T, d Descriptor) {
			sv := d.Operations.Services
			if !reflect.DeepEqual(sv.Held.Kinds, []string{"meal"}) || len(sv.Kinds) != 3 {
				t.Fatalf("%+v held %+v", sv.ServicesSettings, sv.Held)
			}
		}, ""},
		{"held flag on a base with no override", "operations: {reshop: {held: {all_segments: false}}}", func(t *testing.T, d Descriptor) {
			r := d.Operations.Reshop
			if r.Held == nil || *r.Held.AllSegments {
				t.Fatal("held override lost")
			}
		}, ""},
		{"when narrows a bare entry", "operations: {pay: {when: [held]}}", func(t *testing.T, d Descriptor) {
			if d.Offered(OpPay, StateShop) || !d.Offered(OpPay, StateHeld) {
				t.Fatal("when")
			}
		}, ""},
		{"carriers refused", "carriers: {XX: {}}", nil, "carriers"},
		{"result with unknown key refused", "operations: {shop: {max_passengers: 4}}\nbogus: false", nil, "bogus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := b.Narrow([]byte(tc.restrict))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, d)
			noop := tc.name == "false stays false" || tc.name == "false on absent operation stays absent" || tc.name == "absent key dropped"
			if noop == (d.Hash() != b.Hash()) {
				t.Fatalf("hash changed=%v, want %v", d.Hash() != b.Hash(), !noop)
			}
		})
	}
}

func TestNarrowNoOpKeepsHash(t *testing.T) {
	b := load(t, base)
	d, err := b.Narrow([]byte("operations: {shop: {trip_types: [one_way, return, multi_city], currency_override: true}}\nlimits: {max_tps: 99}"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Hash() != b.Hash() {
		t.Fatal("no-op restrict changed hash")
	}
}

func TestCarrier(t *testing.T) {
	d, err := load(t, base).Carrier("XX")
	if err != nil {
		t.Fatal(err)
	}
	if *d.Operations.Book.Hold || d.Operations.Reshop != nil || d.Carriers != nil {
		t.Fatalf("%+v", d.Operations.Book)
	}
}

func TestHash(t *testing.T) {
	a := load(t, "adapter: a\nschema: 1\noperations:\n  shop: {trip_types: [one_way], max_passengers: 3}\n  retrieve: {}\n")
	b := load(t, "# comment\nschema:   1\noperations: {retrieve: {}, shop: {max_passengers: 3,\n  trip_types: [one_way]}}\nadapter: \"a\"\n")
	if a.Hash() != b.Hash() || string(a.JSON()) != string(b.JSON()) {
		t.Fatalf("hash differs:\n%s\n%s", a.JSON(), b.JSON())
	}
	want := `{"adapter":"a","operations":{"retrieve":{},"shop":{"max_passengers":3,"trip_types":["one_way"]}},"schema":1}`
	if string(a.JSON()) != want {
		t.Fatalf("canonical json %s", a.JSON())
	}
	n, err := a.Narrow([]byte("operations: {shop: {max_passengers: 2}}"))
	if err != nil || n.Hash() == a.Hash() {
		t.Fatalf("narrowing did not change hash: %v", err)
	}
}
