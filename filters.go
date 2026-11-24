package huginn

import (
	"slices"
	"strings"

	"github.com/anasdeyra/huginn/air"
)

// keep applies the filters the engine owes a Connection whose descriptor does
// not list them in shop.filters (D58). local names those filters, so one the
// supplier applied itself is never repeated.
func keep(o air.Offer, req air.SearchRequest, local []string) bool {
	if slices.Contains(local, "cabin") {
		for _, it := range o.Items {
			for _, f := range it.Fares {
				if f.Cabin != "" && f.Cabin != req.Cabin {
					return false
				}
			}
		}
	}
	if slices.Contains(local, "carriers") {
		for _, j := range o.Journeys {
			for _, s := range j.Segments {
				if !slices.ContainsFunc(req.Carriers, func(c string) bool { return strings.EqualFold(c, s.Marketing.Carrier) }) {
					return false
				}
			}
		}
	}
	if slices.Contains(local, "direct_only") {
		for _, j := range o.Journeys {
			if len(j.Segments) != 1 {
				return false
			}
		}
	}
	return true
}
