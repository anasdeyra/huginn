package afklm_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapters/afklm"
)

func TestCheckAndDescriptor(t *testing.T) {
	a := afklm.New()
	if err := adapter.Check(a); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Load(a.Descriptor()); err != nil {
		t.Fatal(err)
	}
}

const (
	env  = "/Envelope"
	head = env + "/Header"
	rq   = env + "/Body/IATA_AirShoppingRQ"
)

func TestShopRequest(t *testing.T) {
	sample := readSample(t, oneWay, "1_AirShoppingRQ.xml")
	rt := newTransport().serve(actionShopping, 200, readSample(t, oneWay, "1_AirShoppingRS.xml"))
	if _, err := shop(rt, search("ADT", "ADT")); err != nil {
		t.Fatal(err)
	}
	// One request per airline, sent at the same time: AF-KLM rejects two ORAs in one request.
	if len(rt.reqs) != 2 {
		t.Fatalf("%d requests", len(rt.reqs))
	}
	var oras []string
	for _, r := range rt.reqs {
		oras = append(oras, values(t, r.body)[rq+"/Party/Recipient/ORA/AirlineDesigCode"]...)
	}
	if slices.Sort(oras); !reflect.DeepEqual(oras, []string{"AF", "KL"}) {
		t.Errorf("recipients %v, want one request each for AF and KL", oras)
	}
	r := rt.reqs[0]
	if r.path != "/W001448/V02" {
		t.Errorf("path %q", r.path)
	}
	if got := r.header.Get("SOAPAction"); got != `"`+actionShopping+`"` {
		t.Errorf("SOAPAction %q", got)
	}
	if got := r.header.Get("Content-Type"); got != "text/xml; charset=utf-8" {
		t.Errorf("Content-Type %q", got)
	}
	if got := r.header.Get("Accept-Encoding"); got != "" {
		t.Errorf("Accept-Encoding %q set by the adapter", got)
	}

	v := values(t, r.body)
	one := func(path, want string) {
		t.Helper()
		if got := v[path]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %v, want %q", path, got, want)
		}
	}
	one(head+"/Security/UsernameToken/Username", "test-user")
	one(head+"/Security/UsernameToken/Password", "test-password")
	tr := head + "/trackingMessageHeader/consumerRef/"
	one(tr+"userId", "test-user")
	one(tr+"partyID", "TESTPARTY")
	one(tr+"consumerID", "test-user")
	one(tr+"consumerLocation", "External")
	one(tr+"consumerType", "A")
	if ts := v[tr+"consumerTime"]; len(ts) != 1 || !strings.HasSuffix(ts[0], "Z") || len(ts[0]) != len("2006-01-02T15:04:05Z") {
		t.Errorf("consumerTime %v", ts)
	}
	id := v[head+"/MessageID"]
	if len(id) != 1 || len(id[0]) != 36 || id[0][14] != '4' || id[0] != strings.ToLower(id[0]) {
		t.Fatalf("MessageID %v is not a lowercase UUID v4", id)
	}
	if rel := v[head+"/RelatesTo"]; len(rel) != 2 || rel[0] != id[0] || rel[1] != id[0] {
		t.Errorf("RelatesTo %v", rel)
	}
	one(rq+"/PayloadAttributes/CorrelationID", id[0])
	one(rq+"/PayloadAttributes/VersionNumber", "18.2")

	p := rq + "/Party/"
	one(p+"Participant/EnabledSystem/Name", "TESTPARTY")
	one(p+"Participant/EnabledSystem/SystemID", "TESTPARTY")
	one(p+"Sender/TravelAgency/AgencyID", "12345678")
	one(p+"Sender/TravelAgency/IATANumber", "12345678")
	one(p+"Sender/TravelAgency/Name", "Test Agency")
	one(p+"Sender/TravelAgency/PseudoCityID", "TESTCITY")
	if _, ok := v[p+"Sender/TravelAgency/ContactInfoRefID"]; ok {
		t.Error("ContactInfoRefID sent on a search")
	}

	// The sample's Party values are placeholders; its search criteria are not.
	prefix := rq + "/Request/"
	want := map[string][]string{}
	for k, val := range values(t, sample) {
		if strings.HasPrefix(k, prefix) {
			want[k] = val
		}
	}
	got := map[string][]string{}
	for k, val := range v {
		if strings.HasPrefix(k, prefix) {
			got[k] = val
		}
	}
	if len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("Request values\n got %v\nwant %v", got, want)
	}
}

func TestAggregatorParticipant(t *testing.T) {
	c := creds()
	c["aggregator_id"], c["aggregator_name"] = "AGG1", "Agg Name"
	cn := conn(nil)
	cn.Credentials = c
	rt := newTransport().serve(actionShopping, 200, []byte(`<IATA_AirShoppingRS/>`))
	cn.HTTP.Transport = rt
	for range afklm.New().Shop(t.Context(), cn, search("ADT")) {
	}
	v := values(t, rt.reqs[0].body)
	p := rq + "/Party/Participant/"
	if v[p+"Aggregator/AggregatorID"][0] != "AGG1" || v[p+"Aggregator/Name"][0] != "Agg Name" {
		t.Errorf("aggregator %v", v)
	}
	if _, ok := v[p+"EnabledSystem/Name"]; ok {
		t.Error("EnabledSystem sent beside an aggregator")
	}
}
