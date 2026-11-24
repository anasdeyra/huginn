// Package storetest holds the test suite every store.Storage implementation
// must pass. It uses real time with short durations and generous margins.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/store"
)

var ctx = context.Background()

func offer(owner, id string, exp time.Time) store.OfferRecord {
	return store.OfferRecord{Owner: owner, ID: id, ConnectionID: "c1", ExpiresAt: exp,
		Body: []byte("body-" + id), SupplierState: []byte("state-" + id)}
}

func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got error %v, want %v", err, want)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Run runs the suite. open returns a fresh, empty Storage for each subtest
// and registers its own cleanup.
func Run(t *testing.T, open func(t *testing.T) store.Storage) {
	sub := func(name string, f func(t *testing.T, s store.Storage)) {
		t.Run(name, func(t *testing.T) { f(t, open(t)) })
	}
	soon := func() time.Time { return time.Now().Add(time.Hour) }

	sub("OfferRoundTrip", func(t *testing.T, s store.Storage) {
		exp := soon().Truncate(time.Millisecond)
		ok(t, s.PutOffers(ctx, []store.OfferRecord{offer("o", "a", exp)}))
		got, err := s.GetOffer(ctx, "o", "a")
		ok(t, err)
		if got.ConnectionID != "c1" || string(got.Body) != "body-a" || string(got.SupplierState) != "state-a" || !got.ExpiresAt.Equal(exp) {
			t.Fatalf("got %+v", got)
		}
	})

	sub("OfferBatchIsAtomicAndImmutable", func(t *testing.T, s store.Storage) {
		ok(t, s.PutOffers(ctx, []store.OfferRecord{offer("o", "a", soon()), offer("o", "b", soon())}))
		if err := s.PutOffers(ctx, []store.OfferRecord{offer("o", "c", soon()), offer("o", "b", soon())}); err == nil {
			t.Fatal("rewriting an offer must fail")
		}
		_, err := s.GetOffer(ctx, "o", "c")
		is(t, err, store.ErrNotFound) // whole batch rolled back
		if err := s.PutOffers(ctx, []store.OfferRecord{offer("o", "a", soon())}); err == nil {
			t.Fatal("rewriting an offer must fail")
		}
		ok(t, s.PutOffers(ctx, nil))
	})

	sub("OfferExpiredVersusNotFound", func(t *testing.T, s store.Storage) {
		ok(t, s.PutOffers(ctx, []store.OfferRecord{offer("o", "a", time.Now().Add(200*time.Millisecond))}))
		_, err := s.GetOffer(ctx, "o", "a")
		ok(t, err)
		time.Sleep(400 * time.Millisecond)
		_, err = s.GetOffer(ctx, "o", "a")
		is(t, err, store.ErrExpired)
		_, err = s.GetOffer(ctx, "o", "missing")
		is(t, err, store.ErrNotFound)
	})

	sub("LazyPurgeOfOffers", func(t *testing.T, s store.Storage) {
		ok(t, s.PutOffers(ctx, []store.OfferRecord{
			offer("o", "old", time.Now().Add(-2*time.Hour)),
			offer("o", "recent", time.Now().Add(-10*time.Minute)),
		}))
		_, err := s.GetOffer(ctx, "o", "old")
		is(t, err, store.ErrExpired) // not purged until a later write
		ok(t, s.PutOffers(ctx, []store.OfferRecord{offer("o", "new", soon())}))
		_, err = s.GetOffer(ctx, "o", "old")
		is(t, err, store.ErrNotFound)
		_, err = s.GetOffer(ctx, "o", "recent")
		is(t, err, store.ErrExpired) // expired under an hour: kept
	})

	sub("Orders", func(t *testing.T, s store.Storage) {
		_, err := s.GetOrder(ctx, "o", "x")
		is(t, err, store.ErrNotFound)
		r := store.OrderRecord{Owner: "o", ID: "x", ConnectionID: "c1", SupplierRef: "ABC123", Status: "held",
			Body: []byte("v1"), SupplierState: []byte("s1")}
		ok(t, s.PutOrder(ctx, r))
		got, err := s.GetOrder(ctx, "o", "x")
		ok(t, err)
		if got.SupplierRef != "ABC123" || got.Status != "held" || string(got.Body) != "v1" || string(got.SupplierState) != "s1" || got.ConnectionID != "c1" {
			t.Fatalf("got %+v", got)
		}
		r.Status, r.Body = "ticketed", []byte("v2")
		ok(t, s.PutOrder(ctx, r)) // overwrite, no version check (D41)
		got, err = s.GetOrder(ctx, "o", "x")
		ok(t, err)
		if got.Status != "ticketed" || string(got.Body) != "v2" {
			t.Fatalf("got %+v", got)
		}
	})

	sub("OwnerIsolation", func(t *testing.T, s store.Storage) {
		ok(t, s.PutOffers(ctx, []store.OfferRecord{offer("a", "id", soon())}))
		ok(t, s.PutOrder(ctx, store.OrderRecord{Owner: "a", ID: "id"}))
		_, err := s.GetOffer(ctx, "b", "id")
		is(t, err, store.ErrNotFound)
		_, err = s.GetOrder(ctx, "b", "id")
		is(t, err, store.ErrNotFound)
		// The same ID is free for another Owner.
		ok(t, s.PutOffers(ctx, []store.OfferRecord{offer("b", "id", soon())}))
		// Leases are per Owner.
		relA, err := s.Lease(ctx, "a", "id", soon())
		ok(t, err)
		relB, err := s.Lease(ctx, "b", "id", soon())
		ok(t, err)
		ok(t, relA(ctx))
		ok(t, relB(ctx))
		// Idempotency keys are per Owner.
		_, err = s.BeginIdempotent(ctx, "a", "k", []byte("h1"), time.Hour)
		ok(t, err)
		stored, err := s.BeginIdempotent(ctx, "b", "k", []byte("h2"), time.Hour)
		ok(t, err)
		if stored != nil {
			t.Fatal("other Owner's key must be new")
		}
		is(t, s.FinishIdempotent(ctx, "c", "k", []byte("r")), store.ErrNotFound)
	})

	sub("DescriptorRewriteIsNoOp", func(t *testing.T, s store.Storage) {
		ok(t, s.PutDescriptor(ctx, "h", []byte("one")))
		ok(t, s.PutDescriptor(ctx, "h", []byte("one")))
		ok(t, s.PutDescriptor(ctx, "h", []byte("two")))
	})

	sub("LeaseBusy", func(t *testing.T, s store.Storage) {
		rel, err := s.Lease(ctx, "o", "x", soon())
		ok(t, err)
		start := time.Now()
		_, err = s.Lease(ctx, "o", "x", soon())
		is(t, err, store.ErrBusy)
		if time.Since(start) > time.Second {
			t.Fatal("a busy lease must fail at once")
		}
		ok(t, rel(ctx))
		rel, err = s.Lease(ctx, "o", "x", soon())
		ok(t, err)
		ok(t, rel(ctx))
	})

	sub("LeaseExpiryAndTakeover", func(t *testing.T, s store.Storage) {
		_, err := s.Lease(ctx, "o", "x", time.Now().Add(200*time.Millisecond))
		ok(t, err)
		_, err = s.Lease(ctx, "o", "x", soon())
		is(t, err, store.ErrBusy)
		time.Sleep(400 * time.Millisecond)
		_, err = s.Lease(ctx, "o", "x", soon())
		ok(t, err)
	})

	sub("ReleaseAfterTakeover", func(t *testing.T, s store.Storage) {
		relA, err := s.Lease(ctx, "o", "x", time.Now().Add(200*time.Millisecond))
		ok(t, err)
		time.Sleep(400 * time.Millisecond)
		relB, err := s.Lease(ctx, "o", "x", soon())
		ok(t, err)
		ok(t, relA(ctx)) // must not free B's lease
		_, err = s.Lease(ctx, "o", "x", soon())
		is(t, err, store.ErrBusy)
		ok(t, relB(ctx))
		_, err = s.Lease(ctx, "o", "x", soon())
		ok(t, err)
	})

	sub("LeaseRaceHasOneWinner", func(t *testing.T, s store.Storage) {
		var wins, busy atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 32 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := s.Lease(ctx, "o", "x", soon())
				switch {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, store.ErrBusy):
					busy.Add(1)
				default:
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
		if wins.Load() != 1 || busy.Load() != 31 {
			t.Fatalf("wins=%d busy=%d, want 1 and 31", wins.Load(), busy.Load())
		}
	})

	sub("ConcurrentWrites", func(t *testing.T, s store.Storage) {
		var wg sync.WaitGroup
		for i := range 32 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				id := fmt.Sprint(i)
				if err := s.PutOrder(ctx, store.OrderRecord{Owner: "o", ID: id}); err != nil {
					t.Error(err)
				}
				if err := s.PutOffers(ctx, []store.OfferRecord{offer("o", id, soon())}); err != nil {
					t.Error(err)
				}
				if _, err := s.BeginIdempotent(ctx, "o", id, []byte("h"), time.Hour); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	})

	sub("IdempotencyNewKeyThenReplay", func(t *testing.T, s store.Storage) {
		h := []byte("hash")
		stored, err := s.BeginIdempotent(ctx, "o", "k", h, time.Hour)
		ok(t, err)
		if stored != nil {
			t.Fatal("new key must return nil")
		}
		_, err = s.BeginIdempotent(ctx, "o", "k", h, time.Hour)
		is(t, err, store.ErrInProgress)
		_, err = s.BeginIdempotent(ctx, "o", "k", []byte("other"), time.Hour)
		is(t, err, store.ErrKeyReused)
		ok(t, s.FinishIdempotent(ctx, "o", "k", []byte("result")))
		stored, err = s.BeginIdempotent(ctx, "o", "k", h, time.Hour)
		ok(t, err)
		if string(stored) != "result" {
			t.Fatalf("stored = %q", stored)
		}
		_, err = s.BeginIdempotent(ctx, "o", "k", []byte("other"), time.Hour)
		is(t, err, store.ErrKeyReused)
	})

	sub("IdempotencyPastTTL", func(t *testing.T, s store.Storage) {
		_, err := s.BeginIdempotent(ctx, "o", "k", []byte("h1"), 200*time.Millisecond)
		ok(t, err)
		time.Sleep(400 * time.Millisecond)
		// Past its TTL, even in progress and with a different hash, the key is new.
		stored, err := s.BeginIdempotent(ctx, "o", "k", []byte("h2"), time.Hour)
		ok(t, err)
		if stored != nil {
			t.Fatal("expired key must return nil")
		}
		_, err = s.BeginIdempotent(ctx, "o", "k", []byte("h2"), time.Hour)
		is(t, err, store.ErrInProgress)
	})

	sub("IdempotencyAbort", func(t *testing.T, s store.Storage) {
		h := []byte("hash")
		_, err := s.BeginIdempotent(ctx, "o", "k", h, time.Hour)
		ok(t, err)
		ok(t, s.AbortIdempotent(ctx, "o", "k"))
		// An aborted key is new again, even with another hash.
		stored, err := s.BeginIdempotent(ctx, "o", "k", []byte("other"), time.Hour)
		ok(t, err)
		if stored != nil {
			t.Fatal("aborted key must return nil")
		}
		ok(t, s.FinishIdempotent(ctx, "o", "k", []byte("result")))
		// A finished key survives an abort.
		ok(t, s.AbortIdempotent(ctx, "o", "k"))
		stored, err = s.BeginIdempotent(ctx, "o", "k", []byte("other"), time.Hour)
		ok(t, err)
		if string(stored) != "result" {
			t.Fatalf("stored = %q", stored)
		}
		// Another Owner cannot abort it, and a missing key is no error.
		ok(t, s.AbortIdempotent(ctx, "x", "k"))
		ok(t, s.AbortIdempotent(ctx, "o", "missing"))
	})

	sub("FinishUnknownKey", func(t *testing.T, s store.Storage) {
		is(t, s.FinishIdempotent(ctx, "o", "nope", []byte("r")), store.ErrNotFound)
	})
}
