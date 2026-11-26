package afklm_test

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
)

const (
	actionPrice    = "http://www.af-klm.com/services/passenger/OfferPrice/offerPrice"
	actionCreate   = "http://www.af-klm.com/services/passenger/ProvideOrderCreate/provideOrderCreate"
	actionRetrieve = "http://www.af-klm.com/services/passenger/OrderRetrieve/orderRetrieve"

	strictSearch = "06 - Offer Price/06 - Offer Price/Strict Search and uspell at offerprice"
	oneWayOffer  = "d36d91b2-bf27-4a9e-ad91-b2bf278a0001"
)

// Differ Payment's retrieve samples have spaces in their names.
const (
	differBefore = "4_OrderRetrieve ( before issuance)RS.xml"
	differAfter  = "6_OrderRetrieve ( after issuance)RS.xml"
)

func eur(n int64) air.Money { return air.Money{Amount: n, Currency: "EUR"} }

// offerState picks the shopped offer with an NDC offer ID.
func offerState(t *testing.T, offers []adapter.OfferState, id string) adapter.OfferState {
	t.Helper()
	for _, o := range offers {
		if decodeBlob(t, o.State).OfferID == id {
			return o
		}
	}
	t.Fatalf("offer %s not found among %d", id, len(offers))
	return adapter.OfferState{}
}

// sampleOfferID is the OfferRefID of a sample's OfferPrice request.
func sampleOfferID(t *testing.T, dir string) string {
	t.Helper()
	return values(t, readSample(t, dir, "2_OfferPriceRQ.xml"))["/Envelope/Body/IATA_OfferPriceRQ/Request/PricedOffer/SelectedOffer/OfferRefID"][0]
}

// requestValues are the texts of an operation request's Request element.
func requestValues(t *testing.T, body []byte, root string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	prefix := "/Envelope/Body/" + root + "/Request/"
	for p, v := range values(t, body) {
		if len(p) > len(prefix) && p[:len(prefix)] == prefix {
			out[p] = v
		}
	}
	return out
}

// createDoc is the part of an OrderCreate request the tests compare.
type createDoc struct {
	Agency string `xml:"Body>IATA_OrderCreateRQ>Party>Sender>TravelAgency>ContactInfoRefID"`
	Offer  struct {
		OfferRefID string
		OwnerCode  string
		Items      []struct {
			OfferItemRefID string
			PaxRefID       []string
		} `xml:"SelectedOfferItem"`
		Shopping string `xml:"ShoppingResponseRefID"`
	} `xml:"Body>IATA_OrderCreateRQ>Request>CreateOrder>SelectedOffer"`
	Contacts []struct {
		ID    string `xml:"ContactInfoID"`
		Email string `xml:"EmailAddress>EmailAddressText"`
		Phone string `xml:"Phone>PhoneNumber"`
	} `xml:"Body>IATA_OrderCreateRQ>Request>DataLists>ContactInfoList>ContactInfo"`
	Pax []struct {
		Contact string `xml:"ContactInfoRefID"`
		Birth   string `xml:"Individual>Birthdate"`
		Given   string `xml:"Individual>GivenName"`
		Surname string `xml:"Individual>Surname"`
		Title   string `xml:"Individual>TitleName"`
		ID      string `xml:"PaxID"`
		PTC     string
	} `xml:"Body>IATA_OrderCreateRQ>Request>DataLists>PaxList>Pax"`
}

func parseCreate(t *testing.T, body []byte) createDoc {
	t.Helper()
	var d createDoc
	if err := xml.Unmarshal(body, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// resolved is a passenger with its contact looked up.
type resolved struct{ ID, PTC, Given, Surname, Title, Birth, Email, Phone string }

func (d createDoc) resolved() []resolved {
	var out []resolved
	for _, p := range d.Pax {
		r := resolved{p.ID, p.PTC, p.Given, p.Surname, p.Title, p.Birth, "", ""}
		for _, c := range d.Contacts {
			if c.ID == p.Contact {
				r.Email, r.Phone = c.Email, c.Phone
			}
		}
		out = append(out, r)
	}
	return out
}

// samplePassengers are the passengers of a sample's OrderCreate request, with refs P1, P2…
func samplePassengers(t *testing.T, dir string) []air.Passenger {
	t.Helper()
	var out []air.Passenger
	for i, r := range parseCreate(t, readSample(t, dir, "3_OrderCreateRQ.xml")).resolved() {
		p := air.Passenger{Ref: "P" + string(rune('1'+i)), Type: r.PTC, Title: r.Title, FirstName: r.Given, LastName: r.Surname}
		p.BirthDate, _ = air.ParseDate(r.Birth)
		if r.Email != "" {
			p.Contacts = append(p.Contacts, air.Contact{Kind: air.ContactEmail, Value: r.Email})
		}
		if r.Phone != "" {
			p.Contacts = append(p.Contacts, air.Contact{Kind: air.ContactPhone, Value: r.Phone})
		}
		out = append(out, p)
	}
	return out
}

func book(rt *fakeTransport, offer adapter.OfferState, req air.BookRequest) (adapter.OrderState, error) {
	return afklm.New().Book(context.Background(), conn(rt), offer, req)
}

func retrieve(rt *fakeTransport, os adapter.OrderState) (adapter.OrderState, error) {
	return afklm.New().Retrieve(context.Background(), conn(rt), os)
}

func TestPriceRequest(t *testing.T) {
	offer := offerState(t, shopSample(t, oneWay), oneWayOffer)
	rt := newTransport().serve(actionPrice, 200, readSample(t, oneWay, "2_OfferPriceRS.xml"))
	if _, err := afklm.New().Price(t.Context(), conn(rt), offer); err != nil {
		t.Fatal(err)
	}
	if len(rt.reqs) != 1 || rt.reqs[0].path != "/W002083/V01" {
		t.Fatalf("requests %+v", rt.reqs)
	}
	const root = "IATA_OfferPriceRQ"
	got := requestValues(t, rt.reqs[0].body, root)
	want := requestValues(t, readSample(t, oneWay, "2_OfferPriceRQ.xml"), root)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request values\n got %v\nwant %v", got, want)
	}
	if v := values(t, rt.reqs[0].body)["/Envelope/Body/"+root+"/Party/Recipient/ORA/AirlineDesigCode"]; !slices.Equal(v, []string{"AF"}) {
		t.Errorf("recipient %v", v)
	}
}

func TestPriceResponse(t *testing.T) {
	offer := offerState(t, shopSample(t, oneWay), oneWayOffer)
	rt := newTransport().serve(actionPrice, 200, readSample(t, oneWay, "2_OfferPriceRS.xml"))
	priced, err := afklm.New().Price(t.Context(), conn(rt), offer)
	if err != nil {
		t.Fatal(err)
	}
	o := priced.Offer
	if o.Total != eur(25688) || len(o.Items) != 1 {
		t.Fatalf("total %s, %d items", o.Total, len(o.Items))
	}
	it := o.Items[0]
	var taxes []string
	for _, tl := range it.Price.Taxes {
		taxes = append(taxes, tl.Code+" "+tl.Amount.String())
	}
	slices.Sort(taxes)
	wantTaxes := []string{"FR 18.90 EUR", "FR 9.86 EUR", "IZ 2.26 EUR", "O4 3.00 EUR", "QX 12.86 EUR", "YR 4.00 EUR"}
	if !slices.Equal(taxes, wantTaxes) {
		t.Errorf("taxes %v", taxes)
	}
	if len(it.Fares) != 1 {
		t.Fatalf("%d fares", len(it.Fares))
	}
	f := it.Fares[0]
	if f.BookingClass != "T" || f.FareBasis != "TYS0BALA" {
		t.Errorf("class %q basis %q", f.BookingClass, f.FareBasis)
	}
	for name, ps := range map[string][]air.Penalty{"change": f.Conditions.Change, "cancel": f.Conditions.Cancel} {
		var timings []air.PenaltyTiming
		for _, p := range ps {
			if p.Status != air.PenaltyNotAllowed {
				t.Errorf("%s: %+v", name, p)
			}
			timings = append(timings, p.Applies)
		}
		slices.Sort(timings)
		if !slices.Equal(timings, []air.PenaltyTiming{air.AfterDeparture, air.BeforeDeparture}) {
			t.Errorf("%s timings %v", name, timings)
		}
	}
	if ns := f.Conditions.NoShow; len(ns) != 1 || ns[0].Status != air.PenaltyNotAllowed {
		t.Errorf("no-show %+v", ns)
	}
	var bag *air.Inclusion
	for i := range f.Inclusions {
		if f.Inclusions[i].Kind == air.ServiceCabinBag {
			bag = &f.Inclusions[i]
		}
	}
	if bag == nil || *bag.Allowance.Pieces != 1 || bag.Allowance.Kilograms == nil || *bag.Allowance.Kilograms != 12 ||
		!slices.Equal(bag.SegmentRefs, []string{"S1"}) || !slices.Equal(bag.PassengerRefs, []string{"P1", "P2"}) {
		t.Errorf("cabin bag %+v", bag)
	}
	if b := decodeBlob(t, priced.State); b.OfferID != oneWayOffer || len(b.Items) != 1 {
		t.Errorf("state %+v", b)
	}
}

// strictState is an offer state for the Strict Search sample's KL offer, whose
// OfferPrice response holds four offers.
func strictState(offerID string) adapter.OfferState {
	b, _ := json.Marshal(map[string]any{
		"offer_id": offerID, "owner": "KL",
		"items":      []map[string]any{{"id": "d91733ca-ca62-4a5d-9733-caca629a5d00", "pax": []string{"PAX1"}}},
		"passengers": []map[string]string{{"ref": "P1", "ptc": "ADT"}},
	})
	return adapter.OfferState{State: adapter.EncodeState(afklm.Name, 1, b)}
}

func TestPriceUpsell(t *testing.T) {
	body := readSample(t, strictSearch, "2_OfferPriceRS.xml")
	const want = "ebc90633-e0dc-43ac-8906-33e0dcf30001"
	priced, err := afklm.New().Price(t.Context(), conn(newTransport().serve(actionPrice, 200, body)), strictState(want))
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeBlob(t, priced.State).OfferID; got != want {
		t.Errorf("priced %s", got)
	}
	_, err = afklm.New().Price(t.Context(), conn(newTransport().serve(actionPrice, 200, body)), strictState("not-in-the-response"))
	var ae *air.Error
	if !errors.As(err, &ae) || ae.Code != air.CodeOfferExpired {
		t.Errorf("missing offer: %v", err)
	}
}

func TestPriceUnreadableState(t *testing.T) {
	rt := newTransport()
	_, err := afklm.New().Price(t.Context(), conn(rt), adapter.OfferState{State: []byte("junk")})
	if !errors.Is(err, adapter.ErrStateUnreadable) || len(rt.reqs) != 0 {
		t.Errorf("err %v, %d requests", err, len(rt.reqs))
	}
}

func TestBookRequest(t *testing.T) {
	for _, dir := range []string{oneWay, differ} {
		t.Run(dir, func(t *testing.T) {
			offer := offerState(t, shopSample(t, dir), sampleOfferID(t, dir))
			rt := newTransport().serve(actionCreate, 200, readSample(t, dir, "3_OrderCreateRS.xml"))
			if _, err := book(rt, offer, air.BookRequest{OfferID: "x", Hold: true, Passengers: samplePassengers(t, dir)}); err != nil {
				t.Fatal(err)
			}
			if len(rt.reqs) != 1 || rt.reqs[0].path != "/W001451/V02" {
				t.Fatalf("requests %+v", rt.reqs)
			}
			got := parseCreate(t, rt.reqs[0].body)
			want := parseCreate(t, readSample(t, dir, "3_OrderCreateRQ.xml"))
			if !reflect.DeepEqual(got.Offer, want.Offer) {
				t.Errorf("selected offer\n got %+v\nwant %+v", got.Offer, want.Offer)
			}
			if !reflect.DeepEqual(got.resolved(), want.resolved()) {
				t.Errorf("passengers\n got %+v\nwant %+v", got.resolved(), want.resolved())
			}
			if got.Agency != "CTC0" || len(got.Contacts) == 0 || got.Contacts[0].ID != "CTC0" ||
				got.Contacts[0].Email != "agency@example.test" || got.Contacts[0].Phone != "+33100000000" {
				t.Errorf("agency contact %q %+v", got.Agency, got.Contacts)
			}
		})
	}
}

func TestBookResponse(t *testing.T) {
	for _, c := range []struct {
		name, dir, ref string
		items          []int64
		segs           [][]string
		limit          string
	}{
		{"one way", oneWay, "AF057U240FEAA", []int64{25688}, [][]string{{"S1"}}, "2024-01-25T10:00:00Z"},
		{"differ", differ, "KL074U241B4BA", []int64{26077, 23477}, [][]string{{"S1", "S2", "S3"}, {"S1", "S2", "S3"}}, "2024-02-19T11:00:00Z"},
		{"instant", instant, "AF057U241AEA3", []int64{10859, 9459}, [][]string{{"S1"}, {"S1"}}, "2024-02-16T00:00:00Z"},
	} {
		t.Run(c.name, func(t *testing.T) {
			offer := offerState(t, shopSample(t, c.dir), sampleOfferID(t, c.dir))
			rt := newTransport().serve(actionCreate, 200, readSample(t, c.dir, "3_OrderCreateRS.xml"))
			os, err := book(rt, offer, air.BookRequest{OfferID: "x", Hold: true, Passengers: samplePassengers(t, c.dir)})
			if err != nil {
				t.Fatal(err)
			}
			o := os.Order
			if o.SupplierRef != c.ref || o.Status != air.OrderOnHold || o.PaymentTimeLimit.Format("2006-01-02T15:04:05Z") != c.limit {
				t.Errorf("order %s %s %s", o.SupplierRef, o.Status, o.PaymentTimeLimit)
			}
			if len(o.Items) != len(c.items) {
				t.Fatalf("%d items", len(o.Items))
			}
			for i, it := range o.Items {
				if it.Kind != air.KindFlight || it.Status != air.ItemHeld || len(it.ID) != 13 || it.ID[0] != 'I' {
					t.Errorf("item %d: %+v", i, it)
				}
				if it.Price.Total != eur(c.items[i]) {
					t.Errorf("item %d total %s", i, it.Price.Total)
				}
				if !slices.Equal(it.SegmentRefs, c.segs[i]) {
					t.Errorf("item %d segments %v", i, it.SegmentRefs)
				}
				if len(it.Fares) == 0 {
					t.Errorf("item %d has no fares", i)
				}
			}
			switch c.name {
			case "one way":
				if got := o.Items[0].PassengerRefs; !slices.Equal(got, []string{"P1", "P2"}) {
					t.Errorf("passengers %v", got)
				}
			case "differ":
				if a, b := o.Items[0].PassengerRefs, o.Items[1].PassengerRefs; len(a) != 1 || len(b) != 1 || a[0] == b[0] {
					t.Errorf("passengers %v %v", a, b)
				}
				if got := len(o.Journeys); got != 2 || len(o.Journeys[0].Segments) != 2 || len(o.Journeys[1].Segments) != 1 {
					t.Errorf("journeys %+v", o.Journeys)
				}
				if o.Journeys[0].Segments[0].Destination != "CDG" {
					t.Errorf("outbound does not go via CDG: %+v", o.Journeys[0].Segments)
				}
			}
			for i, p := range o.Passengers {
				if p.Ref != samplePassengers(t, c.dir)[i].Ref {
					t.Errorf("passenger %d ref %q", i, p.Ref)
				}
			}
		})
	}
}

func TestBookRefusals(t *testing.T) {
	offer := offerState(t, shopSample(t, oneWay), oneWayOffer)
	pax := samplePassengers(t, oneWay)
	extra := append(slices.Clone(pax), air.Passenger{Ref: "P3", Type: "ADT", FirstName: "A", LastName: "B"})
	for _, c := range []struct {
		name string
		req  air.BookRequest
		code air.ErrorCode
	}{
		{"no hold", air.BookRequest{OfferID: "x", Passengers: pax}, air.CodeUnsupported},
		{"missing ref", air.BookRequest{OfferID: "x", Hold: true, Passengers: pax[:1]}, air.CodeInvalidRequest},
		{"extra ref", air.BookRequest{OfferID: "x", Hold: true, Passengers: extra}, air.CodeInvalidRequest},
		{"repeated ref", air.BookRequest{OfferID: "x", Hold: true, Passengers: []air.Passenger{pax[0], pax[0]}}, air.CodeInvalidRequest},
		{"services", air.BookRequest{OfferID: "x", Hold: true, Passengers: pax, Services: []air.ServiceSelection{{ServiceID: "s", PassengerRef: pax[0].Ref}}}, air.CodeUnsupported},
	} {
		t.Run(c.name, func(t *testing.T) {
			rt := newTransport()
			_, err := book(rt, offer, c.req)
			var ae *air.Error
			if !errors.As(err, &ae) || ae.Code != c.code {
				t.Errorf("err %v", err)
			}
			if len(rt.reqs) != 0 {
				t.Errorf("%d requests", len(rt.reqs))
			}
		})
	}
}

func TestRetrieveRequestAndOrders(t *testing.T) {
	for _, c := range []struct {
		name, dir, file string
		status          air.OrderStatus
		limit           bool
		tickets         []string // per item
		coupons         int
	}{
		{"one way", oneWay, "5_OrderRetrieveRS.xml", air.OrderIssued, false, []string{"0572304200264", "0572304200265"}, 1},
		{"differ before", differ, differBefore, air.OrderOnHold, true, nil, 0},
		{"differ after", differ, differAfter, air.OrderIssued, false, []string{"0742102661505", "0742102661506"}, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Book first, so the state under test is the one Book returns.
			offer := offerState(t, shopSample(t, c.dir), sampleOfferID(t, c.dir))
			rt := newTransport().
				serve(actionCreate, 200, readSample(t, c.dir, "3_OrderCreateRS.xml")).
				serve(actionRetrieve, 200, readSample(t, c.dir, c.file))
			booked, err := book(rt, offer, air.BookRequest{OfferID: "x", Hold: true, Passengers: samplePassengers(t, c.dir)})
			if err != nil {
				t.Fatal(err)
			}
			got, err := retrieve(rt, booked)
			if err != nil {
				t.Fatal(err)
			}
			rq := rt.reqs[1]
			rqFile := "5_OrderRetrieveRQ.xml"
			switch c.dir {
			case differ:
				rqFile = "4_OrderRetrieve ( before issuance)RQ.xml"
			}
			const root = "IATA_OrderRetrieveRQ"
			want := requestValues(t, readSample(t, c.dir, rqFile), root)
			if g := requestValues(t, rq.body, root); !reflect.DeepEqual(g, want) {
				t.Errorf("request\n got %v\nwant %v", g, want)
			}
			if rq.path != "/W001724/V02" {
				t.Errorf("path %q", rq.path)
			}
			o := got.Order
			if o.Status != c.status || o.PaymentTimeLimit.IsZero() == c.limit {
				t.Errorf("status %s, limit %s", o.Status, o.PaymentTimeLimit)
			}
			var docs []air.TravelDocument
			for _, it := range o.Items {
				docs = append(docs, it.Documents...)
			}
			if c.tickets == nil && len(docs) != 0 {
				t.Errorf("tickets %+v", docs)
			}
			var nums []string
			for _, d := range docs {
				nums = append(nums, d.Number)
				if d.Kind != air.DocTicket || len(d.Coupons) != c.coupons {
					t.Errorf("document %+v", d)
				}
				for _, cp := range d.Coupons {
					if cp.Status != air.CouponOpen || cp.SegmentRef == "" {
						t.Errorf("coupon %+v", cp)
					}
				}
			}
			slices.Sort(nums)
			if c.tickets != nil && !slices.Equal(nums, c.tickets) {
				t.Errorf("tickets %v", nums)
			}
			if c.name == "one way" {
				// One item, two passengers: each ticket sits on that item, one per passenger.
				if len(o.Items) != 1 || len(o.Items[0].Documents) != 2 || o.Items[0].Documents[0].PassengerRef == o.Items[0].Documents[1].PassengerRef {
					t.Errorf("documents %+v", o.Items)
				}
			}
			// The ID survives a Retrieve.
			if o.Items[0].ID != booked.Order.Items[0].ID {
				t.Errorf("item ID changed: %s, %s", o.Items[0].ID, booked.Order.Items[0].ID)
			}
			if o.Passengers[0].Ref != "P1" || len(o.Passengers[0].Contacts) == 0 {
				t.Errorf("passenger %+v", o.Passengers[0])
			}
		})
	}
}

func TestRetrieveRebuild(t *testing.T) {
	stored := air.Order{SupplierRef: "AF057U240FEAA", Passengers: []air.Passenger{
		{Ref: "adtb", Type: "ADT", FirstName: "adtb", LastName: "distribndc"},
		{Ref: "adta", Type: "ADT", FirstName: "ADTA", LastName: "DISTRIBNDC"},
	}}
	rt := newTransport().serve(actionRetrieve, 200, readSample(t, oneWay, "5_OrderRetrieveRS.xml"))
	got, err := retrieve(rt, adapter.OrderState{Order: stored, State: []byte("junk")})
	if err != nil {
		t.Fatal(err)
	}
	if ps := got.Order.Passengers; ps[0].Ref != "adta" || ps[1].Ref != "adtb" {
		t.Errorf("refs %q %q", ps[0].Ref, ps[1].Ref)
	}
	if v := values(t, rt.reqs[0].body); v["/Envelope/Body/IATA_OrderRetrieveRQ/Request/OrderFilterCriteria/Order/OwnerCode"][0] != "AF" {
		t.Errorf("owner %v", v)
	}
	// The rebuilt state is readable by the next Retrieve.
	rt.serve(actionRetrieve, 200, readSample(t, oneWay, "5_OrderRetrieveRS.xml"))
	if again, err := retrieve(rt, got); err != nil || again.Order.Passengers[0].Ref != "adta" {
		t.Errorf("second retrieve: %v", err)
	}

	// An unmatched passenger keeps its NDC ID.
	stored.Passengers = stored.Passengers[:1]
	rt = newTransport().serve(actionRetrieve, 200, readSample(t, oneWay, "5_OrderRetrieveRS.xml"))
	if got, err = retrieve(rt, adapter.OrderState{Order: stored, State: []byte("junk")}); err != nil {
		t.Fatal(err)
	}
	if ps := got.Order.Passengers; ps[0].Ref != "PAX1" || ps[1].Ref != "adtb" {
		t.Errorf("refs %q %q", ps[0].Ref, ps[1].Ref)
	}

	rt = newTransport()
	_, err = retrieve(rt, adapter.OrderState{Order: air.Order{}, State: []byte("junk")})
	if !errors.Is(err, adapter.ErrStateUnreadable) || len(rt.reqs) != 0 {
		t.Errorf("err %v, %d requests", err, len(rt.reqs))
	}
}

func TestPayStub(t *testing.T) {
	_, err := afklm.New().Pay(t.Context(), conn(newTransport()), adapter.OrderState{}, air.PayRequest{})
	var ae *air.Error
	if !errors.As(err, &ae) || ae.Code != air.CodeUnsupported {
		t.Errorf("err %v", err)
	}
}
