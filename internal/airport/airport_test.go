package airport

import (
	"slices"
	"strings"
	"testing"
)

func TestZonesFile(t *testing.T) {
	m, err := load(zonesTSV)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, line := range strings.Split(strings.TrimSpace(zonesTSV), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		code := strings.SplitN(line, "\t", 2)[0]
		if len(code) != 3 || strings.ToUpper(code) != code {
			t.Errorf("bad IATA code %q", code)
		}
		codes = append(codes, code)
	}
	if !slices.IsSorted(codes) {
		t.Error("codes are not sorted")
	}
	if len(m) != len(codes) {
		t.Errorf("%d lines but %d distinct codes", len(codes), len(m))
	}
}

func TestZoneSeeds(t *testing.T) {
	for code, want := range map[string]string{
		"AMS": "Europe/Amsterdam", "CDG": "Europe/Paris", "FOR": "America/Fortaleza",
		"GRU": "America/Sao_Paulo", "LHR": "Europe/London", "YUL": "America/Toronto",
	} {
		if loc, ok := Zone(code); !ok || loc.String() != want {
			t.Errorf("%s = %v, %v; want %s", code, loc, ok, want)
		}
	}
}

func TestZone(t *testing.T) {
	loc, ok := Zone("CDG")
	if !ok || loc.String() != "Europe/Paris" {
		t.Fatalf("CDG = %v, %v", loc, ok)
	}
	if _, ok := Zone("ZZZ"); ok {
		t.Error("unknown code returned true")
	}
}

func TestZoneShared(t *testing.T) {
	cdg, _ := Zone("CDG")
	ory, _ := Zone("ORY")
	if cdg == nil || cdg != ory {
		t.Error("airports in one zone do not share its Location")
	}
}
