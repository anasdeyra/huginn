package afklm_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anasdeyra/huginn"
	"github.com/anasdeyra/huginn/adapters/afklm"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/transport"
)

// sandboxRoot holds one directory per live run. It is gitignored (D65).
const sandboxRoot = "../../testdata/private/afklm/sandbox"

// maxLiveRuns caps the live runs of M1 phase 4. Delete old run directories to allow more.
const maxLiveRuns = 5

// liveEnv maps each credential key to its environment variable.
var liveEnv = []struct {
	key, env string
	required bool
}{
	{"endpoint", "AFKLM_ENDPOINT", true}, {"user", "AFKLM_USER", true}, {"password", "AFKLM_PASSWORD", true},
	{"party_id", "AFKLM_PARTY_ID", true}, {"iata_number", "AFKLM_IATA_NUMBER", true}, {"pseudo_city", "AFKLM_PSEUDO_CITY", true},
	{"agency_name", "AFKLM_AGENCY_NAME", true}, {"agency_email", "AFKLM_AGENCY_EMAIL", true}, {"agency_phone", "AFKLM_AGENCY_PHONE", true},
	{"aggregator_id", "AFKLM_AGGREGATOR_ID", false}, {"aggregator_name", "AFKLM_AGGREGATOR_NAME", false},
}

// liveCreds reads the credentials from the environment. It runs only once
// AFKLM_LIVE is 1, so a missing required one fails rather than skips: a skip
// would read as a pass in CI.
func liveCreds(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, e := range liveEnv {
		v := os.Getenv(e.env)
		if v == "" && e.required {
			t.Fatalf("AFKLM_LIVE is 1 but %s is not set", e.env)
		}
		if v != "" {
			out[e.key] = v
		}
	}
	return out
}

// execLog logs each exchange's operation, size, duration and transport error,
// then forwards it to the directory recorder.
type execLog struct {
	t    *testing.T
	next huginn.ExchangeRecorder
}

func (r execLog) Record(ctx context.Context, x huginn.Exchange) {
	r.t.Logf("exchange %s: %d bytes in %s, transport error %q", x.Operation, len(x.Response), x.Duration.Round(time.Millisecond), x.Error)
	r.next.Record(ctx, x)
}

// sandboxPassenger is made up.
func sandboxPassenger() air.Passenger {
	return air.Passenger{
		Ref: "P1", Type: "ADT", Title: "MR", FirstName: "TEST", LastName: "TRAVELLER", Gender: "M",
		BirthDate: air.Date{Year: 1985, Month: time.January, Day: 15},
		Contacts: []air.Contact{
			{Kind: air.ContactEmail, Value: "test.traveller@example.com"},
			{Kind: air.ContactPhone, Value: "+33600000042"},
		},
	}
}

func operatedByAFKL(o air.Offer) bool {
	for _, j := range o.Journeys {
		for _, s := range j.Segments {
			if (s.Marketing.Carrier != "AF" && s.Marketing.Carrier != "KL") || s.Operating == nil ||
				(s.Operating.Carrier != "AF" && s.Operating.Carrier != "KL") {
				return false
			}
		}
	}
	return true
}

func itinerary(o air.Offer) string {
	var segs []air.Segment
	for _, j := range o.Journeys {
		segs = append(segs, j.Segments...)
	}
	return air.ItineraryKey(segs)
}

// sandboxFlow runs search, price, hold Book, cash Pay and Retrieve for one
// adult, economy, one way CDG to AMS on day. It logs statuses, counts, totals
// and timings only. A Pay error ends the flow.
func sandboxFlow(ctx context.Context, t *testing.T, c air.Client, day air.Date) {
	t.Helper()
	req := air.SearchRequest{
		Slices:     []air.Slice{{Origin: "CDG", Destination: "AMS", Date: day}},
		Passengers: []air.PassengerSpec{{Ref: "P1", Type: "ADT"}},
		Cabin:      air.CabinEconomy,
	}
	var offers []air.Offer
	start := time.Now()
	for ev, err := range c.Search(ctx, req) {
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		offers = append(offers, ev.Offers...)
		for _, cv := range ev.Coverage {
			t.Logf("search coverage: %s", cv.Status)
		}
	}
	t.Logf("search: %d offers in %s", len(offers), time.Since(start).Round(time.Millisecond))
	var pick *air.Offer
	for i, o := range offers {
		if !operatedByAFKL(o) {
			continue
		}
		if pick == nil || o.Total.Amount < pick.Total.Amount ||
			(o.Total.Amount == pick.Total.Amount && itinerary(o) < itinerary(*pick)) {
			pick = &offers[i]
		}
	}
	if pick == nil {
		t.Fatal("no offer with every segment marketed and operated by AF or KL")
	}
	t.Logf("picked offer: %d segments, total %d %s", len(pick.Journeys[0].Segments), pick.Total.Amount, pick.Total.Currency)

	priced, err := c.Price(ctx, air.PriceRequest{OfferID: pick.ID})
	if err != nil {
		t.Fatalf("price: %v", err)
	}
	t.Logf("priced: total %d %s", priced.Total.Amount, priced.Total.Currency)

	held, err := c.Book(ctx, air.BookRequest{OfferID: priced.ID, Hold: true, Passengers: []air.Passenger{sandboxPassenger()}})
	if err != nil {
		t.Fatalf("book: %v", err)
	}
	t.Logf("booked: status %s, %d items", held.Status, len(held.Items))
	if held.Status != air.OrderOnHold {
		t.Fatalf("booked status %s, want on_hold", held.Status)
	}

	total := priced.Total
	paid, err := c.Pay(ctx, air.PayRequest{
		OrderID: held.ID, Payment: air.Payment{Kind: air.PaymentCash}, ExpectedTotal: &total, IdempotencyKey: "sandbox-" + held.ID,
	})
	if err != nil {
		t.Fatalf("pay: %v", err) // never pay again before the planner has read the report
	}
	t.Logf("paid: status %s", paid.Status)

	got, err := c.Retrieve(ctx, air.OrderRef{OrderID: held.ID})
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if got.Status != air.OrderIssued {
		t.Fatalf("retrieved status %s, want issued", got.Status)
	}
	tk := tickets(t, got)
	if len(tk) == 0 {
		t.Fatal("retrieved order has no ticket")
	}
	t.Logf("retrieved: status %s, %d tickets", got.Status, len(tk))
}

func engineOver(t *testing.T, creds map[string]string, rt http.RoundTripper, rec huginn.ExchangeRecorder) air.Client {
	t.Helper()
	opts := []huginn.Option{
		huginn.WithAdapter(afklm.New()),
		huginn.WithCredentials(huginn.StaticCredentials{"afklm": creds}),
		huginn.WithTransport(func(string) http.RoundTripper { return rt }),
	}
	if rec != nil {
		opts = append(opts, huginn.WithRecorder(rec))
	}
	e, err := huginn.New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e.For(huginn.Scope{Owner: "sandbox", Connections: []huginn.ConnectionRef{{ID: "afklm", Adapter: afklm.Name}}})
}

// daysAhead is the search date, days after today.
func daysAhead(days int) air.Date {
	d := time.Now().UTC().AddDate(0, 0, days)
	return air.Date{Year: d.Year(), Month: d.Month(), Day: d.Day()}
}

// TestLiveSandbox runs the flow once against the AF-KLM sandbox. It creates one
// sandbox order and issues one sandbox ticket. Run it only as
// AFKLM_LIVE=1 go test -count=1 -run '^TestLiveSandbox$' ./adapters/afklm/
func TestLiveSandbox(t *testing.T) {
	if os.Getenv("AFKLM_LIVE") != "1" {
		t.Skip("AFKLM_LIVE is not 1")
	}
	creds := liveCreds(t)
	certPath, keyPath := os.Getenv("AFKLM_CERT_PEM"), os.Getenv("AFKLM_KEY_PEM")
	if certPath == "" || keyPath == "" {
		t.Fatal("AFKLM_LIVE is 1 but AFKLM_CERT_PEM or AFKLM_KEY_PEM is not set")
	}
	prev, _ := filepath.Glob(filepath.Join(sandboxRoot, "run-*"))
	if len(prev) >= maxLiveRuns {
		t.Fatalf("%d live runs already recorded, the cap is %d: delete old run directories to allow more", len(prev), maxLiveRuns)
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal("cannot load the client certificate and key pair from AFKLM_CERT_PEM and AFKLM_KEY_PEM")
	}
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
	}
	defer tr.CloseIdleConnections()

	runDir := filepath.Join(sandboxRoot, "run-"+time.Now().UTC().Format("20060102T150405Z"))
	c := engineOver(t, creds, tr, execLog{t, transport.NewDirRecorder(runDir)})
	defer assertRunRedacted(t, runDir, creds)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sandboxFlow(ctx, t, c, daysAhead(45))
}

// echoes are the forms in which AF-KLM may send a credential value back: as
// sent, in upper or lower case (it upper-cases emails), and a phone's digits
// alone (it drops the +).
func echoes(key, v string) []string {
	out := []string{v, strings.ToUpper(v), strings.ToLower(v)}
	if key == "agency_phone" {
		out = append(out, strings.Map(func(r rune) rune {
			if r < '0' || r > '9' {
				return -1
			}
			return r
		}, v))
	}
	return out
}

// assertRunRedacted checks that no file of the run directory holds a credential
// value in any of its echoes. It names the credential key, never the value.
func assertRunRedacted(t *testing.T, runDir string, creds map[string]string) {
	t.Helper()
	for key, v := range creds {
		if len(v) < 4 {
			t.Errorf("redaction: credential %s is shorter than 4 characters, which the transport does not mask", key)
		}
	}
	files := 0
	err := filepath.WalkDir(runDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Errorf("redaction: cannot inspect the recordings: %v", err)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("redaction: cannot read a recorded file: %v", err)
			return nil
		}
		files++
		for key, v := range creds {
			for _, e := range echoes(key, v) {
				if len(e) >= 4 && bytes.Contains(data, []byte(e)) {
					t.Errorf("redaction: a recorded file holds credential %s", key)
					break
				}
			}
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Errorf("redaction: checked %d recorded files: %v", files, err)
	}
	t.Logf("redaction: checked %d recorded files", files)
}

// unexpiring serves rt's responses with the offer expiry moved ahead (the engine
// drops offers whose recorded expiry has passed).
type unexpiring struct{ rt http.RoundTripper }

func (u unexpiring) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := u.rt.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	body = unexpired(body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Del("Content-Length")
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return resp, nil
}

// unchunked copies a recorded connection directory into a temporary one with
// the responses' chunked framing replaced by a Content-Length. The recorder
// used to mask a response after framing it, which left each chunk size wrong,
// and the M1 run was recorded then. The recorder now frames the masked body
// with a Content-Length, so a newer run passes through unchanged. A pre-fix
// recording holds one chunk per response: the old recorder wrote the body in
// one write.
//
// shortcut: kept only for runs recorded before the transport fix, delete it once the next live run re-records
func unchunked(t *testing.T, dir string) string {
	t.Helper()
	out := t.TempDir()
	files, _ := filepath.Glob(filepath.Join(dir, "*.res.http"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		head, body, ok := bytes.Cut(data, []byte("\r\n\r\n"))
		if ok && bytes.Contains(head, []byte("Transfer-Encoding: chunked")) {
			_, body, _ = bytes.Cut(body, []byte("\r\n")) // the chunk size line
			body = bytes.TrimSuffix(body, []byte("\r\n0\r\n\r\n"))
			head = bytes.Replace(head, []byte("Transfer-Encoding: chunked"), []byte("Content-Length: "+strconv.Itoa(len(body))), 1)
			data = append(append(head, "\r\n\r\n"...), body...)
		}
		if err := os.WriteFile(filepath.Join(out, filepath.Base(f)), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// TestSandboxReplay replays the newest live run through the engine. It skips
// when no run reached Pay.
func TestSandboxReplay(t *testing.T) {
	runs, _ := filepath.Glob(filepath.Join(sandboxRoot, "run-*"))
	slices.Sort(runs)
	var dir string
	for i := len(runs) - 1; i >= 0 && dir == ""; i-- {
		if pays, _ := filepath.Glob(filepath.Join(runs[i], "afklm", "*-pay.res.http")); len(pays) > 0 {
			dir = runs[i]
		}
	}
	if dir == "" {
		t.Skip("no recorded sandbox run reached pay")
	}
	rt := unexpiring{transport.NewReplay(unchunked(t, filepath.Join(dir, "afklm")))}
	c := engineOver(t, creds(), rt, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Replay ignores request bodies, so any valid date works.
	sandboxFlow(ctx, t, c, daysAhead(45))
}
