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
		codes = append(codes, strings.SplitN(line, "\t", 2)[0])
	}
	if !slices.IsSorted(codes) {
		t.Error("codes are not sorted")
	}
	if len(m) != len(codes) {
		t.Errorf("%d lines but %d distinct codes", len(codes), len(m))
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
