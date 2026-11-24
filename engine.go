package huginn

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/transport"
	"github.com/anasdeyra/huginn/store"
)

// Engine is the shared state of a process: adapters, storage, hooks and the
// per-Connection runtime (D24). Build one with New and give each call a view
// with For. An Engine is safe for concurrent use.
type Engine struct {
	adapters     map[string]adapter.Adapter
	storage      store.Storage
	creds        CredentialProvider
	limiter      Limiter
	recorder     ExchangeRecorder
	transport    Transport
	interceptors []Interceptor
	processors   []OfferProcessor
	owned        *store.SQLite // the default store, closed by Close

	now func() time.Time // replaced in tests

	mu        sync.Mutex
	descs     map[string]adapter.Descriptor // by adapter name and restrict bytes (D67)
	conns     map[string]*connState         // by Connection ID (D25)
	lastSweep time.Time
}

// Option configures New.
type Option func(*Engine) error

// WithAdapter registers an adapter (D22). It fails when the adapter does not
// pass adapter.Check or its name is already registered.
func WithAdapter(a adapter.Adapter) Option {
	return func(e *Engine) error {
		if err := adapter.Check(a); err != nil {
			return err
		}
		if _, dup := e.adapters[a.Name()]; dup {
			return fmt.Errorf("huginn: adapter %q registered twice", a.Name())
		}
		e.adapters[a.Name()] = a
		return nil
	}
}

// WithStorage sets the Storage hook. The default is SQLite in memory.
func WithStorage(s store.Storage) Option {
	return func(e *Engine) error { e.storage = s; return nil }
}

// WithCredentials sets the CredentialProvider. The default gives every
// Connection an empty map.
func WithCredentials(p CredentialProvider) Option {
	return func(e *Engine) error { e.creds = p; return nil }
}

// WithLimiter sets the Limiter. The default is one in-memory limiter shared by
// every Connection (D26).
func WithLimiter(l Limiter) Option {
	return func(e *Engine) error { e.limiter = l; return nil }
}

// WithRecorder sets the ExchangeRecorder. The default records nothing.
func WithRecorder(r ExchangeRecorder) Option {
	return func(e *Engine) error { e.recorder = r; return nil }
}

// WithTransport sets the Transport hook. The default is direct HTTPS.
func WithTransport(t Transport) Option {
	return func(e *Engine) error { e.transport = t; return nil }
}

// WithInterceptor appends an Interceptor. The first one added is outermost.
func WithInterceptor(i Interceptor) Option {
	return func(e *Engine) error { e.interceptors = append(e.interceptors, i); return nil }
}

// WithOfferProcessor appends an OfferProcessor. Processors run in the order added.
func WithOfferProcessor(p OfferProcessor) Option {
	return func(e *Engine) error { e.processors = append(e.processors, p); return nil }
}

// New builds an Engine from its options.
func New(opts ...Option) (*Engine, error) {
	e := &Engine{
		adapters: map[string]adapter.Adapter{},
		now:      time.Now,
		descs:    map[string]adapter.Descriptor{},
		conns:    map[string]*connState{},
	}
	for _, o := range opts {
		if err := o(e); err != nil {
			return nil, err
		}
	}
	if e.storage == nil {
		s, err := store.OpenSQLite(context.Background(), ":memory:")
		if err != nil {
			return nil, err
		}
		e.storage, e.owned = s, s
	}
	if e.creds == nil {
		e.creds = StaticCredentials(nil)
	}
	if e.limiter == nil {
		e.limiter = transport.NewMemoryLimiter()
	}
	return e, nil
}

// Close releases what New opened itself: the default in-memory store. A
// Storage passed with WithStorage stays open; its owner closes it.
func (e *Engine) Close() error {
	if e.owned == nil {
		return nil
	}
	return e.owned.Close()
}

// For returns an air.Client bound to scope (D24). It is a cheap value over the
// shared Engine, so make one per call.
func (e *Engine) For(scope Scope) air.Client { return &client{e: e, scope: scope} }
