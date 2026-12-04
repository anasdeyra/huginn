package afklm

import (
	"errors"
	"testing"
)

// The samples wrap a response three ways. Paths start at the IATA_ element in each.
func TestWalkWrappers(t *testing.T) {
	const body = `<IATA_AirShoppingRS xmlns="x"><Response><DataLists><PaxList><Pax><PaxID>PAX1</PaxID><PTC>ADT</PTC></Pax></PaxList></DataLists></Response>`
	for name, doc := range map[string]string{
		"envelope":   `<S:Envelope xmlns:S="s"><S:Header><a>1</a></S:Header><S:Body>` + body + `</IATA_AirShoppingRS></S:Body></S:Envelope>`,
		"body only":  `  <S:Body xmlns:S="s">` + body + `</IATA_AirShoppingRS></S:Body>`,
		"unbalanced": `<S:Body xmlns:S="s">` + body + `</IATA_AirShoppingRS>`,
		"no wrapper": body + `</IATA_AirShoppingRS>`,
		"prefixed":   `<ns2:IATA_AirShoppingRS xmlns:ns2="x"><ns2:Response><ns2:DataLists><ns2:PaxList><ns2:Pax><ns2:PaxID>PAX1</ns2:PaxID><ns2:PTC>ADT</ns2:PTC></ns2:Pax></ns2:PaxList></ns2:DataLists></ns2:Response></ns2:IATA_AirShoppingRS>`,
	} {
		t.Run(name, func(t *testing.T) {
			var d ndcDoc
			f, err := walk([]byte(doc), &d, newNDCHandlers("/Response/OffersGroup/CarrierOffers/Offer"))
			if err != nil || f != nil {
				t.Fatal(f, err)
			}
			if len(d.Pax) != 1 || d.Pax[0] != (ndcPax{ID: "PAX1", PTC: "ADT"}) {
				t.Fatalf("pax %+v", d.Pax)
			}
		})
	}
}

// A broken response is an error, never a panic or a silently empty result.
func TestWalkBroken(t *testing.T) {
	h := newNDCHandlers("/Response/OffersGroup/CarrierOffers/Offer")
	for name, c := range map[string]struct {
		doc  string
		want error // nil: any error
	}{
		"truncated":    {`<S:Body><IATA_AirShoppingRS><Response><DataLists><PaxList><Pax><PaxID>PAX1</PaxID>`, errTruncated},
		"cut in a tag": {`<IATA_AirShoppingRS><Response><DataLists><PaxList><Pax><Pax`, nil},
		"no root":      {`<html><body>Service Unavailable</body></html>`, errNoRoot},
		"empty":        {``, errNoRoot},
	} {
		t.Run(name, func(t *testing.T) {
			var d ndcDoc
			_, err := walk([]byte(c.doc), &d, h)
			if err == nil || c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
	// RawToken does not balance tags: extra closing tags end the root early, without a panic.
	var d ndcDoc
	if _, err := walk([]byte(`<IATA_AirShoppingRS><Response></DataLists></Pax></Response></IATA_AirShoppingRS>`), &d, h); err != nil {
		t.Fatal(err)
	}
}

func TestWalkFault(t *testing.T) {
	const doc = `<soap:Envelope xmlns:soap="s"><soap:Body><soap:Fault><faultcode>soap:Server</faultcode>` +
		`<faultstring> Internal error </faultstring><detail><x>y</x></detail></soap:Fault></soap:Body></soap:Envelope>`
	var d ndcDoc
	f, err := walk([]byte(doc), &d, newNDCHandlers("/x"))
	if err != nil || f == nil || f.Code != "soap:Server" || f.String != "Internal error" {
		t.Fatalf("fault %+v, err %v", f, err)
	}
}
