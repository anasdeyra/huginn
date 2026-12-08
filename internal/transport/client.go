package transport

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"testing/iotest"
	"time"

	"github.com/anasdeyra/huginn/adapter"
)

const (
	maxRetries  = 2
	backoffBase = 100 * time.Millisecond
)

// Config is everything New needs for one Connection.
type Config struct {
	ConnectionID string
	LimitKey     string  // defaults to ConnectionID (D26)
	MaxTPS       float64 // <= 0 means no limit
	Credentials  []string
	Redaction    adapter.Redaction
	Base         http.RoundTripper // nil: a shared pooled transport with HTTP/2
	Limiter      Limiter           // nil: no rate limiting
	Recorder     ExchangeRecorder  // nil: no recording
}

var defaultBase = sync.OnceValue(func() http.RoundTripper {
	return &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
})

// New returns the client for one Connection. It sets no Timeout: deadlines
// come from the request context. A request with no Op in its context is
// treated as a write.
func New(c Config) *http.Client {
	if c.LimitKey == "" {
		c.LimitKey = c.ConnectionID
	}
	if c.Base == nil {
		c.Base = defaultBase()
	}
	return &http.Client{Transport: &stack{cfg: c, rd: newRedactor(c.Credentials, c.Redaction)}}
}

type stack struct {
	cfg Config
	rd  *redactor
}

func (s *stack) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	op := OpFrom(ctx)
	var body []byte
	if req.Body != nil && req.Body != http.NoBody {
		var err error
		body, err = io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	canRetry := op.Kind.retryable() && (body == nil || req.GetBody != nil)

	for attempt := 0; ; attempt++ {
		r := req.Clone(ctx)
		if body != nil {
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		resp, err := s.attempt(r, op)
		if !canRetry || attempt >= maxRetries || ctx.Err() != nil || !retryable(resp, err) {
			return resp, err
		}
		wait := backoff(attempt)
		if ra := retryAfter(resp); ra > 0 {
			wait = ra
		}
		if dl, ok := ctx.Deadline(); ok && time.Now().Add(wait).After(dl) {
			return resp, err
		}
		if resp != nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// attempt sends r once: limiter token, then the base transport, then recording.
func (s *stack) attempt(r *http.Request, op Op) (*http.Response, error) {
	ctx := r.Context()
	if s.cfg.Limiter != nil {
		if err := s.cfg.Limiter.Take(ctx, s.cfg.LimitKey, s.cfg.MaxTPS, op.Kind.priority()); err != nil {
			return nil, err
		}
	}
	rec := s.cfg.Recorder
	x := Exchange{ConnectionID: s.cfg.ConnectionID, Operation: op.Name, Started: time.Now()}
	if rec != nil {
		dump, _ := httputil.DumpRequest(r, true) // restores r.Body
		x.Request = s.rd.redact(dump)
	}
	resp, err := s.cfg.Base.RoundTrip(r)
	if rec == nil {
		return resp, err
	}
	x.Duration = time.Since(x.Started)
	if err != nil {
		x.Error = err.Error()
	} else if dump, derr := s.dumpResponse(resp); derr == nil {
		x.Response = dump
	} else {
		x.Error = derr.Error()
	}
	rec.Record(ctx, x)
	return resp, err
}

// framing lists the headers dumpResponse replaces with its own Content-Length.
var framing = map[string]bool{"Content-Length": true, "Transfer-Encoding": true, "Trailer": true}

// dumpResponse returns resp's redacted wire text and restores resp.Body. It
// masks the body before it frames it with a Content-Length, because masking
// changes the body's length: the supplier's chunk sizes or Content-Length
// would no longer match, and NewReplay could not read the text back.
func (s *stack) dumpResponse(resp *http.Response) ([]byte, error) {
	if resp.Body == nil { // a custom Base may return no body; http.Client allows it
		resp.Body = http.NoBody
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil { // the caller still reads what arrived, then the error
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), iotest.ErrReader(err)), resp.Body}
		return nil, err
	}
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))

	var head strings.Builder
	fmt.Fprintf(&head, "HTTP/%d.%d %03d %s\r\n", resp.ProtoMajor, resp.ProtoMinor, resp.StatusCode,
		strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)+" "))
	resp.Header.WriteSubset(&head, framing)
	masked := s.rd.redactBody(string(body))
	return fmt.Appendf(nil, "%sContent-Length: %d\r\n\r\n%s", s.rd.redactHead(head.String()), len(masked), masked), nil
}

func retryable(resp *http.Response, err error) bool {
	if err != nil {
		return true
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// backoff is 100ms, 200ms... with the lower half jittered away so clients
// that failed together do not return together.
func backoff(attempt int) time.Duration {
	d := backoffBase << attempt
	return d/2 + rand.N(d/2+1)
}

func retryAfter(resp *http.Response) time.Duration {
	if resp == nil {
		return 0
	}
	v := resp.Header.Get("Retry-After")
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t))
	}
	return 0
}
