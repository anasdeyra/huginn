package afklm

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// orderHandlers decode an IATA_OrderViewRS, which OrderCreate, OrderChange and
// OrderRetrieve all return.
var orderHandlers = newNDCHandlers("/Response/Order")

// Item and coupon status codes. Anything else maps to unknown, never guessed
// (D42): SB, payment taken but not issued, is one of those. Coupon I is left
// out: it means issued in an OrderChange response and irregular operations
// (revalidated or exchanged by another airline) in an OrderRetrieve one.
var (
	itemStatuses = map[string]air.ItemStatus{"K": air.ItemHeld, "T": air.ItemIssued, "X": air.ItemCancelled}

	couponStatuses = map[string]air.CouponStatus{
		"O": air.CouponOpen, "F": air.CouponUsed, "L": air.CouponUsed,
		"E": air.CouponExchanged, "G": air.CouponExchanged, "X": air.CouponExchanged,
		"R": air.CouponRefunded, "RF": air.CouponRefunded, "V": air.CouponVoided,
	}
	docKinds = map[string]air.DocumentKind{"T": air.DocTicket, "C": air.DocTicket, "J": air.DocEMD, "Y": air.DocEMD}
)

// orderItemID is "I" plus 12 hex characters of the SHA-256 of AF-KLM's order
// item ID: stable across Retrieve and rebuildable from the supplier alone (D44).
func orderItemID(ndcID string) string {
	sum := sha256.Sum256([]byte(ndcID))
	return "I" + hex.EncodeToString(sum[:6])
}

// mapOrder turns a decoded OrderView into a canonical order and its state
// blob. refs maps NDC passenger IDs to the caller's refs; a passenger it does
// not list keeps its NDC ID as ref. issuance is true for the OrderChange
// response that issues the tickets, where coupon I means open. An order cannot
// be dropped like an offer: whatever the mapper cannot read fails the call,
// with a reason and no data (D71).
func mapOrder(doc *ndcDoc, refs map[string]string, issuance bool) (adapter.OrderState, error) {
	if len(doc.Offers) == 0 || doc.Offers[0].ID == "" {
		return adapter.OrderState{}, errors.New("afklm: response has no order")
	}
	o := &doc.Offers[0]
	fail := func(reason string) (adapter.OrderState, error) {
		return adapter.OrderState{}, fmt.Errorf("afklm: order cannot be mapped: %s", reason)
	}
	m := newMapper(doc, nil)
	for _, p := range doc.Pax {
		m.paxRefs[p.ID] = cmp.Or(refs[p.ID], p.ID)
	}
	ref := func(id string) string { return cmp.Or(m.paxRefs[id], id) }

	oc, journeys, reason := m.journeysOf(func(od ndcOriginDest) string {
		if len(od.JourneyRefs) == 0 {
			return ""
		}
		return od.JourneyRefs[0]
	})
	if reason != "" {
		return fail(reason)
	}
	total, err := air.ParseMoney(o.Total.Amount, o.Total.Cur)
	if err != nil {
		return fail(dropBadPrice)
	}

	out := air.Order{SupplierRef: o.ID, Journeys: journeys}
	switch o.Status {
	case "K":
		out.Status = air.OrderOnHold
	case "T":
		out.Status = air.OrderIssued
	default:
		out.Status = air.OrderUnknown
	}
	if o.TimeLimit != "" { // absent after issuance
		t, err := time.Parse(time.RFC3339, o.TimeLimit)
		if err != nil {
			return fail("bad_time")
		}
		out.PaymentTimeLimit = t.UTC()
	}

	st := orderState{OrderID: o.ID, Owner: o.Owner, Total: total}
	sum := air.Money{Currency: total.Currency} // items are the only source of price (D33)
	contacts := index(doc.Contacts, func(c ndcContact) string { return c.ID })
	for _, p := range doc.Pax {
		pp := air.Passenger{Ref: m.paxRefs[p.ID], Type: p.PTC, Title: p.Title, FirstName: p.First, LastName: p.Last}
		if d, err := air.ParseDate(p.BirthDate); err == nil {
			pp.BirthDate = d
		}
		if c := contacts[p.Contact]; c != nil {
			if c.Email != "" {
				pp.Contacts = append(pp.Contacts, air.Contact{Kind: air.ContactEmail, Value: c.Email})
			}
			if c.Phone != "" {
				pp.Contacts = append(pp.Contacts, air.Contact{Kind: air.ContactPhone, Value: c.Phone})
			}
		}
		out.Passengers = append(out.Passengers, pp)
		st.Passengers = append(st.Passengers, orderStatePax{Ref: pp.Ref, PTC: p.PTC, PaxID: p.ID})
	}

	for i := range o.Items {
		it := &o.Items[i]
		// shortcut: a card surcharge in an item price fails the order (air.Price has no surcharge), upgrade when card payment lands
		price, ok := mapPrice(it.Price)
		if !ok {
			return fail(dropBadPrice)
		}
		if sum, err = sum.Add(price.Total); err != nil {
			return fail(dropTotalMismatch)
		}
		oi := air.OrderItem{ID: orderItemID(it.ID), Kind: air.KindService, Status: air.ItemUnknown, Price: price}
		if s, ok := itemStatuses[it.Status]; ok {
			oi.Status = s
		}
		for _, id := range it.Pax {
			oi.PassengerRefs = append(oi.PassengerRefs, ref(id))
		}
		if it.HasFare {
			oi.Kind = air.KindFlight
			if oi.Fares, reason = m.fares(o, it, oc, oi.PassengerRefs); reason != "" {
				return fail(reason)
			}
			oi.SegmentRefs = segmentUnion(journeys, oi.Fares)
		}
		for _, td := range doc.TicketDocs {
			if !slices.Contains(td.Items, it.ID) {
				continue
			}
			for _, t := range td.Tickets { // one per conjunction
				kind, ok := docKinds[t.Type]
				if !ok {
					continue
				}
				d := air.TravelDocument{Number: t.Number, Kind: kind, PassengerRef: ref(td.Pax)}
				for _, c := range t.Coupons {
					n, err := strconv.Atoi(c.Number)
					if err != nil {
						return fail("bad_coupon")
					}
					status, ok := couponStatuses[c.Status]
					switch {
					case issuance && c.Status == "I":
						status = air.CouponOpen
					case !ok:
						status = air.CouponUnknown
					}
					d.Coupons = append(d.Coupons, air.Coupon{Number: n, SegmentRef: oc.segRef[c.Seg], Status: status})
				}
				oi.Documents = append(oi.Documents, d)
			}
		}
		out.Items = append(out.Items, oi)
		st.Items = append(st.Items, it.ID)
	}
	if sum != total { // Pay sends the total, so it must be what the items cost
		return fail(dropTotalMismatch)
	}
	return adapter.OrderState{Order: out, State: encodeOrderState(st)}, nil
}

// segmentUnion lists the segments of fares in journey order.
func segmentUnion(journeys []air.Journey, fares []air.FareComponent) []string {
	var out []string
	for _, j := range journeys {
		for _, s := range j.Segments {
			if slices.ContainsFunc(fares, func(f air.FareComponent) bool { return slices.Contains(f.SegmentRefs, s.Ref) }) {
				out = append(out, s.Ref)
			}
		}
	}
	return out
}
