package air

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestMoneyAdd(t *testing.T) {
	got, err := Money{100, "EUR"}.Add(Money{50, "EUR"})
	if err != nil || got != (Money{150, "EUR"}) {
		t.Fatalf("Add = %v, %v", got, err)
	}
	if _, err := (Money{1, "EUR"}).Add(Money{1, "USD"}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("Add mismatch err = %v", err)
	}
	if _, err := (Money{1, "EUR"}).Sub(Money{1, "USD"}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("Sub mismatch err = %v", err)
	}
	if got, _ := (Money{1, "EUR"}).Sub(Money{3, "EUR"}); got.Amount != -2 {
		t.Errorf("Sub = %v", got)
	}
}

func TestParseMoney(t *testing.T) {
	tests := []struct {
		in, cur string
		want    Money
		wantErr bool
	}{
		{"123.45", "EUR", Money{12345, "EUR"}, false},
		{"123", "EUR", Money{12300, "EUR"}, false},
		{"123.4", "EUR", Money{12340, "EUR"}, false},
		{"-0.05", "EUR", Money{-5, "EUR"}, false},
		{"12.00", "EUR", Money{1200, "EUR"}, false},
		{"12.000", "EUR", Money{1200, "EUR"}, false}, // trailing zeros lose nothing
		{"1.005", "EUR", Money{}, true},
		{"1500", "JPY", Money{1500, "JPY"}, false},
		{"1500.5", "JPY", Money{}, true},
		{"1.234", "KWD", Money{1234, "KWD"}, false},
		{"1.2345", "KWD", Money{}, true},
		{"1.234", "TND", Money{1234, "TND"}, false},
		{"1.2341", "TND", Money{}, true},
		{"1.0001", "CLF", Money{10001, "CLF"}, false},
		{"1.00", "XXX", Money{}, true},
		{"1.00", "eur", Money{}, true},
		{"", "EUR", Money{}, true},
		{"1.", "EUR", Money{}, true},
		{".5", "EUR", Money{}, true},
		{"1,5", "EUR", Money{}, true},
		{"99999999999999999999", "EUR", Money{}, true},
	}
	for _, tt := range tests {
		got, err := ParseMoney(tt.in, tt.cur)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseMoney(%q, %q) = %v, %v", tt.in, tt.cur, got, err)
		}
	}
}

func TestMoneyString(t *testing.T) {
	tests := []struct {
		m    Money
		want string
	}{
		{Money{12345, "EUR"}, "123.45 EUR"},
		{Money{5, "EUR"}, "0.05 EUR"},
		{Money{-5, "EUR"}, "-0.05 EUR"},
		{Money{1500, "JPY"}, "1500 JPY"},
		{Money{1234, "KWD"}, "1.234 KWD"},
		{Money{7, "KWD"}, "0.007 KWD"},
		{Money{10001, "CLF"}, "1.0001 CLF"},
	}
	for _, tt := range tests {
		if got := tt.m.String(); got != tt.want {
			t.Errorf("%#v.String() = %q, want %q", tt.m, got, tt.want)
		}
	}
}

func TestCurrencyDecimals(t *testing.T) {
	for cur, want := range map[string]int{"EUR": 2, "JPY": 0, "KRW": 0, "KWD": 3, "BHD": 3, "TND": 3, "CLF": 4} {
		if got, ok := CurrencyDecimals(cur); !ok || got != want {
			t.Errorf("CurrencyDecimals(%s) = %d, %v", cur, got, ok)
		}
	}
	if _, ok := CurrencyDecimals("NUC"); ok {
		t.Error("NUC must not be a currency")
	}
}

func TestPriceValidate(t *testing.T) {
	eur := func(n int64) Money { return Money{n, "EUR"} }
	tests := []struct {
		name    string
		p       Price
		wantErr bool
	}{
		{"ok", Price{Base: eur(100), Taxes: []TaxLine{{"FR", eur(20)}, {"YQ", eur(30)}}, Total: eur(150)}, false},
		{"no taxes", Price{Base: eur(100), Total: eur(100)}, false},
		{"wrong sum", Price{Base: eur(100), Taxes: []TaxLine{{"FR", eur(20)}}, Total: eur(150)}, true},
		{"tax currency", Price{Base: eur(100), Taxes: []TaxLine{{"FR", Money{20, "USD"}}}, Total: eur(120)}, true},
		{"base currency", Price{Base: Money{100, "USD"}, Total: eur(100)}, true},
		{"unknown currency", Price{Base: Money{1, "XXX"}, Total: Money{1, "XXX"}}, true},
		{"filed base ignored", Price{Base: eur(100), Total: eur(100), FiledBase: &Money{999, "USD"}}, false},
	}
	for _, tt := range tests {
		if err := tt.p.Validate(); (err != nil) != tt.wantErr {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

func seg(carrier, num, origin, dep string) Segment {
	d, _ := time.Parse(time.RFC3339, dep)
	return Segment{Marketing: Flight{carrier, num}, Origin: origin, DepartureAt: d}
}

func TestItineraryKey(t *testing.T) {
	a := []Segment{seg("AF", "0123", "CDG", "2027-03-14T10:25:00+01:00"), seg("AF", "7", "JFK", "2027-03-20T23:50:00-04:00")}
	b := []Segment{seg("AF", "123", "CDG", "2027-03-14T10:25:00+01:00"), seg("AF", "0007", "JFK", "2027-03-20T23:50:00-04:00")}
	if ItineraryKey(a) != ItineraryKey(b) {
		t.Errorf("leading zeros differ: %q vs %q", ItineraryKey(a), ItineraryKey(b))
	}
	if want := "AF123:CDG:2027-03-14|AF7:JFK:2027-03-20"; ItineraryKey(a) != want {
		t.Errorf("key = %q, want %q", ItineraryKey(a), want)
	}
	// Codeshare: same metal, other marketing number or carrier.
	for _, c := range [][]Segment{
		{seg("KL", "123", "CDG", "2027-03-14T10:25:00+01:00")},
		{seg("AF", "6123", "CDG", "2027-03-14T10:25:00+01:00")},
	} {
		if ItineraryKey(c) == ItineraryKey(a[:1]) {
			t.Errorf("codeshare merged: %q", ItineraryKey(c))
		}
	}
	// The local date counts, not the UTC date.
	late := []Segment{seg("AF", "1", "CDG", "2027-03-14T00:30:00+01:00")}
	if got := ItineraryKey(late); got != "AF1:CDG:2027-03-14" {
		t.Errorf("local date lost: %q", got)
	}
	if got := ItineraryKey([]Segment{seg("AF", "000", "CDG", "2027-03-14T10:00:00Z")}); got != "AF0:CDG:2027-03-14" {
		t.Errorf("zero flight number: %q", got)
	}
}

func TestDeriveOrderStatus(t *testing.T) {
	items := func(s ...ItemStatus) []OrderItem {
		var out []OrderItem
		for _, st := range s {
			out = append(out, OrderItem{Status: st})
		}
		return out
	}
	tests := []struct {
		name string
		in   []OrderItem
		want OrderStatus
	}{
		{"issued", items(ItemIssued, ItemIssued), OrderIssued},
		{"issued beats held", items(ItemHeld, ItemIssued), OrderIssued},
		{"issued and refunded", items(ItemIssued, ItemRefunded), OrderIssued},
		{"held", items(ItemHeld, ItemCancelled), OrderOnHold},
		{"all voided", items(ItemVoided, ItemVoided), OrderVoided},
		{"all refunded", items(ItemRefunded), OrderRefunded},
		{"all cancelled", items(ItemCancelled, ItemCancelled), OrderCancelled},
		{"mixed closed", items(ItemRefunded, ItemCancelled), OrderClosed},
		{"mixed closed 2", items(ItemVoided, ItemRefunded, ItemCancelled), OrderClosed},
		{"unknown", items(ItemUnknown, ItemCancelled), OrderUnknown},
		{"issued beats unknown", items(ItemUnknown, ItemIssued), OrderIssued},
		{"none", nil, OrderUnknown},
	}
	for _, tt := range tests {
		if got := DeriveOrderStatus(tt.in); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestPublic(t *testing.T) {
	offer := func(types ...FareType) Offer {
		var fares []FareComponent
		for _, ft := range types {
			fares = append(fares, FareComponent{FareType: ft})
		}
		return Offer{Items: []OfferItem{{Fares: fares}}}
	}
	tests := []struct {
		name string
		o    Offer
		want bool
	}{
		{"published", offer(FarePublished, FarePublished), true},
		{"mixed", offer(FarePublished, FareCorporate), false},
		{"private", offer(FarePrivate), false},
		{"unknown", offer(FareUnknown), false},
		{"no fares", Offer{}, false},
		{"across items", Offer{Items: []OfferItem{{Fares: []FareComponent{{FareType: FarePublished}}}, {Fares: []FareComponent{{FareType: FarePrivate}}}}}, false},
	}
	for _, tt := range tests {
		if got := tt.o.Public(); got != tt.want {
			t.Errorf("%s: Public = %v", tt.name, got)
		}
	}
}

func TestCardRedaction(t *testing.T) {
	c := Card{Number: "4111111111111111", Expiry: "1230", CVV: "123", Brand: "VI",
		HolderName: "ANA SECRET", HolderAddress: "1 Secret St", HolderEmail: "a@secret.example"}
	secrets := []string{"4111", "1230", "123", "VI", "SECRET", "secret"}
	check := func(label, out string) {
		t.Helper()
		if !strings.Contains(out, "REDACTED") {
			t.Errorf("%s: no redaction marker in %q", label, out)
		}
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("%s leaks %q: %q", label, s, out)
			}
		}
	}
	p := Payment{Kind: PaymentCard, Card: &c}
	for _, v := range []any{c, &c} {
		check("%v", fmt.Sprintf("%v", v))
		check("%+v", fmt.Sprintf("%+v", v))
		check("%#v", fmt.Sprintf("%#v", v))
		check("%s", fmt.Sprintf("%s", v))
	}
	check("payment %+v", fmt.Sprintf("%+v", struct{ C Card }{c}))
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	check("json", string(b))
	b, _ = json.Marshal(c)
	check("json card", string(b))

	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("pay", "card", c, "payment", p)
	check("slog json", buf.String())
	buf.Reset()
	slog.New(slog.NewTextHandler(&buf, nil)).Info("pay", "card", &c)
	check("slog text", buf.String())

	var back Card
	if err := json.Unmarshal([]byte(`{"number":"4111","cvv":"9"}`), &back); err != nil || back.Number != "4111" || back.CVV != "9" {
		t.Errorf("decode = %+v, %v", back, err)
	}
}

func TestCheckExpectedTotal(t *testing.T) {
	eur := func(n int64) *Money { return &Money{n, "EUR"} }
	tests := []struct {
		name     string
		expected *Money
		actual   Money
		wantErr  bool
	}{
		{"nil", nil, Money{100, "EUR"}, false},
		{"equal", eur(100), Money{100, "EUR"}, false},
		{"higher", eur(100), Money{120, "EUR"}, true},
		{"lower", eur(100), Money{80, "EUR"}, true},
		{"currency", eur(100), Money{100, "USD"}, true},
	}
	for _, tt := range tests {
		err := CheckExpectedTotal(tt.expected, tt.actual)
		if !tt.wantErr {
			if err != nil {
				t.Errorf("%s: err = %v", tt.name, err)
			}
			continue
		}
		var e *Error
		if !errors.As(err, &e) || e.Code != CodePriceChanged || e.NewTotal == nil || *e.NewTotal != tt.actual {
			t.Errorf("%s: err = %#v", tt.name, err)
		}
		if !errors.Is(err, &Error{Code: CodePriceChanged}) {
			t.Errorf("%s: errors.Is by code failed", tt.name)
		}
	}
}

func intp(n int) *int { return &n }

func validSearch() SearchRequest {
	return SearchRequest{
		Slices:     []Slice{{"PAR", "NYC", Date{2027, 3, 14}}},
		Passengers: []PassengerSpec{{Ref: "p1", Type: "ADT"}},
	}
}

func validBook() BookRequest {
	return BookRequest{
		OfferID:    "o1",
		Passengers: []Passenger{{Ref: "p1", Type: "ADT", FirstName: "A", LastName: "B"}},
		Payment:    &Payment{Kind: PaymentCash},
	}
}

func TestRequestValidate(t *testing.T) {
	card := &Payment{Kind: PaymentCard, Card: &Card{Number: "4", Expiry: "1230"}}
	tests := []struct {
		name string
		mod  func() error
		want bool // an invalid_request error
	}{
		{"search ok", func() error { return validSearch().Validate() }, false},
		{"search infant age 0", func() error {
			r := validSearch()
			r.Passengers = append(r.Passengers, PassengerSpec{Type: "INF", Age: intp(0)})
			return r.Validate()
		}, false},
		{"search no slices", func() error { r := validSearch(); r.Slices = nil; return r.Validate() }, true},
		{"search bad date", func() error { r := validSearch(); r.Slices[0].Date = Date{2027, 2, 30}; return r.Validate() }, true},
		{"search zero date", func() error { r := validSearch(); r.Slices[0].Date = Date{}; return r.Validate() }, true},
		{"search no origin", func() error { r := validSearch(); r.Slices[0].Origin = ""; return r.Validate() }, true},
		{"search no passengers", func() error { r := validSearch(); r.Passengers = nil; return r.Validate() }, true},
		{"search CHD no age", func() error {
			r := validSearch()
			r.Passengers = append(r.Passengers, PassengerSpec{Ref: "p2", Type: "CHD"})
			return r.Validate()
		}, true},
		{"search INF no age", func() error {
			r := validSearch()
			r.Passengers = append(r.Passengers, PassengerSpec{Ref: "p2", Type: "INF"})
			return r.Validate()
		}, true},
		{"search duplicate ref", func() error {
			r := validSearch()
			r.Passengers = append(r.Passengers, PassengerSpec{Ref: "p1", Type: "ADT"})
			return r.Validate()
		}, true},
		{"search bad cabin", func() error { r := validSearch(); r.Cabin = "steerage"; return r.Validate() }, true},
		{"book ok", func() error { return validBook().Validate() }, false},
		{"book hold no payment", func() error { r := validBook(); r.Payment = nil; r.Hold = true; return r.Validate() }, false},
		{"book no payment", func() error { r := validBook(); r.Payment = nil; return r.Validate() }, true},
		{"book card ok", func() error { r := validBook(); r.Payment = card; return r.Validate() }, false},
		{"book card missing", func() error { r := validBook(); r.Payment = &Payment{Kind: PaymentCard}; return r.Validate() }, true},
		{"book bad payment kind", func() error { r := validBook(); r.Payment = &Payment{Kind: "gold"}; return r.Validate() }, true},
		{"book no offer", func() error { r := validBook(); r.OfferID = ""; return r.Validate() }, true},
		{"book no passengers", func() error { r := validBook(); r.Passengers = nil; return r.Validate() }, true},
		{"book duplicate ref", func() error {
			r := validBook()
			r.Passengers = append(r.Passengers, r.Passengers[0])
			return r.Validate()
		}, true},
		{"book no name", func() error { r := validBook(); r.Passengers[0].LastName = ""; return r.Validate() }, true},
		{"book service unknown passenger", func() error {
			r := validBook()
			r.Services = []ServiceSelection{{ServiceID: "s", PassengerRef: "p9"}}
			return r.Validate()
		}, true},
		{"book bad expected currency", func() error { r := validBook(); r.ExpectedTotal = &Money{1, "XXX"}; return r.Validate() }, true},
		{"pay ok", func() error { return PayRequest{OrderID: "x", Payment: *card}.Validate() }, false},
		{"pay no order", func() error { return PayRequest{Payment: *card}.Validate() }, true},
		{"pay no payment", func() error { return PayRequest{OrderID: "x"}.Validate() }, true},
	}
	for _, tt := range tests {
		err := tt.mod()
		var e *Error
		got := errors.As(err, &e) && e.Code == CodeInvalidRequest
		if got != tt.want || (err != nil) != tt.want {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

func TestDateJSON(t *testing.T) {
	var s Slice
	if err := json.Unmarshal([]byte(`{"origin":"PAR","destination":"NYC","date":"2027-03-14"}`), &s); err != nil || s.Date != (Date{2027, 3, 14}) {
		t.Fatalf("decode = %+v, %v", s, err)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"date":"2027-03-14"`) {
		t.Errorf("encode = %s", b)
	}
	if err := json.Unmarshal([]byte(`{"date":"14/03/2027"}`), &s); err == nil {
		t.Error("bad date accepted")
	}
	b, _ = json.Marshal(IdentityDocument{Kind: IDPassport})
	if strings.Contains(string(b), "expires_on") {
		t.Errorf("zero date not omitted: %s", b)
	}
}

func roundTrip[T any](t *testing.T, v T) {
	t.Helper()
	first, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var back T
	if err := json.Unmarshal(first, &back); err != nil {
		t.Fatal(err)
	}
	second, _ := json.Marshal(back)
	if !bytes.Equal(first, second) {
		t.Errorf("round trip differs:\n%s\n%s", first, second)
	}
	if strings.Contains(string(first), "Amount") {
		t.Errorf("non snake_case field in %s", first)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	eur := func(n int64) Money { return Money{n, "EUR"} }
	dep, _ := time.Parse(time.RFC3339, "2027-03-14T10:25:00+01:00")
	arr, _ := time.Parse(time.RFC3339, "2027-03-14T12:35:00-04:00")
	segs := []Segment{{Ref: "s1", Marketing: Flight{"AF", "0123"}, Operating: &Operator{Name: "KLM Cityhopper"},
		Origin: "CDG", Destination: "JFK", DepartureAt: dep, ArrivalAt: arr}}
	fare := FareComponent{
		SegmentRefs: []string{"s1"}, FareBasis: "YLOWFR", BookingClass: "Y", Cabin: CabinEconomy, FareFamily: "Light",
		FareType: FareCorporate, CorporateCode: &CorporateCode{ConnectionID: "c1", Fields: map[string]string{"corporate_id": "X"}},
		Conditions: Conditions{
			Change: []Penalty{{PenaltyAllowed, &Money{7500, "USD"}, BeforeDeparture}, {PenaltyUnknown, nil, AfterDeparture}},
			Cancel: []Penalty{{Status: PenaltyNotAllowed}},
			Rules:  []RuleText{{"cancel", "NON REFUNDABLE"}},
		},
		Inclusions:  []Inclusion{{Kind: ServiceCheckedBag, Allowance: &Allowance{Pieces: intp(1), Kilograms: intp(23)}}},
		FromBooking: []string{"conditions"},
	}
	price := Price{Base: eur(10000), Taxes: []TaxLine{{"FR", eur(500)}}, Total: eur(10500), FiledBase: &Money{11000, "USD"}}
	offer := Offer{
		ID: "o1", ConnectionID: "c1", DescriptorHash: "abc", ExpiresAt: dep, Total: eur(10500),
		Journeys: []Journey{{Segments: segs}},
		Items:    []OfferItem{{PassengerRefs: []string{"p1"}, Price: price, Fares: []FareComponent{fare}}},
		Services: []Service{{ID: "sv1", Kind: ServiceOther, Name: "Pet in hold", Price: Price{eur(50), nil, eur(50), nil}}},
	}
	roundTrip(t, offer)
	b, _ := json.Marshal(offer)
	for _, s := range []string{`"price_guarantee"`} {
		if strings.Contains(string(b), s) {
			t.Errorf("zero value not omitted: %s", s)
		}
	}
	var back Offer
	_ = json.Unmarshal(b, &back)
	if !back.Journeys[0].Segments[0].DepartureAt.Equal(dep) || back.Journeys[0].Segments[0].Operating.Carrier != "" {
		t.Errorf("decoded offer = %+v", back)
	}

	order := Order{
		ID: "ord1", ConnectionID: "c1", SupplierRef: "ABC123", Status: OrderIssued, PaymentTimeLimit: dep,
		Passengers: []Passenger{{Ref: "p1", Type: "ADT", FirstName: "A", LastName: "B", BirthDate: Date{1990, 1, 2},
			Contacts:          []Contact{{ContactEmail, "a@b.example"}},
			IdentityDocuments: []IdentityDocument{{IDPassport, "P1", "FR", Date{2030, 1, 1}}}}},
		Journeys: offer.Journeys,
		Items: []OrderItem{{ID: "i1", Kind: KindFlight, Status: ItemIssued, Price: price, PassengerRefs: []string{"p1"},
			SegmentRefs: []string{"s1"}, Fares: []FareComponent{fare},
			Documents: []TravelDocument{{"0571234567890", DocTicket, "p1", []Coupon{{1, "s1", CouponOpen}}}}}},
	}
	roundTrip(t, order)
}
