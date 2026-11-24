package huginn

import (
	"slices"

	"github.com/anasdeyra/huginn/air"
)

// fareSource gives the candidate fare components an order item may be filled from.
type fareSource func(it air.OrderItem) []air.FareComponent

// offerFares is the Book source (D31): the fare components of every offer item
// that covers all of the order item's passengers.
func offerFares(o air.Offer) fareSource {
	return func(it air.OrderItem) []air.FareComponent {
		var out []air.FareComponent
		for _, oi := range o.Items {
			if containsAll(oi.PassengerRefs, it.PassengerRefs) {
				out = append(out, oi.Fares...)
			}
		}
		return out
	}
}

// orderFares is the Pay and Retrieve source (D31): the stored order's item with
// the same ID.
func orderFares(o air.Order) fareSource {
	return func(it air.OrderItem) []air.FareComponent {
		for _, si := range o.Items {
			if si.ID == it.ID {
				return si.Fares
			}
		}
		return nil
	}
}

// copyFares fills the flight items of items from src (D31). A zero field of a
// fare component is filled from the source component with the same segment
// refs, and its JSON name joins FromBooking, so a caller can tell the
// supplier's answer from the copy. An item with no fare components at all gets
// a copy of every source component on its segments.
func copyFares(items []air.OrderItem, src fareSource) {
	for i := range items {
		it := &items[i]
		if it.Kind != air.KindFlight {
			continue
		}
		cands := src(*it)
		if len(it.Fares) == 0 {
			for _, s := range cands {
				if len(it.SegmentRefs) == 0 || containsAll(it.SegmentRefs, s.SegmentRefs) {
					it.Fares = append(it.Fares, wholeCopy(s))
				}
			}
			continue
		}
		for j := range it.Fares {
			fc := &it.Fares[j]
			for _, s := range cands {
				if sameSet(fc.SegmentRefs, s.SegmentRefs) {
					fill(fc, s)
					break
				}
			}
		}
	}
}

// fill sets each zero field of fc from s and marks it. A field s itself had
// from the booking stays marked, because every filled field is marked.
func fill(fc *air.FareComponent, s air.FareComponent) {
	mark := func(name string) {
		if !slices.Contains(fc.FromBooking, name) {
			fc.FromBooking = append(fc.FromBooking, name)
		}
	}
	if fc.FareBasis == "" && s.FareBasis != "" {
		fc.FareBasis = s.FareBasis
		mark("fare_basis")
	}
	if fc.BookingClass == "" && s.BookingClass != "" {
		fc.BookingClass = s.BookingClass
		mark("booking_class")
	}
	if fc.Cabin == "" && s.Cabin != "" {
		fc.Cabin = s.Cabin
		mark("cabin")
	}
	if fc.FareFamily == "" && s.FareFamily != "" {
		fc.FareFamily = s.FareFamily
		mark("fare_family")
	}
	if fc.FareFamilyName == "" && s.FareFamilyName != "" {
		fc.FareFamilyName = s.FareFamilyName
		mark("fare_family_name")
	}
	if unknownType(fc.FareType) && !unknownType(s.FareType) {
		fc.FareType = s.FareType
		mark("fare_type")
		// Net says how the amount was stated, so it is only meaningful with the type it came with.
		if s.Net {
			fc.Net = true
			mark("net")
		}
	}
	if fc.CorporateCode == nil && s.CorporateCode != nil {
		cc := *s.CorporateCode
		fc.CorporateCode = &cc
		mark("corporate_code")
	}
	if noConditions(fc.Conditions) && !noConditions(s.Conditions) {
		fc.Conditions = s.Conditions
		mark("conditions")
	}
	if len(fc.Inclusions) == 0 && len(s.Inclusions) > 0 {
		fc.Inclusions = slices.Clone(s.Inclusions)
		mark("inclusions")
	}
}

// wholeCopy copies s and marks every non-zero field.
func wholeCopy(s air.FareComponent) air.FareComponent {
	out := air.FareComponent{SegmentRefs: slices.Clone(s.SegmentRefs)}
	fill(&out, s)
	if out.FareType == "" {
		out.FareType = s.FareType // keep an explicit unknown
	}
	return out
}

func unknownType(t air.FareType) bool { return t == "" || t == air.FareUnknown }

func noConditions(c air.Conditions) bool {
	return len(c.Change)+len(c.Cancel)+len(c.NoShow)+len(c.Rules) == 0
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

func sameSet(a, b []string) bool { return containsAll(a, b) && containsAll(b, a) }
