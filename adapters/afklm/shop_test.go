package afklm_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
)

type blob struct {
	OfferID string `json:"offer_id"`
	Owner   string `json:"owner"`
	Items   []struct {
		ID  string   `json:"id"`
		Pax []string `json:"pax"`
	} `json:"items"`
	Passengers []struct{ Ref, PTC string } `json:"passengers"`
}

func decodeBlob(t *testing.T, state []byte) blob {
	t.Helper()
	payload, err := adapter.DecodeState(state, afklm.Name, 1)
	if err != nil {
		t.Fatal(err)
	}
	var b blob
	if err := json.Unmarshal(payload, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// shopSample runs Shop over a sample's response for the passengers of its request.
func shopSample(t *testing.T, dir string) []adapter.OfferState {
	t.Helper()
	rq := values(t, readSample(t, dir, "1_AirShoppingRQ.xml"))
	var types []string
	for p, v := range rq {
		if len(p) > 4 && p[len(p)-4:] == "/PTC" {
			types = append(types, v...)
		}
	}
	rt := newTransport().serve(actionShopping, 200, readSample(t, dir, "1_AirShoppingRS.xml"))
	offers, err := shop(rt, search(types...))
	if err != nil {
		t.Fatal(err)
	}
	return offers
}

func TestShopSamples(t *testing.T) {
	for _, c := range []struct {
		name, dir string
		want      int
	}{
		{"one way", oneWay, 68}, {"open jaw", openJaw, 168}, {"multicity", multiCity, 12},
		{"instant payment", instant, 16}, {"differ payment", differ, 48}, {"card without surcharge", cardNoFee, 504},
	} {
		t.Run(c.name, func(t *testing.T) {
			offers := shopSample(t, c.dir)
			if len(offers) != c.want {
				t.Fatalf("kept %d offers, want %d", len(offers), c.want)
			}
			for _, os := range offers {
				o := os.Offer
				var sum air.Money
				for i, it := range o.Items {
					if err := it.Price.Validate(); err != nil {
						t.Fatalf("offer item price: %v", err)
					}
					if i == 0 {
						sum = it.Price.Total
					} else if s, err := sum.Add(it.Price.Total); err != nil {
						t.Fatal(err)
					} else {
						sum = s
					}
					for _, f := range it.Fares {
						if f.FareBasis == "" || f.FareFamily == "" || f.FareType != air.FarePublished {
							t.Fatalf("fare component incomplete: %+v", f)
						}
					}
				}
				if sum != o.Total {
					t.Fatalf("items add up to %s, offer says %s", sum, o.Total)
				}
				for _, j := range o.Journeys {
					for _, s := range j.Segments {
						if s.DepartureAt.Location().String() == "UTC" || s.ArrivalAt.Location().String() == "UTC" {
							t.Fatalf("segment %s has a UTC time", s.Ref)
						}
					}
				}
				if b := decodeBlob(t, os.State); b.OfferID == "" || len(b.Items) != len(o.Items) {
					t.Fatalf("bad state blob %+v", b)
				}
			}
		})
	}
}

func TestKnownOffer(t *testing.T) {
	var got *adapter.OfferState
	offers := shopSample(t, oneWay)
	for i := range offers {
		if decodeBlob(t, offers[i].State).OfferID == "d36d91b2-bf27-4a9e-ad91-b2bf278a0001" {
			got = &offers[i]
		}
	}
	if got == nil {
		t.Fatal("offer not found")
	}
	o := got.Offer
	eur := func(n int64) air.Money { return air.Money{Amount: n, Currency: "EUR"} }
	if o.Total != eur(25688) {
		t.Errorf("total %s", o.Total)
	}
	if len(o.Items) != 1 {
		t.Fatalf("%d items", len(o.Items))
	}
	it := o.Items[0]
	if len(it.PassengerRefs) != 2 || it.PassengerRefs[0] != "P1" || it.PassengerRefs[1] != "P2" {
		t.Errorf("passengers %v", it.PassengerRefs)
	}
	if it.Price.Base != eur(20600) || len(it.Price.Taxes) != 1 || it.Price.Taxes[0] != (air.TaxLine{Amount: eur(5088)}) {
		t.Errorf("price %+v", it.Price)
	}
	if len(o.Journeys) != 1 || len(o.Journeys[0].Segments) != 1 {
		t.Fatalf("journeys %+v", o.Journeys)
	}
	s := o.Journeys[0].Segments[0]
	if s.Ref != "S1" || s.Marketing != (air.Flight{Carrier: "AF", Number: "8270"}) || s.Origin != "NCE" || s.Destination != "AMS" {
		t.Errorf("segment %+v", s)
	}
	if s.Operating == nil || s.Operating.Carrier != "WA" {
		t.Errorf("operating %+v", s.Operating)
	}
	if want := "2024-02-25T06:30:00+01:00"; s.DepartureAt.Format("2006-01-02T15:04:05Z07:00") != want {
		t.Errorf("departure %s, want %s", s.DepartureAt.Format("2006-01-02T15:04:05Z07:00"), want)
	}
	if len(it.Fares) != 1 {
		t.Fatalf("%d fares", len(it.Fares))
	}
	f := it.Fares[0]
	if f.FareFamily != "Light" || f.FareFamilyName != "Light" || f.FareBasis != "TYS0BALA" || f.Cabin != air.CabinEconomy || f.FareType != air.FarePublished {
		t.Errorf("fare %+v", f)
	}
	if len(f.Conditions.Change) != 1 || f.Conditions.Change[0].Status != air.PenaltyNotAllowed || f.Conditions.Change[0].Fee != nil {
		t.Errorf("change %+v", f.Conditions.Change)
	}
	if want := time.Date(2024, 1, 18, 8, 36, 50, 353e6, time.UTC); !o.ExpiresAt.Equal(want) {
		t.Errorf("expiry %s", o.ExpiresAt)
	}
}

func TestInstantPaymentItems(t *testing.T) {
	for _, os := range shopSample(t, instant) {
		items := os.Offer.Items
		if len(items) != 2 || items[0].PassengerRefs[0] != "P1" || items[1].PassengerRefs[0] != "P2" {
			t.Fatalf("items %+v", items)
		}
		b := decodeBlob(t, os.State)
		if b.Passengers[0].PTC != "ADT" || b.Passengers[1].PTC != "CHD" || b.Items[1].Pax[0] != "PAX2" {
			t.Fatalf("state %+v", b)
		}
	}
}

// A bag entry can list several journeys, and a fare component can span them:
// this open-jaw Business offer has one component on S1 and S2, with two
// checked bags on both journeys for all three passengers.
func TestBagsAcrossJourneys(t *testing.T) {
	var got *adapter.OfferState
	offers := shopSample(t, openJaw)
	for i := range offers {
		if decodeBlob(t, offers[i].State).OfferID == "bf283c10-f009-45cd-a83c-10f009b50006" {
			got = &offers[i]
		}
	}
	if got == nil {
		t.Fatal("offer not found")
	}
	for k, want := range [][]string{{"P1", "P2"}, {"P3"}} {
		f := got.Offer.Items[k].Fares
		if len(f) != 1 || len(f[0].Inclusions) != 1 {
			t.Fatalf("item %d fares %+v", k, f)
		}
		in := f[0].Inclusions[0]
		if in.Kind != air.ServiceCheckedBag || in.Allowance == nil || in.Allowance.Pieces == nil || *in.Allowance.Pieces != 2 ||
			!slices.Equal(in.SegmentRefs, []string{"S1", "S2"}) || !slices.Equal(in.PassengerRefs, want) {
			t.Errorf("item %d inclusion %+v", k, in)
		}
	}
}
