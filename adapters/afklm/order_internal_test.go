package afklm

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/anasdeyra/huginn/air"
)

// SB is payment taken but not issued: it stays unknown at both levels (D42).
// An item without a FareDetail is a service, and PaymentInfo is decoded for phase 3.
func TestOrderUnknownStatusAndPayments(t *testing.T) {
	const body = `<IATA_OrderViewRS><Response><Order><OrderID>AF1</OrderID><OwnerCode>AF</OwnerCode><StatusCode>SB</StatusCode>` +
		`<OrderItem><OrderItemID>x</OrderItemID><StatusCode>SB</StatusCode><Price><BaseAmount CurCode="EUR">10.00</BaseAmount><TotalAmount CurCode="EUR">10.00</TotalAmount></Price></OrderItem>` +
		`<TotalPrice><TotalAmount CurCode="EUR">10.00</TotalAmount></TotalPrice></Order></Response>` +
		`<PaymentInfo><PaymentStatusCode>FAILED</PaymentStatusCode></PaymentInfo></IATA_OrderViewRS>`
	doc, err := decode([]byte(body), orderHandlers)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Payments) != 1 || doc.Payments[0] != "FAILED" {
		t.Errorf("payments %v", doc.Payments)
	}
	os, err := mapOrder(doc, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	it := os.Order.Items[0]
	if os.Order.Status != air.OrderUnknown || it.Status != air.ItemUnknown || it.Kind != air.KindService || len(it.ID) != 13 {
		t.Errorf("order %s, item %+v", os.Order.Status, it)
	}
	if st, err := decodeOrderState(os.State); err != nil || st.OrderID != "AF1" || st.Total != (air.Money{Amount: 1000, Currency: "EUR"}) || len(st.Items) != 1 {
		t.Errorf("state %+v, %v", st, err)
	}
}

// A conjunction ticket is two Tickets in one TicketDocInfo, so two documents.
// Coupon I is open in the issuance response and unknown elsewhere, where it
// means irregular operations (AF-KLM's statuses deck).
func TestOrderConjunctionAndCouponI(t *testing.T) {
	const body = `<IATA_OrderViewRS><Response><DataLists>` +
		`<OriginDestList><OriginDest><PaxJourneyRefID>J1</PaxJourneyRefID></OriginDest></OriginDestList>` +
		`<PaxJourneyList><PaxJourney><PaxJourneyID>J1</PaxJourneyID><PaxSegmentRefID>SEG1</PaxSegmentRefID></PaxJourney></PaxJourneyList>` +
		`<PaxSegmentList><PaxSegment><PaxSegmentID>SEG1</PaxSegmentID>` +
		`<Dep><IATALocationCode>NCE</IATALocationCode><AircraftScheduledDateTime>2024-02-25T10:00:00</AircraftScheduledDateTime></Dep>` +
		`<Arrival><IATALocationCode>AMS</IATALocationCode><AircraftScheduledDateTime>2024-02-25T12:00:00</AircraftScheduledDateTime></Arrival>` +
		`</PaxSegment></PaxSegmentList></DataLists>` +
		`<Order><OrderID>AF1</OrderID><OwnerCode>AF</OwnerCode><StatusCode>T</StatusCode>` +
		`<OrderItem><OrderItemID>x</OrderItemID><StatusCode>T</StatusCode><Price><BaseAmount CurCode="EUR">10.00</BaseAmount><TotalAmount CurCode="EUR">10.00</TotalAmount></Price></OrderItem>` +
		`<TotalPrice><TotalAmount CurCode="EUR">10.00</TotalAmount></TotalPrice></Order>` +
		`<TicketDocInfo><PaxRefID>PAX1</PaxRefID><RefdOrder><OrderItem><OrderItemRefID>x</OrderItemRefID></OrderItem></RefdOrder>` +
		`<Ticket><Coupon><CouponNumber>1</CouponNumber><CouponStatusCode>I</CouponStatusCode>` +
		`<CurrentCouponFlightInfo><CurrentAirlineInfo><PaxSegmentRefID>SEG1</PaxSegmentRefID></CurrentAirlineInfo></CurrentCouponFlightInfo></Coupon>` +
		`<TicketDocTypeCode>T</TicketDocTypeCode><TicketNumber>0570000000001</TicketNumber></Ticket>` +
		`<Ticket><Coupon><CouponNumber>1</CouponNumber><CouponStatusCode>O</CouponStatusCode></Coupon>` +
		`<TicketDocTypeCode>C</TicketDocTypeCode><TicketNumber>0570000000002</TicketNumber></Ticket>` +
		`</TicketDocInfo></Response></IATA_OrderViewRS>`
	doc, err := decode([]byte(body), orderHandlers)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		issuance bool
		first    air.CouponStatus
	}{{true, air.CouponOpen}, {false, air.CouponUnknown}} {
		os, err := mapOrder(doc, nil, c.issuance)
		if err != nil {
			t.Fatal(err)
		}
		docs := os.Order.Items[0].Documents
		if len(docs) != 2 || docs[0].Number != "0570000000001" || docs[1].Number != "0570000000002" ||
			docs[1].Kind != air.DocTicket || docs[0].PassengerRef != "PAX1" || docs[1].PassengerRef != "PAX1" ||
			len(docs[0].Coupons) != 1 || len(docs[1].Coupons) != 1 {
			t.Fatalf("issuance %v: documents %+v", c.issuance, docs)
		}
		if cp := docs[0].Coupons[0]; cp.Status != c.first || cp.SegmentRef != "S1" {
			t.Errorf("issuance %v: coupon %+v", c.issuance, cp)
		}
		if cp := docs[1].Coupons[0]; cp.Status != air.CouponOpen {
			t.Errorf("issuance %v: conjunction coupon %+v", c.issuance, cp)
		}
	}
}

// Every OrderView sample decodes and maps, and its items add up to the order
// total that Pay sends. A card surcharge, outside M1, fails the mapping.
func TestOrderSamples(t *testing.T) {
	const root = "../../testdata/private/afklm/portal"
	if _, err := os.Stat(root); err != nil {
		t.Skip("samples missing (D65)")
	}
	surcharge := regexp.MustCompile(`<(\w+:)?Surcharge>`)
	n := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".xml" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte("IATA_OrderViewRS")) {
			return err
		}
		n++
		doc, err := decode(b, orderHandlers)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			return nil
		}
		got, err := mapOrder(doc, nil, false)
		switch {
		case surcharge.Match(b):
			if err == nil {
				t.Errorf("%s: an item with a surcharge mapped", p)
			}
			return nil
		case err != nil:
			t.Errorf("%s: %v", p, err)
			return nil
		}
		st, err := decodeOrderState(got.State)
		if err != nil || len(st.Items) != len(got.Order.Items) || got.Order.Status == air.OrderUnknown {
			t.Errorf("%s: state %+v, %v, status %s", p, st, err, got.Order.Status)
			return nil
		}
		sum := air.Money{Currency: st.Total.Currency}
		for _, it := range got.Order.Items {
			if sum, err = sum.Add(it.Price.Total); err != nil {
				t.Errorf("%s: %v", p, err)
			}
		}
		if sum != st.Total {
			t.Errorf("%s: items add up to %s, the order total is %s", p, sum, st.Total)
		}
		return nil
	})
	if err != nil || n < 40 {
		t.Errorf("walked %d OrderView samples: %v", n, err)
	}
}
