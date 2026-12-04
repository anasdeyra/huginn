// Package airport maps an IATA airport code to its IANA time zone, so local
// flight times from a supplier get the right UTC offset (D71).
package airport

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // zones resolve on hosts with no zone files
)

//go:embed zones.tsv
var zonesTSV string

// zones parses zones.tsv once.
var zones = sync.OnceValue(func() map[string]*time.Location {
	m, err := load(zonesTSV)
	if err != nil {
		panic(err) // the embedded file is ours: the test catches a bad line before release
	}
	return m
})

// Zone returns the time zone of an IATA airport code. It returns false for a
// code outside the table, and the caller then drops what it cannot place (D71).
func Zone(code string) (*time.Location, bool) {
	loc, ok := zones()[code]
	return loc, ok
}

// load reads CODE<TAB>Zone/Name lines and caches each location. Lines that
// start with # are comments. Airports share one Location per zone: about 400
// zones serve 7,900 airports.
func load(src string) (map[string]*time.Location, error) {
	m := map[string]*time.Location{}
	byName := map[string]*time.Location{}
	for i, line := range strings.Split(strings.TrimSpace(src), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		code, name, ok := strings.Cut(line, "\t")
		if !ok || code == "" || name == "" {
			return nil, fmt.Errorf("airport: zones.tsv line %d: want CODE<TAB>Zone/Name", i+1)
		}
		loc, ok := byName[name]
		if !ok {
			var err error
			if loc, err = time.LoadLocation(name); err != nil {
				return nil, fmt.Errorf("airport: zones.tsv line %d: %w", i+1, err)
			}
			byName[name] = loc
		}
		m[code] = loc
	}
	return m, nil
}
