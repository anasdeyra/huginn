package transport

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/adapter"
)

type memRecorder struct {
	mu sync.Mutex
	xs []Exchange
}

func (m *memRecorder) Record(_ context.Context, x Exchange) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.xs = append(m.xs, x)
}

func do(t *testing.T, c *http.Client, ctx context.Context, method, url, body string) (*http.Response, error) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	return c.Do(req)
}

// flaky answers 503 for the first n requests, then 200.
func flaky(n int32, hits *atomic.Int32, retryAfter string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) <= n {
			if retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok")
	}))
}

func TestReadRetriedAfter503(t *testing.T) {
	var hits atomic.Int32
	srv := flaky(1, &hits, "")
	defer srv.Close()
	ctx := WithOp(context.Background(), Op{"search", Shopping})
	resp, err := do(t, New(Config{ConnectionID: "c"}), ctx, "POST", srv.URL, "q")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || hits.Load() != 2 {
		t.Fatalf("status %d after %d hits, want 200 after 2", resp.StatusCode, hits.Load())
	}
}

func TestWriteSentOnce(t *testing.T) {
	for name, ctx := range map[string]context.Context{
		"write":   WithOp(context.Background(), Op{"book", Write}),
		"unknown": context.Background(),
	} {
		var hits atomic.Int32
		srv := flaky(5, &hits, "")
		resp, err := do(t, New(Config{ConnectionID: "c"}), ctx, "POST", srv.URL, "q")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		srv.Close()
		if resp.StatusCode != 503 || hits.Load() != 1 {
			t.Fatalf("%s: status %d after %d hits, want 503 after 1", name, resp.StatusCode, hits.Load())
		}
	}
}

func TestNoRetryPastDeadline(t *testing.T) {
	var hits atomic.Int32
	srv := flaky(5, &hits, "10")
	defer srv.Close()
	ctx, cancel := context.WithTimeout(WithOp(context.Background(), Op{"search", Shopping}), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	resp, err := do(t, New(Config{ConnectionID: "c"}), ctx, "GET", srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 503 || hits.Load() != 1 || time.Since(start) > time.Second {
		t.Fatalf("status %d, %d hits, %v: want one fast 503", resp.StatusCode, hits.Load(), time.Since(start))
	}
}

func TestReadWithoutGetBodyNotRetried(t *testing.T) {
	var hits atomic.Int32
	srv := flaky(5, &hits, "")
	defer srv.Close()
	ctx := WithOp(context.Background(), Op{"search", Shopping})
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL, io.NopCloser(strings.NewReader("q")))
	resp, err := New(Config{ConnectionID: "c"}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if hits.Load() != 1 {
		t.Fatalf("%d hits, want 1", hits.Load())
	}
}

func TestRateLimitedErrorMatches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	lim := NewMemoryLimiter()
	c := New(Config{ConnectionID: "c", MaxTPS: 1, Limiter: lim})
	ctx, cancel := context.WithTimeout(WithOp(context.Background(), Op{"search", Shopping}), 100*time.Millisecond)
	defer cancel()
	if resp, err := do(t, c, ctx, "GET", srv.URL, ""); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	if _, err := do(t, c, ctx, "GET", srv.URL, ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
}

func TestLimiterRate(t *testing.T) {
	l := NewMemoryLimiter()
	start := time.Now()
	for range 5 {
		if err := l.Take(context.Background(), "k", 20, PriorityLow); err != nil {
			t.Fatal(err)
		}
	}
	if el := time.Since(start); el < 190*time.Millisecond {
		t.Fatalf("5 takes at 20 tps took %v, want >= 200ms", el)
	}
	// No limit, and keys are independent.
	start = time.Now()
	l.Take(context.Background(), "k", 0, PriorityLow)
	l.Take(context.Background(), "other", 1, PriorityLow)
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("unlimited or independent key waited")
	}
}

func TestLimiterHighBeforeLow(t *testing.T) {
	l := NewMemoryLimiter()
	l.Take(context.Background(), "k", 10, PriorityLow) // spend the free token
	var mu sync.Mutex
	var order []string
	var wg sync.WaitGroup
	take := func(name string, p Priority) {
		defer wg.Done()
		if err := l.Take(context.Background(), "k", 10, p); err != nil {
			t.Error(err)
		}
		mu.Lock()
		order = append(order, name)
		mu.Unlock()
	}
	for _, n := range []string{"low1", "low2", "low3"} {
		wg.Add(1)
		go take(n, PriorityLow)
		time.Sleep(5 * time.Millisecond)
	}
	wg.Add(1)
	go take("high", PriorityHigh)
	wg.Wait()
	if order[0] != "high" {
		t.Fatalf("order = %v, want high first", order)
	}
}

func TestLimiterDeadline(t *testing.T) {
	l := NewMemoryLimiter()
	l.Take(context.Background(), "k", 1, PriorityHigh)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := l.Take(ctx, "k", 1, PriorityHigh)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
	if el := time.Since(start); el < 90*time.Millisecond || el > 500*time.Millisecond {
		t.Fatalf("returned after %v, want about the 100ms deadline", el)
	}
}

func TestLimiterReleasesIdleKeys(t *testing.T) {
	l := NewMemoryLimiter()
	for i := range 100 {
		l.Take(context.Background(), string(rune('a'+i%26))+string(rune('a'+i/26)), 1000, PriorityLow)
	}
	time.Sleep(1100 * time.Millisecond)
	l.Take(context.Background(), "trigger", 1000, PriorityLow)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.keys) > 1 {
		t.Fatalf("%d keys held, want idle ones released", len(l.keys))
	}
}

func TestRedaction(t *testing.T) {
	const card, notCard = "4111111111111111", "1234567890123"
	if !luhn(card) || luhn(notCard) {
		t.Fatal("test numbers are wrong")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "session=abcdef")
		w.Header().Set("X-Supplier-Secret", "hush")
		io.WriteString(w, `<r><ns:Surname>Smith</ns:Surname><Passport>P123</Passport></r>`)
	}))
	defer srv.Close()
	rec := &memRecorder{}
	c := New(Config{
		ConnectionID: "conn", Credentials: []string{"tok-12345", "abc"}, Recorder: rec,
		Redaction: adapter.Redaction{Headers: []string{"x-office-key", "X-Supplier-Secret"}, Fields: []string{"Passport", "Surname", "doc"}},
	})
	body := `<a:Passport>X9988</a:Passport><Empty/><Surname lang="en">Doe</Surname>
{"doc":"D-77","keep":"visible"} card ` + card + ` other ` + notCard + ` tok-12345 abc`
	req, _ := http.NewRequestWithContext(WithOp(context.Background(), Op{"book", Write}), "POST", srv.URL+"/?k=tok-12345", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer sekret")
	req.Header.Set("X-Office-Key", "office-1")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(got, []byte("Smith")) {
		t.Fatalf("adapter saw altered body %q", got)
	}
	if len(rec.xs) != 1 {
		t.Fatalf("%d exchanges", len(rec.xs))
	}
	x := rec.xs[0]
	reqText, resText := string(x.Request), string(x.Response)
	for _, secret := range []string{"sekret", "office-1", "tok-12345", "X9988", "Doe", "D-77", card, "hush", "abcdef", "Smith", "P123"} {
		if strings.Contains(reqText, secret) || strings.Contains(resText, secret) {
			t.Errorf("%q leaked:\n%s\n%s", secret, reqText, resText)
		}
	}
	for _, kept := range []string{notCard, `"keep":"visible"`, "<Empty/>", "abc"} {
		if !strings.Contains(reqText, kept) {
			t.Errorf("%q was masked:\n%s", kept, reqText)
		}
	}
	if x.Operation != "book" || x.ConnectionID != "conn" {
		t.Errorf("exchange = %+v", x)
	}
}

func TestCassetteReplay(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200 + int(n.Add(1)))
		io.WriteString(w, "body-"+string(rune('0'+n.Load())))
	}))
	defer srv.Close()
	dir := t.TempDir()
	rec := New(Config{ConnectionID: "conn/1", Recorder: NewDirRecorder(dir)})
	for _, op := range []string{"search", "price"} {
		ctx := WithOp(context.Background(), Op{op, Shopping})
		resp, err := do(t, rec, ctx, "GET", srv.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	connDir := filepath.Join(dir, "conn-1")
	for _, f := range []string{"0001-search.req.http", "0001-search.res.http", "0002-price.res.http"} {
		if _, err := os.Stat(filepath.Join(connDir, f)); err != nil {
			t.Fatal(err)
		}
	}

	play := New(Config{ConnectionID: "conn/1", Base: NewReplay(connDir)})
	for i, op := range []string{"search", "price"} {
		resp, err := do(t, play, WithOp(context.Background(), Op{op, Shopping}), "GET", "http://x.invalid/", "")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 201+i || string(b) != "body-"+string(rune('1'+i)) {
			t.Fatalf("replay %d: %d %q", i, resp.StatusCode, b)
		}
	}
	if _, err := do(t, play, WithOp(context.Background(), Op{"price", Shopping}), "GET", "http://x.invalid/", ""); err == nil || !strings.Contains(err.Error(), "no recorded response left") {
		t.Fatalf("err = %v, want exhausted", err)
	}

	play = New(Config{ConnectionID: "conn/1", Base: NewReplay(connDir)})
	if _, err := do(t, play, WithOp(context.Background(), Op{"book", Write}), "GET", "http://x.invalid/", ""); err == nil || !strings.Contains(err.Error(), "next recorded response is") {
		t.Fatalf("err = %v, want operation mismatch", err)
	}
}

// TestMaskedRecordingReplays: masking changes a body's length, so a recording
// that kept the supplier's chunk size or Content-Length could not be read back.
func TestMaskedRecordingReplays(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<r><Pw>hunter22</Pw>")
		if r.URL.Path == "/chunked" {
			w.(http.Flusher).Flush() // the length is not known yet, so the body goes chunked
		}
		io.WriteString(w, " tok-12345</r>")
	}))
	defer srv.Close()
	dir := t.TempDir()
	rec := New(Config{
		ConnectionID: "conn", Credentials: []string{"tok-12345"},
		Redaction: adapter.Redaction{Fields: []string{"Pw"}}, Recorder: NewDirRecorder(dir),
	})
	paths := map[string]string{"search": "/chunked", "price": "/length"}
	for _, op := range []string{"search", "price"} {
		resp, err := do(t, rec, WithOp(context.Background(), Op{op, Shopping}), "GET", srv.URL+paths[op], "")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "<r><Pw>hunter22</Pw> tok-12345</r>" {
			t.Fatalf("%s: the caller got %q", op, b)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "conn", "0001-search.res.http")); bytes.Contains(got, []byte("chunked")) {
		t.Errorf("recording keeps the chunked framing:\n%s", got)
	}

	play := New(Config{ConnectionID: "conn", Base: NewReplay(filepath.Join(dir, "conn"))})
	for _, op := range []string{"search", "price"} {
		resp, err := do(t, play, WithOp(context.Background(), Op{op, Shopping}), "GET", "http://x.invalid/", "")
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(b) != "<r><Pw>***</Pw> ***</r>" {
			t.Errorf("%s replayed %q, %v", op, b, err)
		}
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Recording must not panic on a nil body, nor hide a short body's read error.
func TestRecordedBodyEdges(t *testing.T) {
	for name, c := range map[string]struct {
		raw     string // empty: a response with a nil Body
		want    string
		wantErr bool
	}{
		"nil body": {"", "", false},
		"short":    {"HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabc", "abc", true},
	} {
		t.Run(name, func(t *testing.T) {
			base := rtFunc(func(r *http.Request) (*http.Response, error) {
				if c.raw == "" {
					return &http.Response{StatusCode: 200, Status: "200 OK", ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{}, Request: r}, nil
				}
				return http.ReadResponse(bufio.NewReader(strings.NewReader(c.raw)), r)
			})
			rec := &memRecorder{}
			cl := New(Config{ConnectionID: "conn", Base: base, Recorder: rec})
			resp, err := do(t, cl, WithOp(context.Background(), Op{"search", Shopping}), "GET", "http://x.invalid/", "")
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(b) != c.want || (err != nil) != c.wantErr {
				t.Errorf("read %q, %v", b, err)
			}
			if len(rec.xs) != 1 || (rec.xs[0].Error != "") != c.wantErr {
				t.Errorf("recorded %+v", rec.xs)
			}
		})
	}
}
