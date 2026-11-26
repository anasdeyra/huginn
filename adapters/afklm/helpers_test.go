package afklm_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
)

// samplesRoot holds the portal's recorded exchanges. They are gitignored and
// may be missing (D65).
const samplesRoot = "../../testdata/private/afklm/portal"

const (
	oneWay    = "01 - Type of journey/01 - Type of Journey/a_Booking as One-Way & Round-Trip/One Way"
	openJaw   = "01 - Type of journey/01 - Type of Journey/b_Booking with Open-Jaw/XML examples/Open Jaw"
	multiCity = "01 - Type of journey/01 - Type of Journey/c_Booking with Multicity/XML examples/Multicity"
	instant   = "12 - Payment/12 - Payment/Instant Payment"
	differ    = "12 - Payment/12 - Payment/Differ Payment"
	cardNoFee = "13 - Form of payment/13 - Form of payment/Credit Card without surcharge"
)

const actionShopping = "http://www.af-klm.com/services/passenger/ProvideAirShopping/airShopping"

// samplePath returns a sample file's path, or skips the test when it is missing.
func samplePath(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(samplesRoot, dir, name)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("sample missing: %s/%s", dir, name)
	}
	return p
}

func readSample(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(samplePath(t, dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// reply is one canned response.
type reply struct {
	status int
	body   []byte
}

// recorded is one request the transport saw.
type recorded struct {
	path   string
	header http.Header
	body   []byte
}

// fakeTransport serves a queue of canned responses per SOAPAction and keeps
// every request for assertions. Later phases queue more files per action.
type fakeTransport struct {
	mu    sync.Mutex
	queue map[string][]reply // by unquoted SOAPAction
	reqs  []recorded
}

func newTransport() *fakeTransport { return &fakeTransport{queue: map[string][]reply{}} }

// serve queues a response for action.
func (f *fakeTransport) serve(action string, status int, body []byte) *fakeTransport {
	f.queue[action] = append(f.queue[action], reply{status, body})
	return f
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	action := strings.Trim(r.Header.Get("SOAPAction"), `"`)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, recorded{r.URL.Path, r.Header.Clone(), body})
	q := f.queue[action]
	if len(q) == 0 && action == actionShopping {
		// Shop sends one request per airline. Tests queue one response; the other airline has no flights.
		q = []reply{{200, []byte(`<IATA_AirShoppingRS/>`)}}
	}
	if len(q) == 0 {
		return nil, fmt.Errorf("fakeTransport: nothing queued for %q", action)
	}
	f.queue[action] = q[1:]
	return &http.Response{
		StatusCode: q[0].status, Status: http.StatusText(q[0].status),
		Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(q[0].body)), Request: r,
	}, nil
}

// creds are made-up values.
func creds() map[string]string {
	return map[string]string{
		"endpoint": "https://afklm.test", "user": "test-user", "password": "test-password",
		"party_id": "TESTPARTY", "iata_number": "12345678", "pseudo_city": "TESTCITY",
		"agency_name": "Test Agency", "agency_email": "agency@example.test", "agency_phone": "+33100000000",
	}
}

func conn(rt http.RoundTripper) adapter.Conn {
	return adapter.Conn{ID: "afklm", Credentials: creds(), HTTP: &http.Client{Transport: rt}}
}

// search is the one-way sample's search: NCE to AMS on 2024-02-25, economy.
func search(types ...string) air.SearchRequest {
	d, _ := air.ParseDate("2024-02-25")
	req := air.SearchRequest{Slices: []air.Slice{{Origin: "NCE", Destination: "AMS", Date: d}}, Cabin: air.CabinEconomy}
	for i, ty := range types {
		req.Passengers = append(req.Passengers, air.PassengerSpec{Ref: fmt.Sprintf("P%d", i+1), Type: ty})
	}
	return req
}

// shop runs Shop and returns the one batch, or the error.
func shop(rt http.RoundTripper, req air.SearchRequest) ([]adapter.OfferState, error) {
	var out []adapter.OfferState
	for batch, err := range afklm.New().Shop(context.Background(), conn(rt), req) {
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
	}
	return out, nil
}

// values flattens an XML document into element path (local names, from the
// document element) to the trimmed non-empty texts found there, in order.
func values(t *testing.T, data []byte) map[string][]string {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(data))
	out := map[string][]string{}
	var path []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			path = append(path, e.Name.Local)
		case xml.EndElement:
			path = path[:len(path)-1]
		case xml.CharData:
			if s := strings.TrimSpace(string(e)); s != "" {
				p := "/" + strings.Join(path, "/")
				out[p] = append(out[p], s)
			}
		}
	}
}
