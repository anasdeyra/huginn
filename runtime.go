package huginn

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/internal/transport"
)

// idleTTL is how long a Connection's cached credentials and HTTP client live
// without a call (D25). sweepEvery throttles the scan that releases them.
const (
	idleTTL    = 10 * time.Minute
	sweepEvery = time.Minute
)

// connState is the cached runtime of one Connection. Its fields never change
// after it is stored, except last, which the Engine mutex guards.
type connState struct {
	creds  map[string]string
	client *http.Client
	key    string // what the client was built for: limit key, adapter, descriptor hash
	last   time.Time
}

// connRuntime is everything an operation needs to call one Connection's adapter.
type connRuntime struct {
	adapter adapter.Adapter
	conn    adapter.Conn
}

// resolve returns the Connection's adapter and its merged descriptor, the
// adapter's narrowed by Restrict (D67). Each merged descriptor is cached and
// written once to Storage under its hash (D56).
// shortcut: the descriptor cache has no eviction, upgrade when Restrict values are numerous or short-lived.
func (e *Engine) resolve(ctx context.Context, ref ConnectionRef) (adapter.Adapter, adapter.Descriptor, error) {
	a, ok := e.adapters[ref.Adapter]
	if !ok {
		return nil, adapter.Descriptor{}, fmt.Errorf("huginn: no adapter %q registered", ref.Adapter)
	}
	key := ref.Adapter + "\x00" + string(ref.Restrict)
	e.mu.Lock()
	d, ok := e.descs[key]
	e.mu.Unlock()
	if ok {
		return a, d, nil
	}
	d, err := adapter.Load(a.Descriptor())
	if err != nil {
		return nil, adapter.Descriptor{}, err
	}
	if len(ref.Restrict) > 0 {
		if d, err = d.Narrow(ref.Restrict); err != nil {
			return nil, adapter.Descriptor{}, fmt.Errorf("huginn: connection %q restrict: %w", ref.ID, err)
		}
	}
	if err := e.storage.PutDescriptor(ctx, d.Hash(), d.JSON()); err != nil {
		return nil, adapter.Descriptor{}, err
	}
	e.mu.Lock()
	e.descs[key] = d
	e.mu.Unlock()
	return a, d, nil
}

// open returns the runtime for a Connection, fetching its credentials and
// building its HTTP client on first use (D25). Phase 5b's operations start here.
func (e *Engine) open(ctx context.Context, ref ConnectionRef) (connRuntime, error) {
	a, d, err := e.resolve(ctx, ref)
	if err != nil {
		return connRuntime{}, err
	}
	limitKey := ref.LimitKey
	if limitKey == "" {
		limitKey = ref.ID
	}
	key := limitKey + "\x00" + ref.Adapter + "\x00" + d.Hash()

	st := e.touch(ref.ID)
	if st == nil || st.key != key {
		var creds map[string]string
		if st != nil {
			creds = st.creds
		} else if creds, err = e.creds.Credentials(ctx, ref.ID); err != nil {
			return connRuntime{}, fmt.Errorf("huginn: credentials for %q: %w", ref.ID, err)
		}
		cfg := transport.Config{
			ConnectionID: ref.ID,
			LimitKey:     limitKey,
			Limiter:      e.limiter,
			Recorder:     e.recorder,
		}
		if d.Limits.MaxTPS != nil {
			cfg.MaxTPS = float64(*d.Limits.MaxTPS)
		}
		for _, k := range slices.Sorted(maps.Keys(creds)) {
			if creds[k] != "" {
				cfg.Credentials = append(cfg.Credentials, creds[k])
			}
		}
		if r, ok := a.(adapter.Redactor); ok {
			cfg.Redaction = r.Redaction()
		}
		if e.transport != nil {
			cfg.Base = e.transport(ref.ID)
		}
		st = &connState{creds: creds, client: transport.New(cfg), key: key}
		e.mu.Lock()
		st.last = e.now()
		e.conns[ref.ID] = st
		e.mu.Unlock()
	}
	return connRuntime{adapter: a, conn: adapter.Conn{ID: ref.ID, Credentials: st.creds, HTTP: st.client, Descriptor: d}}, nil
}

// touch returns the cached state of a Connection, marks it used and, at most
// once a minute, releases every Connection idle past idleTTL. There is no
// background goroutine (D25, D43).
func (e *Engine) touch(id string) *connState {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	if now.Sub(e.lastSweep) >= sweepEvery {
		for k, s := range e.conns {
			if now.Sub(s.last) > idleTTL {
				delete(e.conns, k)
			}
		}
		e.lastSweep = now
	}
	st := e.conns[id]
	if st != nil {
		st.last = now
	}
	return st
}

// drop forgets a Connection's cached credentials and client, so the next call
// fetches them again (D25). Call it when an adapter returns adapter.ErrAuth.
func (e *Engine) drop(id string) {
	e.mu.Lock()
	delete(e.conns, id)
	e.mu.Unlock()
}

// callContext is the one helper every adapter operation uses. It puts the
// operation in the context for the transport (retries, limiter priority,
// recording) and applies the descriptor's timeout for the kind on top of the
// caller's deadline, which stays if it is earlier. The caller must call cancel.
func callContext(ctx context.Context, d adapter.Descriptor, name string, kind transport.Kind) (context.Context, context.CancelFunc) {
	ctx = transport.WithOp(ctx, transport.Op{Name: name, Kind: kind})
	var ms *int
	if t := d.Limits.TimeoutMS; t != nil {
		if kind == transport.Write {
			ms = t.Write
		} else {
			ms = t.Read
		}
	}
	if ms == nil || *ms <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, time.Duration(*ms)*time.Millisecond)
}
