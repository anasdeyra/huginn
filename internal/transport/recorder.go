package transport

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Exchange is one HTTP attempt as recorded. Request and Response hold the
// redacted HTTP/1.1 wire text, bodies included. Response is framed by the
// Content-Length of its redacted body, never chunked, so it replays.
type Exchange struct {
	ConnectionID, Operation string
	Request, Response       []byte
	Error                   string // transport error when no response arrived
	Started                 time.Time
	Duration                time.Duration
}

// ExchangeRecorder receives every attempt of a Connection. Payloads arrive
// already redacted.
type ExchangeRecorder interface {
	Record(ctx context.Context, x Exchange)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// fileName makes a connection ID or operation name safe as a path element.
func fileName(s string) string {
	if s = unsafeName.ReplaceAllString(s, "-"); s == "" || s == "." || s == ".." {
		return "unknown"
	}
	return s
}

type dirRecorder struct {
	dir string
	mu  sync.Mutex
	seq map[string]int
}

// NewDirRecorder writes each exchange to <dir>/<connection ID>/NNNN-<operation>.req.http
// and .res.http, numbered from 0001 per connection. Exchanges that got no
// response have only the .req.http file. NewReplay reads the same layout.
// Numbering starts at 0001 for each recorder, so reuse a fresh directory.
func NewDirRecorder(dir string) ExchangeRecorder {
	return &dirRecorder{dir: dir, seq: map[string]int{}}
}

func (r *dirRecorder) Record(_ context.Context, x Exchange) {
	r.mu.Lock() // held across the writes so file numbers follow call order
	defer r.mu.Unlock()
	conn := fileName(x.ConnectionID)
	r.seq[conn]++
	base := filepath.Join(r.dir, conn, fmt.Sprintf("%04d-%s", r.seq[conn], fileName(x.Operation)))
	err := os.MkdirAll(filepath.Dir(base), 0o755)
	if err == nil {
		err = os.WriteFile(base+".req.http", x.Request, 0o644)
	}
	if err == nil && x.Response != nil {
		err = os.WriteFile(base+".res.http", x.Response, 0o644)
	}
	if err != nil { // Record has no error return, and recording must not fail a call
		slog.Warn("transport: recording failed", "connection", x.ConnectionID, "err", err)
	}
}

type replay struct {
	dir   string
	mu    sync.Mutex
	files []string
	next  int
}

// NewReplay serves the .res.http files of one connection directory, in order,
// as responses. It fails when the request's operation differs from the next
// file's, or when the files run out.
func NewReplay(dir string) http.RoundTripper { return &replay{dir: dir} }

func (r *replay) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.files == nil {
		files, err := filepath.Glob(filepath.Join(r.dir, "*.res.http"))
		if err != nil {
			return nil, err
		}
		sort.Strings(files)
		r.files = files
	}
	op := fileName(OpFrom(req.Context()).Name)
	if r.next >= len(r.files) {
		return nil, fmt.Errorf("transport: replay %s: no recorded response left for operation %q", r.dir, op)
	}
	file := r.files[r.next]
	want := strings.TrimSuffix(filepath.Base(file), ".res.http")
	if i := strings.IndexByte(want, '-'); i >= 0 {
		want = want[i+1:]
	}
	if want != op {
		return nil, fmt.Errorf("transport: replay %s: request operation %q, next recorded response is %q (%s)", r.dir, op, want, filepath.Base(file))
	}
	r.next++
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(data)), req)
	if err != nil {
		return nil, fmt.Errorf("transport: replay %s: %w", file, err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("transport: replay %s: %w", file, err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}
