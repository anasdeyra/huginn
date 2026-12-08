package afklm_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
)

const fault = `<S:Envelope xmlns:S="http://schemas.xmlsoap.org/soap/envelope/"><S:Body><S:Fault>` +
	`<faultcode>ESB004F</faultcode><faultstring>Timeout when calling the provider</faultstring>` +
	`</S:Fault></S:Body></S:Envelope>`

func ndcErr(code string) string {
	return `<S:Body><IATA_AirShoppingRS xmlns="http://www.iata.org/IATA/2015/00/2018.2/IATA_AirShoppingRS">` +
		`<Error><Code>` + code + `</Code><DescText>some text</DescText><StatusText>NotProcessed</StatusText></Error>` +
		`</IATA_AirShoppingRS>`
}

func TestShopErrors(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		check  func(t *testing.T, err error)
	}{
		{"fault on 500 is plain", 500, fault, func(t *testing.T, err error) {
			var ae *air.Error
			if errors.As(err, &ae) {
				t.Fatalf("got %v, want a plain error", err)
			}
			if want := "afklm: soap fault ESB004F - Timeout when calling the provider (http 500)"; err.Error() != want {
				t.Errorf("got %q", err)
			}
		}},
		{"fault on 400 is rejected", 400, fault, func(t *testing.T, err error) {
			var ae *air.Error
			if !errors.As(err, &ae) || ae.Code != air.CodeSupplierRejected || ae.SupplierCode != "ESB004F" {
				t.Fatalf("got %v", err)
			}
		}},
		{"401 is auth", 401, "denied", func(t *testing.T, err error) {
			if !errors.Is(err, adapter.ErrAuth) {
				t.Fatalf("got %v", err)
			}
		}},
		{"403 is auth", 403, fault, func(t *testing.T, err error) {
			if !errors.Is(err, adapter.ErrAuth) {
				t.Fatalf("got %v", err)
			}
		}},
		{"other status is plain", 502, "bad gateway", func(t *testing.T, err error) {
			var ae *air.Error
			if err == nil || errors.As(err, &ae) {
				t.Fatalf("got %v", err)
			}
		}},
		{"ndc 911 is rejected", 200, ndcErr("911"), func(t *testing.T, err error) {
			var ae *air.Error
			if !errors.As(err, &ae) || ae.Code != air.CodeSupplierRejected || ae.SupplierCode != "911" ||
				!strings.Contains(ae.SupplierText, "some text") || !strings.Contains(ae.SupplierText, "NotProcessed") {
				t.Fatalf("got %v", err)
			}
		}},
		{"ndc 900 is plain", 200, ndcErr("900"), func(t *testing.T, err error) {
			var ae *air.Error
			if err == nil || errors.As(err, &ae) {
				t.Fatalf("got %v", err)
			}
		}},
		{"ndc 490 is expired", 200, ndcErr("490"), func(t *testing.T, err error) {
			var ae *air.Error
			if !errors.As(err, &ae) || ae.Code != air.CodeOfferExpired || ae.SupplierCode != "490" {
				t.Fatalf("got %v", err)
			}
		}},
		{"fault on 200 is plain", 200, fault, func(t *testing.T, err error) {
			var ae *air.Error
			if err == nil || errors.As(err, &ae) {
				t.Fatalf("got %v", err)
			}
		}},
		{"no ndc root", 200, "<html/>", func(t *testing.T, err error) {
			if err == nil {
				t.Fatal("want an error")
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := shop(newTransport().serve(actionShopping, c.status, []byte(c.body)), search("ADT"))
			c.check(t, err)
		})
	}
}

func TestMissingCredential(t *testing.T) {
	cn := conn(newTransport())
	delete(cn.Credentials, "user")
	var err error
	for _, e := range afklm.New().Shop(t.Context(), cn, search("ADT")) {
		err = e
	}
	if err == nil || err.Error() != `supplier_unavailable: afklm: connection "afklm": credential field "user" is missing` {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "test-password") {
		t.Error("error leaks a value")
	}
}

// TestShopOneAirlineRefused: AF's offers arrive and the search succeeds when
// KL refuses the agency (NDC error 72G, seen in the sandbox). With no offer
// at all, the refusal is the search's error.
func TestShopOneAirlineRefused(t *testing.T) {
	refused := []byte(ndcErr("72G"))
	rt := newTransport().
		serve(actionShopping, 200, readSample(t, oneWay, "1_AirShoppingRS.xml")).
		serve(actionShopping, 200, refused)
	offers, err := shop(rt, search("ADT", "ADT"))
	if len(offers) == 0 || err != nil || len(rt.reqs) != 2 {
		t.Errorf("%d offers, %d requests, err %v", len(offers), len(rt.reqs), err)
	}

	rt = newTransport().serve(actionShopping, 200, refused).serve(actionShopping, 200, refused)
	offers, err = shop(rt, search("ADT"))
	var ae *air.Error
	if len(offers) != 0 || !errors.As(err, &ae) || ae.Code != air.CodeSupplierRejected || ae.SupplierCode != "72G" {
		t.Errorf("both refused: %d offers, err %v", len(offers), err)
	}
}
