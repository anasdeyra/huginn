package afklm

import (
	"cmp"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/airport"
)

// Reasons an offer is dropped. A dropped offer never fails the search.
const (
	dropMandatoryService = "mandatory_service"
	dropNoItems          = "no_items"
	dropNoJourney        = "no_journey"
	dropUnknownSegment   = "unknown_segment"
	dropUnknownAirport   = "unknown_airport"
	dropBadTime          = "bad_time"
	dropUnknownPax       = "unknown_passenger"
	dropBadPrice         = "bad_price"
	dropTotalMismatch    = "total_mismatch"
	dropBadFare          = "bad_fare"
	dropNoOfferID        = "no_offer_id"
)

// mapper holds the lookups of one decoded response.
type mapper struct {
	doc        *ndcDoc
	passengers []air.PassengerSpec
	paxRefs    map[string]string // NDC passenger ID to ref
	segs       map[string]*ndcSegment
	journeys   map[string]*ndcJourney
	classes    map[string]*ndcPriceClass
	bags       map[string]*ndcBag
}

// mapOffers turns the decoded offers into canonical ones with their state
// blobs. Offers it cannot map are dropped and counted: one slog.Warn per
// response, with the Connection ID and the counts, nothing else.
func mapOffers(connID string, doc *ndcDoc, passengers []air.PassengerSpec) []adapter.OfferState {
	m := newMapper(doc, passengers)
	var out []adapter.OfferState
	drops := map[string]int{}
	for i := range doc.Offers {
		os, reason := m.offer(&doc.Offers[i])
		if reason != "" {
			drops[reason]++
			continue
		}
		out = append(out, os)
	}
	if len(drops) > 0 {
		args := []any{"connection", connID}
		for _, r := range slices.Sorted(maps.Keys(drops)) {
			args = append(args, r, drops[r])
		}
		slog.Warn("afklm: offers dropped", args...)
	}
	return out
}

// newMapper indexes a decoded response. NDC passenger IDs are PAX1, PAX2… by
// the position of passengers in the search; an order replaces paxRefs.
func newMapper(doc *ndcDoc, passengers []air.PassengerSpec) *mapper {
	m := &mapper{
		doc: doc, passengers: passengers, paxRefs: map[string]string{},
		segs:     index(doc.Segments, func(s ndcSegment) string { return s.ID }),
		journeys: index(doc.Journeys, func(j ndcJourney) string { return j.ID }),
		classes:  index(doc.PriceClasses, func(p ndcPriceClass) string { return p.ID }),
		bags:     index(doc.Bags, func(b ndcBag) string { return b.ID }),
	}
	for i, p := range passengers {
		m.paxRefs[paxID(i)] = p.Ref
	}
	return m
}

func index[T any](s []T, id func(T) string) map[string]*T {
	m := make(map[string]*T, len(s))
	for i := range s {
		m[id(s[i])] = &s[i]
	}
	return m
}

// paxRef maps an NDC passenger ID to the caller's passenger ref.
func (m *mapper) paxRef(id string) (string, bool) {
	ref, ok := m.paxRefs[id]
	return ref, ok
}

// offerCtx is what one offer's items need to refer back to its journeys.
type offerCtx struct {
	segRef    map[string]string      // NDC segment ID to S ref
	seg       map[string]*ndcSegment // S ref to NDC segment
	journeyOf map[string]string      // S ref to NDC journey ID
}

// journeysOf builds one journey per OriginDest, in list order, from the
// journey pick chooses among the ones the OriginDest lists. Segments are
// numbered S1, S2… across journeys, so offers and orders agree (D31). The
// reason is empty on success.
func (m *mapper) journeysOf(pick func(ndcOriginDest) string) (*offerCtx, []air.Journey, string) {
	oc := &offerCtx{segRef: map[string]string{}, seg: map[string]*ndcSegment{}, journeyOf: map[string]string{}}
	var out []air.Journey
	n := 0
	for _, od := range m.doc.OriginDests {
		jid := pick(od)
		j := m.journeys[jid]
		if j == nil || len(j.SegRefs) == 0 {
			return nil, nil, dropNoJourney
		}
		var jny air.Journey
		for _, sid := range j.SegRefs {
			ns := m.segs[sid]
			if ns == nil {
				return nil, nil, dropUnknownSegment
			}
			n++
			ref := "S" + strconv.Itoa(n)
			seg, reason := mapSegment(ns, ref)
			if reason != "" {
				return nil, nil, reason
			}
			jny.Segments = append(jny.Segments, seg)
			oc.segRef[sid], oc.seg[ref], oc.journeyOf[ref] = ref, ns, jid
		}
		out = append(out, jny)
	}
	return oc, out, ""
}

func (m *mapper) offer(o *ndcOffer) (adapter.OfferState, string) {
	if o.ID == "" {
		return adapter.OfferState{}, dropNoOfferID
	}
	// shortcut: offers with a mandatory service item are dropped, upgrade with the M2 services work
	var items []*ndcItem
	for i := range o.Items {
		switch it := &o.Items[i]; {
		case it.HasFare:
			items = append(items, it)
		case it.Mandatory:
			return adapter.OfferState{}, dropMandatoryService
		}
	}
	if len(items) == 0 {
		return adapter.OfferState{}, dropNoItems
	}

	oc, journeys, reason := m.journeysOf(func(od ndcOriginDest) string {
		for _, jc := range o.Classes {
			if slices.Contains(od.JourneyRefs, jc.Journey) {
				return jc.Journey
			}
		}
		return ""
	})
	if reason != "" {
		return adapter.OfferState{}, reason
	}
	out := air.Offer{Journeys: journeys}

	st := offerState{OfferID: o.ID, Owner: o.Owner}
	for _, p := range m.passengers {
		st.Passengers = append(st.Passengers, statePax{Ref: p.Ref, PTC: p.Type})
	}
	var sum air.Money
	for k, it := range items {
		refs := make([]string, 0, len(it.Pax))
		for _, id := range it.Pax {
			ref, ok := m.paxRef(id)
			if !ok {
				return adapter.OfferState{}, dropUnknownPax
			}
			refs = append(refs, ref)
		}
		price, ok := mapPrice(it.Price)
		if !ok {
			return adapter.OfferState{}, dropBadPrice
		}
		if k == 0 {
			sum = price.Total
		} else if s, err := sum.Add(price.Total); err != nil {
			return adapter.OfferState{}, dropTotalMismatch
		} else {
			sum = s
		}
		fares, reason := m.fares(o, it, oc, refs)
		if reason == "" && len(fares) == 0 {
			reason = dropBadFare
		}
		if reason != "" {
			return adapter.OfferState{}, reason
		}
		out.Items = append(out.Items, air.OfferItem{PassengerRefs: refs, Price: price, Fares: fares})
		st.Items = append(st.Items, stateItem{ID: it.ID, Pax: it.Pax})
	}
	total, err := air.ParseMoney(o.Total.Amount, o.Total.Cur)
	if err != nil || total != sum {
		return adapter.OfferState{}, dropTotalMismatch
	}
	out.Total = total
	if t, err := time.Parse(time.RFC3339, o.Expires); err == nil {
		out.ExpiresAt = t
	}
	return adapter.OfferState{Offer: out, State: encodeOfferState(st)}, ""
}

const ndcTime = "2006-01-02T15:04:05"

// mapSegment builds a segment. AF-KLM times are local with no offset, so the
// airport's zone gives the offset (D71). An airport outside the table drops the offer.
func mapSegment(ns *ndcSegment, ref string) (air.Segment, string) {
	from, ok1 := airport.Zone(ns.Origin)
	to, ok2 := airport.Zone(ns.Dest)
	if !ok1 || !ok2 {
		return air.Segment{}, dropUnknownAirport
	}
	dep, err1 := time.ParseInLocation(ndcTime, ns.DepAt, from)
	arr, err2 := time.ParseInLocation(ndcTime, ns.ArrAt, to)
	if err1 != nil || err2 != nil {
		return air.Segment{}, dropBadTime
	}
	seg := air.Segment{
		Ref: ref, Marketing: air.Flight{Carrier: ns.Marketing, Number: ns.Number},
		Origin: ns.Origin, Destination: ns.Dest, DepartureAt: dep, ArrivalAt: arr,
	}
	if ns.HasOperating { // never copy the marketing carrier into it
		seg.Operating = &air.Operator{Carrier: ns.Operating, Number: ns.OpNumber, Name: ns.OpName}
	}
	return seg, ""
}

// mapPrice builds an item price and checks it adds up. An unitemised tax
// total becomes one tax line with an empty code (D72).
func mapPrice(p ndcPrice) (air.Price, bool) {
	base, err1 := air.ParseMoney(p.Base.Amount, p.Base.Cur)
	total, err2 := air.ParseMoney(p.Total.Amount, p.Total.Cur)
	if err1 != nil || err2 != nil {
		return air.Price{}, false
	}
	price := air.Price{Base: base, Total: total}
	for _, t := range p.Taxes {
		amt, err := air.ParseMoney(t.Amount.Amount, t.Amount.Cur)
		if err != nil {
			return air.Price{}, false
		}
		price.Taxes = append(price.Taxes, air.TaxLine{Code: t.Code, Amount: amt}) // AddlTaxCode is dropped
	}
	if len(p.Taxes) == 0 && p.TotalTax.Amount != "" {
		amt, err := air.ParseMoney(p.TotalTax.Amount, p.TotalTax.Cur)
		if err != nil {
			return air.Price{}, false
		}
		if amt.Amount != 0 {
			price.Taxes = []air.TaxLine{{Amount: amt}}
		}
	}
	return price, price.Validate() == nil
}

// fares builds one air.FareComponent per fragment of the item's FareDetail
// that has a PriceClassRefID. A FareDetail lists fragments: one with only
// FareTypeCode, one per fare component with its price class and segments, one
// per segment with its FareRule. An offer with no price class fragment is
// dropped by the caller; an order item may have none (D31 copies them).
func (m *mapper) fares(o *ndcOffer, it *ndcItem, oc *offerCtx, paxRefs []string) ([]air.FareComponent, string) {
	code := it.PriceType
	for _, f := range it.Frags {
		if f.Type != "" {
			code = f.Type
			break
		}
	}
	// shortcut: only 70J is proven by a recorded response; 758 private and 70G/70M corporate wait for one (D59)
	fareType := air.FareUnknown
	if code == "70J" {
		fareType = air.FarePublished
	}

	var fares []air.FareComponent
	for _, f := range it.Frags {
		if f.PriceClass == "" {
			continue
		}
		pc := m.classes[f.PriceClass]
		if pc == nil || len(f.Segs) == 0 {
			return nil, dropBadFare
		}
		fc := air.FareComponent{
			FareBasis: cmp.Or(f.Basis, pc.FareBasis), FareFamily: pc.Name, FareFamilyName: pc.Name,
			Cabin: cabin(pc.Cabin), FareType: fareType,
		}
		for _, sid := range f.Segs {
			ref, ok := oc.segRef[sid]
			if !ok {
				return nil, dropUnknownSegment
			}
			fc.SegmentRefs = append(fc.SegmentRefs, ref)
		}
		fc.BookingClass = bookingClass(fc.SegmentRefs, oc)
		var reason string
		if fc.Conditions, reason = penalties(it, f.Segs); reason != "" {
			return nil, reason
		}
		fc.Inclusions = m.inclusions(o, oc, fc.SegmentRefs, paxRefs)
		fares = append(fares, fc)
	}
	return fares, ""
}

func cabin(name string) air.Cabin {
	n := strings.ToUpper(name)
	switch {
	case strings.Contains(n, "PREMIERE") || strings.Contains(n, "FIRST"):
		return air.CabinFirst
	case strings.Contains(n, "PREMIUM"):
		return air.CabinPremiumEconomy
	case strings.Contains(n, "ECONOMY"):
		return air.CabinEconomy
	case strings.Contains(n, "BUSINESS"):
		return air.CabinBusiness
	}
	return ""
}

// bookingClass is the RBD of the segments when every one has the same, else empty.
func bookingClass(refs []string, oc *offerCtx) string {
	rbd := oc.seg[refs[0]].RBD
	for _, r := range refs[1:] {
		if oc.seg[r].RBD != rbd {
			return ""
		}
	}
	return rbd
}

// penalties reads the conditions from the first FareRule fragment that states
// a penalty on one of the component's segments (NDC segment IDs).
func penalties(it *ndcItem, segs []string) (air.Conditions, string) {
	var c air.Conditions
	for _, f := range it.Frags {
		if !f.HasRule || len(f.Penalties) == 0 || !slices.ContainsFunc(f.Segs, func(s string) bool { return slices.Contains(segs, s) }) {
			continue
		}
		for _, p := range f.Penalties {
			ap := air.Penalty{Status: air.PenaltyAllowed}
			if p.Desc == "NAV" || p.Desc == "false" {
				ap.Status = air.PenaltyNotAllowed
			}
			switch p.App { // anything else leaves Applies empty
			case "PDE":
				ap.Applies = air.BeforeDeparture
			case "ADE":
				ap.Applies = air.AfterDeparture
			}
			// Nil means not stated, never free (D53). ChangeFeeInd and CancelFeeInd are ignored: their meaning is not proven.
			if p.Amount.Amount != "" {
				fee, err := air.ParseMoney(p.Amount.Amount, p.Amount.Cur)
				if err != nil {
					return air.Conditions{}, dropBadPrice
				}
				ap.Fee = &fee // in its own currency (D32)
			}
			switch { // a NOSHOW application wins over its Change or Cancellation type
			case p.Type == "NoShow" || strings.HasPrefix(p.App, "NOSHOW"):
				c.NoShow = append(c.NoShow, ap)
			case p.Type == "Change":
				c.Change = append(c.Change, ap)
			case p.Type == "Cancellation":
				c.Cancel = append(c.Cancel, ap)
			}
		}
		break
	}
	return c, ""
}

// inclusions lists the free bags on the component's segments, for the
// passengers the item covers. One Offer/BaggageAllowance may list several
// journeys, and a component may span several, so each bag covers the
// component's segments on the journeys it lists.
func (m *mapper) inclusions(o *ndcOffer, oc *offerCtx, segRefs, paxRefs []string) []air.Inclusion {
	var out []air.Inclusion
	for _, ob := range o.Bags {
		bag := m.bags[ob.Ref]
		if bag == nil {
			continue
		}
		var segs []string
		for _, r := range segRefs {
			if slices.Contains(ob.Journeys, oc.journeyOf[r]) {
				segs = append(segs, r)
			}
		}
		if len(segs) == 0 {
			continue
		}
		kind := air.ServiceKind("")
		switch bag.Type {
		case "Checked":
			kind = air.ServiceCheckedBag
		case "CarryOn":
			kind = air.ServiceCabinBag
		default:
			continue
		}
		pieces, err := strconv.Atoi(bag.Qty)
		if err != nil || pieces == 0 { // nothing is included
			continue
		}
		var pax []string
		for _, id := range ob.Pax {
			if ref, ok := m.paxRef(id); ok && slices.Contains(paxRefs, ref) {
				pax = append(pax, ref)
			}
		}
		if len(pax) == 0 {
			continue
		}
		a := &air.Allowance{Pieces: &pieces}
		if kg, err := strconv.ParseFloat(bag.Weight, 64); err == nil && bag.Unit == "KG" && kg == math.Trunc(kg) {
			n := int(kg)
			a.Kilograms = &n
		}
		out = append(out, air.Inclusion{Kind: kind, Allowance: a, SegmentRefs: segs, PassengerRefs: pax})
	}
	return out
}
