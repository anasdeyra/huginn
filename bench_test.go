package huginn

import (
	"context"
	"iter"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/adapter/adaptertest"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/store"
)

// reportPercentiles reports p50 and p99 of the per-iteration durations.
func reportPercentiles(b *testing.B, d []time.Duration) {
	slices.Sort(d)
	at := func(q float64) float64 {
		return float64(d[min(int(q*float64(len(d))), len(d)-1)]) / float64(time.Millisecond)
	}
	b.ReportMetric(at(0.50), "p50-ms")
	b.ReportMetric(at(0.99), "p99-ms")
}

// benchSearch times full Searches on one Connection whose adapter yields one
// prebuilt batch of n offers, so the adapter costs nothing.
func benchSearch(b *testing.B, path string, n int) {
	ctx := context.Background()
	req := returnReq()
	f := fake("bench")
	f2 := &adaptertest.Fake{}
	batch := make([]adapter.OfferState, n)
	for i := range batch {
		batch[i] = f2.Offer(req, i)
	}
	f.ShopFunc = func(context.Context, adapter.Conn, air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
		return func(yield func([]adapter.OfferState, error) bool) { yield(batch, nil) }
	}
	st, err := store.OpenSQLite(ctx, path)
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	e, err := New(WithStorage(st), WithAdapter(f))
	if err != nil {
		b.Fatal(err)
	}
	c := e.For(scope(ref("c1", "bench")))

	durs := make([]time.Duration, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		t0 := time.Now()
		offers := 0
		for ev, err := range c.Search(ctx, req) {
			if err != nil {
				b.Fatal(err)
			}
			offers += len(ev.Offers)
		}
		durs = append(durs, time.Since(t0))
		if offers != n {
			b.Fatalf("got %d offers, want %d", offers, n)
		}
	}
	b.StopTimer()
	reportPercentiles(b, durs)
}

// BenchmarkSearchFile400 is the standalone setup: a WAL file store, 400 offers.
func BenchmarkSearchFile400(b *testing.B) {
	benchSearch(b, filepath.Join(b.TempDir(), "huginn.db"), 400)
}

// BenchmarkSearchFile50 shows how the overhead scales down with 50 offers.
func BenchmarkSearchFile50(b *testing.B) {
	benchSearch(b, filepath.Join(b.TempDir(), "huginn.db"), 50)
}

// BenchmarkSearchMemory400 runs 400 offers on an in-memory store.
func BenchmarkSearchMemory400(b *testing.B) { benchSearch(b, ":memory:", 400) }

// BenchmarkSearchMemory50 runs 50 offers on an in-memory store.
func BenchmarkSearchMemory50(b *testing.B) { benchSearch(b, ":memory:", 50) }
