package afklm

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/anasdeyra/huginn/air"
)

// benchRoot holds the portal samples (D65), relative to this package.
const benchRoot = "../../testdata/private/afklm/portal/"

// BenchmarkDecodeAirShopping measures decoding and mapping of AF-KLM
// AirShopping responses (D19), as internal/xmlbench does for M0.
func BenchmarkDecodeAirShopping(b *testing.B) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)

	for _, c := range []struct{ name, file string }{
		{"one_way", "01 - Type of journey/01 - Type of Journey/a_Booking as One-Way & Round-Trip/One Way/1_AirShoppingRS.xml"},
		{"open_jaw", "01 - Type of journey/01 - Type of Journey/b_Booking with Open-Jaw/XML examples/Open Jaw/1_AirShoppingRS.xml"},
		{"credit_card_no_surcharge", "13 - Form of payment/13 - Form of payment/Credit Card without surcharge/1_AirShoppingRS.xml"},
	} {
		b.Run(c.name, func(b *testing.B) {
			data, err := os.ReadFile(filepath.Join(benchRoot, c.file))
			if err != nil {
				b.Skipf("sample missing: %s", c.file)
			}
			first, err := decode(svcAirShopping, data, shopHandlers)
			if err != nil {
				b.Fatal(err)
			}
			var specs []air.PassengerSpec
			for i, p := range first.Pax {
				specs = append(specs, air.PassengerSpec{Ref: fmt.Sprintf("P%d", i+1), Type: p.PTC})
			}
			durs := make([]time.Duration, 0, b.N)
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				t0 := time.Now()
				doc, err := decode(svcAirShopping, data, shopHandlers)
				if err != nil {
					b.Fatal(err)
				}
				mapOffers("bench", doc, specs)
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
