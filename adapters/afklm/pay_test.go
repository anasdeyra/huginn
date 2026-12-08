package afklm_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
)

const (
	actionChange = "http://www.af-klm.com/services/passenger/OrderChange/orderChange"
	bspCash      = "13 - Form of payment/13 - Form of payment/BSP Cash"
	changeRoot   = "IATA_OrderChangeRQ"
	contactPath  = "/Envelope/Body/" + changeRoot + "/Request/DataLists/ContactInfoList/ContactInfo/"
)

// paySample is what one sample's issuance should look like.
type paySample struct {
	name, dir, issuance string
	amount              string
	items, tickets      []string
	coupons             int // per ticket
}

var paySamples = []paySample{
	{"one way", oneWay, "4_OrderChange(Issuance)", "256.88",
		[]string{"eb0bc998-46ea-4f2a-a51a-f12e0b288991"}, []string{"0572304200264", "0572304200265"}, 1},
	{"instant payment", instant, "4_OrderChange(Issuance)", "203.18",
		[]string{"c02c535e-902f-4f19-9d94-051e0a10f02e", "b4fe50a1-1bcb-46e0-8af6-9cabd115a067"}, []string{"0572304328572", "0572304328573"}, 1},
	{"differ payment", differ, "5_OrderChange(Issuance)", "495.54",
		[]string{"f582b45a-cf33-4d37-bea1-0175ba58a889", "cbe1f839-46dc-4e9c-a867-43e44a54ebb4"}, []string{"0742102661505", "0742102661506"}, 3},
	{"bsp cash", bspCash, "4_OrderChange(Issuance)", "87.87",
		[]string{"c6952217-246e-48b8-b29d-7edc9f61280a"}, []string{"0742102661267"}, 1},
}

// held books a sample's offer on hold against its OrderCreate response.
func held(t *testing.T, dir string) adapter.OrderState {
	t.Helper()
	offer := offerState(t, shopSample(t, dir), sampleOfferID(t, dir))
	rt := newTransport().serve(actionCreate, 200, readSample(t, dir, "3_OrderCreateRS.xml"))
	os, err := book(rt, offer, air.BookRequest{Hold: true, Passengers: samplePassengers(t, dir)})
	if err != nil {
		t.Fatal(err)
	}
	return os
}

func pay(rt *fakeTransport, os adapter.OrderState, req air.PayRequest) (adapter.OrderState, error) {
	return afklm.New().Pay(context.Background(), conn(rt), os, req)
}

var cashPay = air.PayRequest{Payment: air.Payment{Kind: air.PaymentCash}}

// changes counts the OrderChange requests the transport saw.
func changes(rt *fakeTransport) int {
	n := 0
	for _, r := range rt.reqs {
		if strings.Trim(r.header.Get("SOAPAction"), `"`) == actionChange {
			n++
		}
	}
	return n
}

func errCode(err error) air.ErrorCode {
	var ae *air.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// tickets lists the ticket numbers of an order, sorted, and checks every coupon is open.
func tickets(t *testing.T, o air.Order) []string {
	t.Helper()
	var out []string
	for _, it := range o.Items {
		for _, d := range it.Documents {
			out = append(out, d.Number)
			if len(d.Coupons) == 0 {
				t.Errorf("ticket %s has no coupons", d.Number)
			}
			for _, c := range d.Coupons {
				if c.Status != air.CouponOpen {
					t.Errorf("ticket %s coupon %d is %s", d.Number, c.Number, c.Status)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestPaySamples(t *testing.T) {
	for _, c := range paySamples {
		t.Run(c.name, func(t *testing.T) {
			os := held(t, c.dir)
			rt := newTransport().serve(actionChange, 200, readSample(t, c.dir, c.issuance+"RS.xml"))
			out, err := pay(rt, os, cashPay)
			if err != nil {
				t.Fatal(err)
			}
			if len(rt.reqs) != 1 || rt.reqs[0].path != "/W001739/V02" {
				t.Fatalf("requests %d, first %+v", len(rt.reqs), rt.reqs)
			}
			body := rt.reqs[0].body
			got := requestValues(t, body, changeRoot)
			want := requestValues(t, readSample(t, c.dir, c.issuance+"RQ.xml"), changeRoot)
			want[contactPath+"EmailAddress/EmailAddressText"] = []string{creds()["agency_email"]}
			want[contactPath+"Phone/PhoneNumber"] = []string{creds()["agency_phone"]}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("request values\n got %v\nwant %v", got, want)
			}
			p := "/Envelope/Body/" + changeRoot + "/Request/PaymentInfo/"
			if v := values(t, body); !slices.Equal(v[p+"Amount"], []string{c.amount}) || !slices.Equal(v[p+"OrderItemRefID"], c.items) {
				t.Errorf("amount %v items %v", v[p+"Amount"], v[p+"OrderItemRefID"])
			}
			// values sees text only, so the empty Cash element is checked here.
			if !bytes.Contains(body, []byte("<PaymentMethod><Cash></Cash></PaymentMethod>")) {
				t.Error("request has no cash payment method")
			}
			owner := values(t, body)["/Envelope/Body/"+changeRoot+"/Request/Order/OwnerCode"]
			if v := values(t, body)["/Envelope/Body/"+changeRoot+"/Party/Recipient/ORA/AirlineDesigCode"]; !slices.Equal(v, owner) {
				t.Errorf("recipient %v, owner %v", v, owner)
			}
			if out.Order.Status != air.OrderIssued || out.Order.SupplierRef != os.Order.SupplierRef {
				t.Errorf("order %s %s", out.Order.SupplierRef, out.Order.Status)
			}
			if got := tickets(t, out.Order); !slices.Equal(got, c.tickets) {
				t.Errorf("tickets %v, want %v", got, c.tickets)
			}
			for _, it := range out.Order.Items {
				for _, d := range it.Documents {
					if len(d.Coupons) != c.coupons {
						t.Errorf("ticket %s has %d coupons, want %d", d.Number, len(d.Coupons), c.coupons)
					}
				}
				if it.Status != air.ItemIssued {
					t.Errorf("item %s is %s", it.ID, it.Status)
				}
			}
		})
	}
}

// oneWayPay books the One Way sample on hold and pays it against issuance,
// which the caller may have altered.
func oneWayPay(t *testing.T, alter func([]byte) []byte, req air.PayRequest) (*fakeTransport, adapter.OrderState, error) {
	t.Helper()
	os := held(t, oneWay)
	issuance := readSample(t, oneWay, "4_OrderChange(Issuance)RS.xml")
	if alter != nil {
		issuance = alter(issuance)
	}
	rt := newTransport().serve(actionChange, 200, issuance)
	out, err := pay(rt, os, req)
	return rt, out, err
}

func TestPayRefusals(t *testing.T) {
	t.Run("not cash", func(t *testing.T) {
		rt, _, err := oneWayPay(t, nil, air.PayRequest{Payment: air.Payment{Kind: air.PaymentCredit}})
		if errCode(err) != air.CodeUnsupported || changes(rt) != 0 {
			t.Errorf("err %v, %d changes", err, changes(rt))
		}
	})
	t.Run("price changed", func(t *testing.T) {
		stale := eur(25687)
		rt, _, err := oneWayPay(t, nil, air.PayRequest{Payment: cashPay.Payment, ExpectedTotal: &stale})
		var ae *air.Error
		if !errors.As(err, &ae) || ae.Code != air.CodePriceChanged || ae.NewTotal == nil || *ae.NewTotal != eur(25688) || changes(rt) != 0 {
			t.Errorf("err %v, %d changes", err, changes(rt))
		}
	})
	t.Run("price matches", func(t *testing.T) {
		exact := eur(25688)
		if _, _, err := oneWayPay(t, nil, air.PayRequest{Payment: cashPay.Payment, ExpectedTotal: &exact}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("failed", func(t *testing.T) {
		_, _, err := oneWayPay(t, func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("SUCCESSFUL"), []byte("FAILED")) }, cashPay)
		if errCode(err) != air.CodeSupplierRejected {
			t.Errorf("err %v", err)
		}
	})
	// Anything but a payment that failed everywhere, or an issued order, may have taken money.
	for name, alter := range map[string]func([]byte) []byte{
		"pending": func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("SUCCESSFUL"), []byte("PENDING")) },
		"failed beside successful": func(b []byte) []byte {
			return bytes.Replace(b, []byte("SUCCESSFUL"), []byte("FAILED"), 1)
		},
		"failed beside pending": func(b []byte) []byte {
			b = bytes.Replace(b, []byte("SUCCESSFUL"), []byte("PENDING"), 1)
			return bytes.ReplaceAll(b, []byte("SUCCESSFUL"), []byte("FAILED"))
		},
		"still held": func(b []byte) []byte { return issuedStatus.ReplaceAll(b, []byte("<$1>K<")) },
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := oneWayPay(t, alter, cashPay)
			if errCode(err) != air.CodeAmbiguousOutcome {
				t.Errorf("err %v", err)
			}
		})
	}
}

var issuedStatus = regexp.MustCompile(`<((\w+:)?StatusCode)>T<`)

func TestPaySupportStatus(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	_, out, err := oneWayPay(t, func(b []byte) []byte { return issuedStatus.ReplaceAll(b, []byte("<$1>SB<")) }, cashPay)
	if err != nil {
		t.Fatal(err)
	}
	if out.Order.Status != air.OrderUnknown || len(out.Order.Items) == 0 {
		t.Fatalf("order %s, %d items", out.Order.Status, len(out.Order.Items))
	}
	for _, it := range out.Order.Items {
		if it.Status != air.ItemUnknown {
			t.Errorf("item %s is %s", it.ID, it.Status)
		}
	}
	if n := strings.Count(logs.String(), "needs Air France-KLM support"); n != 1 {
		t.Errorf("%d warnings in %q", n, logs.String())
	}
}

func TestPayUnreadableState(t *testing.T) {
	os := held(t, differ)
	os.State = []byte("junk")

	rt := newTransport().
		serve(actionRetrieve, 200, readSample(t, differ, differBefore)).
		serve(actionChange, 200, readSample(t, differ, "5_OrderChange(Issuance)RS.xml"))
	out, err := pay(rt, os, cashPay)
	if err != nil {
		t.Fatal(err)
	}
	if len(rt.reqs) != 2 || rt.reqs[0].header.Get("SOAPAction") != `"`+actionRetrieve+`"` || changes(rt) != 1 {
		t.Fatalf("%d requests", len(rt.reqs))
	}
	p := "/Envelope/Body/" + changeRoot + "/Request/PaymentInfo/"
	v := values(t, rt.reqs[1].body)
	if !slices.Equal(v[p+"Amount"], []string{"495.54"}) || len(v[p+"OrderItemRefID"]) != 2 {
		t.Errorf("amount %v items %v", v[p+"Amount"], v[p+"OrderItemRefID"])
	}
	if out.Order.Status != air.OrderIssued {
		t.Errorf("status %s", out.Order.Status)
	}

	// The retrieve fails in transport: nothing is paid, so the outcome is not ambiguous.
	rt = newTransport()
	_, err = pay(rt, os, cashPay)
	if errCode(err) != air.CodeSupplierUnavailable || changes(rt) != 0 {
		t.Errorf("err %v, %d changes", err, changes(rt))
	}

	// AF-KLM already issued the order the store still holds: no payment is sent.
	rt = newTransport().
		serve(actionRetrieve, 200, readSample(t, differ, differAfter)).
		serve(actionChange, 200, readSample(t, differ, "5_OrderChange(Issuance)RS.xml"))
	_, err = pay(rt, os, cashPay)
	if errCode(err) != air.CodeUnsupported || changes(rt) != 0 {
		t.Errorf("issued at AF-KLM: err %v, %d changes", err, changes(rt))
	}
}
