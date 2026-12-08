package afklm

import (
	"context"
	"strconv"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// priceRequest is the OfferPrice Request element (D69).
type priceRequest struct {
	DataLists struct {
		PaxList struct{ Pax []requestPax }
	}
	PricedOffer struct{ SelectedOffer selectedOffer }
}

// selectedOffer is the SelectedOffer element of OfferPrice and OrderCreate.
type selectedOffer struct {
	OfferRefID            string
	OwnerCode             string
	SelectedOfferItem     []selectedItem
	ShoppingResponseRefID string
}

type selectedItem struct {
	OfferItemRefID string
	PaxRefID       []string
}

// paxID is the NDC passenger ID of the i-th passenger (zero-based).
func paxID(i int) string { return "PAX" + strconv.Itoa(i+1) }

// newSelectedOffer selects every item of the offer in st.
func newSelectedOffer(st offerState, shoppingRef string) selectedOffer {
	so := selectedOffer{OfferRefID: st.OfferID, OwnerCode: st.Owner, ShoppingResponseRefID: shoppingRef}
	for _, it := range st.Items {
		so.SelectedOfferItem = append(so.SelectedOfferItem, selectedItem{it.ID, it.Pax})
	}
	return so
}

func newPriceRequest(st offerState) priceRequest {
	var r priceRequest
	for i, p := range st.Passengers {
		r.DataLists.PaxList.Pax = append(r.DataLists.PaxList.Pax, requestPax{PaxID: paxID(i), PTC: p.PTC})
	}
	r.PricedOffer.SelectedOffer = newSelectedOffer(st, "")
	return r
}

var priceHandlers = newNDCHandlers("/Response/PricedOffer")

// Price implements adapter.Shopper: one OfferPrice call. It returns the
// requested offer with itemised taxes, booking classes and penalties.
func (*Adapter) Price(ctx context.Context, c adapter.Conn, offer adapter.OfferState) (adapter.OfferState, error) {
	st, err := decodeOfferState(offer.State) // adapter.ErrStateUnreadable passes through: the engine turns it into offer_expired (D44)
	if err != nil {
		return adapter.OfferState{}, err
	}
	s, err := parseSettings(c.ID, c.Credentials)
	if err != nil {
		return adapter.OfferState{}, err
	}
	data, err := call(ctx, c, s, svcOfferPrice, []string{st.Owner}, newPriceRequest(st))
	if err != nil {
		return adapter.OfferState{}, err
	}
	doc, err := decode(svcOfferPrice, data, priceHandlers)
	if err != nil {
		return adapter.OfferState{}, err
	}
	specs := make([]air.PassengerSpec, len(st.Passengers))
	for i, p := range st.Passengers {
		specs[i] = air.PassengerSpec{Ref: p.Ref, Type: p.PTC}
	}
	m := newMapper(doc, specs)
	// shortcut: upsell offers from OfferPrice are ignored, upgrade with M2 bundles
	for i := range doc.Offers {
		if doc.Offers[i].ID != st.OfferID {
			continue
		}
		os, reason := m.offer(&doc.Offers[i])
		if reason != "" {
			return adapter.OfferState{}, &air.Error{Code: air.CodeOfferExpired, Detail: "the supplier's priced offer cannot be used (" + reason + "): search again"}
		}
		return os, nil
	}
	return adapter.OfferState{}, &air.Error{Code: air.CodeOfferExpired, Detail: "the supplier did not return the offer: search again"}
}
