package afklm

import (
	"context"
	"iter"
	"log/slog"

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
		r.Paxs.Pax = append(r.Paxs.Pax, requestPax{PaxID: paxID(i), PTC: p.Type})
	}
	return r
}

// shopRecipients are the airlines every search goes to, one request each:
// AF-KLM rejects a request with two ORAs as a content validation error.
var shopRecipients = []string{"AF", "KL"}

var shopHandlers = newNDCHandlers("/Response/OffersGroup/CarrierOffers/Offer")

// Shop implements adapter.Shopper. It sends one AirShopping call per airline
// at the same time and yields each airline's offers as they arrive. It fails
// only when no airline gave an offer. An airline that fails beside one that
// gave offers is logged, so an agency refused by one airline (NDC error 72G,
// point of sale) still gets the other's offers.
//
// shortcut: air.Coverage has no per-airline status, so a search that lost one airline reads ok and only the log says why, upgrade when a caller needs it
func (*Adapter) Shop(ctx context.Context, c adapter.Conn, req air.SearchRequest) iter.Seq2[[]adapter.OfferState, error] {
	return func(yield func([]adapter.OfferState, error) bool) {
		s, err := parseSettings(c.ID, c.Credentials)
		if err != nil {
			yield(nil, err)
			return
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel() // stops the other call when the consumer stops early
		type result struct {
			i      int
			offers []adapter.OfferState
			err    error
		}
		results := make(chan result, len(shopRecipients)) // buffered: no call blocks after an early stop
		for i, ora := range shopRecipients {
			go func() {
				offers, err := shop(ctx, c, s, req, ora)
				results <- result{i, offers, err}
			}()
		}
		errs := make([]error, len(shopRecipients))
		offered := false
		for range shopRecipients {
			r := <-results
			switch {
			case r.err != nil:
				errs[r.i] = r.err
			case len(r.offers) > 0:
				offered = true
				if !yield(r.offers, nil) {
					return
				}
			}
		}
		for i, err := range errs {
			switch {
			case err == nil:
			case !offered:
				yield(nil, err) // the first airline's error, in shopRecipients order
				return
			default:
				slog.Warn("afklm: airline search failed", "connection", c.ID, "airline", shopRecipients[i], "err", err)
			}
		}
	}
}

func shop(ctx context.Context, c adapter.Conn, s settings, req air.SearchRequest, ora string) ([]adapter.OfferState, error) {
	data, err := call(ctx, c, s, svcAirShopping, []string{ora}, newShopRequest(req))
	if err != nil {
		return nil, err
	}
	doc, err := decode(svcAirShopping, data, shopHandlers)
	if err != nil {
		return nil, err
	}
	return mapOffers(c.ID, doc, req.Passengers), nil
}
