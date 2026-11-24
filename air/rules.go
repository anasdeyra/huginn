package air

import (
	"strings"
)

// ItineraryKey identifies the flights an offer sells (D47): for each segment
// in order, the marketing carrier, the flight number without leading zeros, the
// origin and the local departure date. Codeshares sold under different flight
// numbers give different keys.
func ItineraryKey(segments []Segment) string {
	parts := make([]string, len(segments))
	for i, s := range segments {
		num := strings.TrimLeft(s.Marketing.Number, "0")
		if num == "" && s.Marketing.Number != "" {
			num = "0"
		}
		parts[i] = strings.ToUpper(s.Marketing.Carrier) + num + ":" +
			strings.ToUpper(s.Origin) + ":" + s.DepartureAt.Format("2006-01-02")
	}
	return strings.Join(parts, "|")
}

// DeriveOrderStatus derives an order's status from its items, for suppliers
// with no order status of their own (D42). The first match wins: any issued
// item gives issued, else any held gives on_hold, else all voided, all refunded
// or all cancelled gives that status, else closed. Unknown items are never
// guessed: with no issued or held item, an unknown item gives unknown, and so
// do no items at all.
func DeriveOrderStatus(items []OrderItem) OrderStatus {
	if len(items) == 0 {
		return OrderUnknown
	}
	count := map[ItemStatus]int{}
	for _, it := range items {
		count[it.Status]++
	}
	switch n := len(items); {
	case count[ItemIssued] > 0:
		return OrderIssued
	case count[ItemHeld] > 0:
		return OrderOnHold
	case count[ItemUnknown] > 0:
		return OrderUnknown
	case count[ItemVoided] == n:
		return OrderVoided
	case count[ItemRefunded] == n:
		return OrderRefunded
	case count[ItemCancelled] == n:
		return OrderCancelled
	}
	return OrderClosed
}
