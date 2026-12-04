package afklm

import (
	"os"
	"testing"
)

// TestServicePaths compares the service table's paths with the paths of a
// working setup, given in AFKLM_PATH_* variables. It skips when none is set.
// A mismatch names only the operation, never a path.
func TestServicePaths(t *testing.T) {
	checks := []struct {
		op, env string
		svc     service
	}{
		{"AirShopping", "AFKLM_PATH_AIRSHOPPING", svcAirShopping},
		{"OfferPrice", "AFKLM_PATH_OFFERPRICE", svcOfferPrice},
		{"OrderCreate", "AFKLM_PATH_ORDERCREATE", svcOrderCreate},
		{"OrderChange", "AFKLM_PATH_ORDERCHANGE", svcOrderChange},
		{"OrderRetrieve", "AFKLM_PATH_ORDERRETRIEVE", svcOrderRetrieve},
	}
	set := 0
	for _, c := range checks {
		want := os.Getenv(c.env)
		if want == "" {
			continue
		}
		set++
		if want != c.svc.path {
			t.Errorf("%s: the service table's path differs from %s", c.op, c.env)
		}
	}
	if set == 0 {
		t.Skip("no AFKLM_PATH_* variable set")
	}
}
