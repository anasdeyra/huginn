package afklm

import (
	"context"
	"iter"
	"strconv"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// shopRequest is the AirShopping Request element (D69).
type shopRequest struct {
	FlightCriteria struct {
		OriginDestCriteria []originDestCriteria
	}
	Paxs struct {
		Pax []requestPax
	}
	ShoppingCriteria struct{}
}

type originDestCriteria struct {
	DestArrivalCriteria struct{ IATALocationCode string }
	OriginDepCriteria   struct{ Date, IATALocationCode string }
	PreferredCabinType  *struct{ CabinTypeName string } `xml:",omitempty"`
}

type requestPax struct{ PaxID, PTC string }

// cabinNames are AF-KLM's cabin names. First class has none: the engine
// filters cabins itself, because the descriptor declares no filters (D58).
var cabinNames = map[air.Cabin]string{
	air.CabinEconomy:        "ECONOMY",
	air.CabinPremiumEconomy: "PREMIUM",
	air.CabinBusiness:       "BUSINESS",
}

// newShopRequest builds the AirShopping request. Carriers, DirectOnly and
// CorporateCodes are ignored: the engine filters the first two locally and
// refuses the third before it calls the adapter.
func newShopRequest(req air.SearchRequest) shopRequest {
	var r shopRequest
	for _, sl := range req.Slices {
		od := originDestCriteria{}
		od.DestArrivalCriteria.IATALocationCode = sl.Destination
		od.OriginDepCriteria.Date, od.OriginDepCriteria.IATALocationCode = sl.Date.String(), sl.Origin
		if name, ok := cabinNames[req.Cabin]; ok {
			od.PreferredCabinType = &struct{ CabinTypeName string }{name}
		}
		r.FlightCriteria.OriginDestCriteria = append(r.FlightCriteria.OriginDestCriteria, od)
	}
	for i, p := range req.Passengers {
		r.Paxs.Pax = append(r.Paxs.Pax, requestPax{PaxID: "PAX" + strconv.Itoa(i+1), PTC: p.Type})
	}
	return r
}

// shopRecipients are the airlines every search goes to.
//
// shortcut: one request with both ORAs is unverified against the sandbox, confirmed in M1 phase 4
var shopRecipients = []string{"AF", "KL"}

var shopHandlers = newNDCHandlers("/Response/OffersGroup/CarrierOffers/Offer")

// Shop implements adapter.Shopper: one AirShopping call, all offers in one batch.
func (*Adapter) Shop(ctx context.Context, c adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
	return func(yield func([]adapter.OfferState, error) bool) {
		offers, err := shop(ctx, c, req)
		if err != nil {
			yield(nil, err)
			return
		}
		yield(offers, nil)
	}
}

func shop(ctx context.Context, c adapter.Conn, req air.SearchRequest) ([]adapter.OfferState, error) {
	s, err := parseSettings(c.ID, c.Credentials)
	if err != nil {
		return nil, err
	}
	data, err := call(ctx, c, s, svcAirShopping, shopRecipients, newShopRequest(req))
	if err != nil {
		return nil, err
	}
	doc, err := decode(data, shopHandlers)
	if err != nil {
		return nil, err
	}
	return mapOffers(c.ID, doc, req.Passengers), nil
}
