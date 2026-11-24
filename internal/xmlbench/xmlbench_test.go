package xmlbench

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// sample reads a private sample (D65) and skips when it is not on this machine.
func sample(tb testing.TB, name string) []byte {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "private", name))
	if errors.Is(err, fs.ErrNotExist) {
		tb.Skipf("private sample %s not present (D65)", name)
	}
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

type decoder[T any] struct {
	name string
	fn   func([]byte) (*T, error)
}

var (
	masterPricer = []decoder[MPReply]{{"Unmarshal", UnmarshalMasterPricer}, {"Stream", StreamMasterPricer}}
	reshop       = []decoder[RSReply]{{"Unmarshal", UnmarshalReshop}, {"Stream", StreamReshop}}
)

func TestDecodersAgree(t *testing.T) {
	t.Run("MasterPricer", func(t *testing.T) {
		data := sample(t, "ndcx-masterpricer-rs.xml")
		a, err := UnmarshalMasterPricer(data)
		if err != nil {
			t.Fatal(err)
		}
		b, err := StreamMasterPricer(data)
		if err != nil {
			t.Fatal(err)
		}
		flights := 0
		for _, l := range a.Legs {
			for _, g := range l.Groups {
				flights += len(g.Flights)
			}
		}
		if len(a.Recs) == 0 || flights == 0 {
			t.Fatalf("empty result: %d recommendations, %d flights", len(a.Recs), flights)
		}
		t.Logf("%d recommendations, %d flights", len(a.Recs), flights)
		if !reflect.DeepEqual(a, b) {
			t.Fatal("Unmarshal and Stream results differ")
		}
	})
	t.Run("OrderReshop", func(t *testing.T) {
		data := sample(t, "ndcx-orderreshop-rs.xml")
		a, err := UnmarshalReshop(data)
		if err != nil {
			t.Fatal(err)
		}
		b, err := StreamReshop(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Offers) == 0 || len(a.Segments) == 0 {
			t.Fatalf("empty result: %d offers, %d segments", len(a.Offers), len(a.Segments))
		}
		t.Logf("%d offers, %d segments", len(a.Offers), len(a.Segments))
		if !reflect.DeepEqual(a, b) {
			t.Fatal("Unmarshal and Stream results differ")
		}
	})
}

// bench times each decode and reports p50 and p99 of the per-iteration durations.
func bench[T any](b *testing.B, file string, ds []decoder[T]) {
	data := sample(b, file)
	for _, d := range ds {
		b.Run(d.name, func(b *testing.B) {
			durs := make([]time.Duration, 0, b.N)
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				t0 := time.Now()
				if _, err := d.fn(data); err != nil {
					b.Fatal(err)
				}
				durs = append(durs, time.Since(t0))
			}
			b.StopTimer()
			slices.Sort(durs)
			ms := func(q float64) float64 {
				return float64(durs[min(int(q*float64(len(durs))), len(durs)-1)]) / float64(time.Millisecond)
			}
			b.ReportMetric(ms(0.50), "p50-ms")
			b.ReportMetric(ms(0.99), "p99-ms")
		})
	}
}

func BenchmarkMasterPricer(b *testing.B) { bench(b, "ndcx-masterpricer-rs.xml", masterPricer) }
func BenchmarkOrderReshop(b *testing.B)  { bench(b, "ndcx-orderreshop-rs.xml", reshop) }
