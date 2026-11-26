package afklm

import (
	"encoding/xml"
	"strings"
)

// The ndc* types are the NDC-shaped result of the walker: strings as the
// supplier sent them. mapOffers and mapOrder turn them into air values. An
// OrderView response fills Offers with its one Order, so an order reuses the
// offer and item types.

type ndcDoc struct {
	Pax          []ndcPax
	Contacts     []ndcContact
	TicketDocs   []ndcTicketDoc
	Payments     []string // PaymentStatusCode of each PaymentInfo (phase 3's Pay reads them)
	Segments     []ndcSegment
	Journeys     []ndcJourney
	OriginDests  []ndcOriginDest
	PriceClasses []ndcPriceClass
	Bags         []ndcBag
	Offers       []ndcOffer
	Errors       []ndcError
}

type ndcPax struct {
	ID, PTC                       string
	Contact                       string // ContactInfoRefID
	First, Last, Title, BirthDate string
}

type ndcContact struct{ ID, Email, Phone string }

type ndcCoupon struct{ Number, Status, Seg string }

// ndcTicketDoc is one TicketDocInfo. It holds several Tickets when the ticket
// has conjunctions, each with its own number and coupons.
type ndcTicketDoc struct {
	Pax     string
	Items   []string // NDC order item IDs
	Tickets []ndcTicket
}

type ndcTicket struct {
	Number, Type string
	Coupons      []ndcCoupon
}

type ndcSegment struct {
	ID                          string
	Origin, Dest                string
	DepAt, ArrAt                string
	Marketing, Number, RBD      string
	Operating, OpNumber, OpName string
	HasOperating                bool
}

type ndcJourney struct {
	ID      string
	SegRefs []string
}

type ndcOriginDest struct {
	ID          string
	JourneyRefs []string
}

type ndcPriceClass struct{ ID, Name, FareBasis, Cabin string }

type ndcBag struct {
	ID, Type, Qty, Weight, Unit string
	cur                         string // unit of the weight being read
}

type ndcMoney struct{ Amount, Cur string }

type ndcTax struct {
	Code   string
	Amount ndcMoney
}

type ndcPrice struct {
	Base, TotalTax, Total ndcMoney
	Taxes                 []ndcTax
}

type ndcPenalty struct {
	Type, App, Desc string
	Amount          ndcMoney // Amount.Amount is empty when none is stated
}

// ndcFrag is one FareComponent fragment of a FareDetail (see mapFares).
type ndcFrag struct {
	Type       string // FareTypeCode
	Basis      string
	PriceClass string
	Segs       []string
	HasRule    bool
	Penalties  []ndcPenalty
}

type ndcItem struct {
	ID        string
	Status    string
	Mandatory bool
	Price     ndcPrice
	HasFare   bool
	Pax       []string // FareDetail/PaxRefID
	PriceType string   // FarePriceType/FarePriceTypeCode
	Frags     []ndcFrag
}

type ndcOfferBag struct {
	Ref      string
	Journeys []string // one entry may cover several journeys
	Pax      []string
}

type ndcJourneyClass struct{ Journey, PriceClass string }

type ndcOffer struct {
	ID, Owner, Expires string
	Status, TimeLimit  string // orders only
	Total              ndcMoney
	Classes            []ndcJourneyClass
	Bags               []ndcOfferBag
	Items              []ndcItem
}

type ndcError struct{ Code, Text, Status string }

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (o *ndcOffer) item() *ndcItem { return last(o.Items) }
func (i *ndcItem) frag() *ndcFrag  { return last(i.Frags) }

// newNDCHandlers returns the handlers for a response whose offers (or its
// order) sit at offerPath, such as "/Response/OffersGroup/CarrierOffers/Offer"
// for AirShopping, "/Response/PricedOffer" for OfferPrice and
// "/Response/Order" for OrderView, whose items are OrderItem, not OfferItem.
// The DataLists are the same everywhere, and paths an operation never sends
// are simply not met.
func newNDCHandlers(offerPath string) handlers[ndcDoc] {
	itemElem := "OfferItem"
	if strings.HasSuffix(offerPath, "/Order") {
		itemElem = "OrderItem"
	}
	const dl = "/Response/DataLists/"
	var (
		pax  = dl + "PaxList/Pax"
		seg  = dl + "PaxSegmentList/PaxSegment"
		jny  = dl + "PaxJourneyList/PaxJourney"
		od   = dl + "OriginDestList/OriginDest"
		pc   = dl + "PriceClassList/PriceClass"
		bag  = dl + "BaggageAllowanceList/BaggageAllowance"
		off  = offerPath
		itm  = off + "/" + itemElem
		itmP = itm + "/Price"
		fd   = itm + "/FareDetail"
		fc   = fd + "/FareComponent"
		pen  = fc + "/FareRule/Penalty"
		ob   = off + "/BaggageAllowance"
		jpc  = off + "/JourneyOverview/JourneyPriceClass"
		ci   = dl + "ContactInfoList/ContactInfo"
		tdi  = "/Response/TicketDocInfo"
		tkt  = tdi + "/Ticket"
		cpn  = tkt + "/Coupon"
		offE = "/Error"
	)
	offer := func(d *ndcDoc) *ndcOffer { return last(d.Offers) }
	item := func(d *ndcDoc) *ndcItem { return offer(d).item() }
	frag := func(d *ndcDoc) *ndcFrag { return item(d).frag() }
	seg1 := func(d *ndcDoc) *ndcSegment { return last(d.Segments) }
	cur := func(m func(*ndcDoc) *ndcMoney) func(*ndcDoc, xml.StartElement) {
		return func(d *ndcDoc, t xml.StartElement) { m(d).Cur = attr(t, "CurCode") }
	}
	amt := func(m func(*ndcDoc) *ndcMoney) func(*ndcDoc, string) {
		return func(d *ndcDoc, v string) { m(d).Amount = v }
	}
	offerTotal := func(d *ndcDoc) *ndcMoney { return &offer(d).Total }
	itemBase := func(d *ndcDoc) *ndcMoney { return &item(d).Price.Base }
	itemTax := func(d *ndcDoc) *ndcMoney { return &item(d).Price.TotalTax }
	itemTotal := func(d *ndcDoc) *ndcMoney { return &item(d).Price.Total }
	lastTax := func(d *ndcDoc) *ndcMoney { return &last(item(d).Price.Taxes).Amount }
	penAmt := func(d *ndcDoc) *ndcMoney { return &last(frag(d).Penalties).Amount }
	lastBag := func(d *ndcDoc) *ndcBag { return last(d.Bags) }
	pax1 := func(d *ndcDoc) *ndcPax { return last(d.Pax) }
	tdoc := func(d *ndcDoc) *ndcTicketDoc { return last(d.TicketDocs) }
	ticket := func(d *ndcDoc) *ndcTicket { return last(tdoc(d).Tickets) }
	coupon := func(d *ndcDoc) *ndcCoupon { return last(ticket(d).Coupons) }
	// first keeps the first value of a repeated element.
	first := func(dst func(*ndcDoc) *string) func(*ndcDoc, string) {
		return func(d *ndcDoc, v string) {
			if p := dst(d); *p == "" {
				*p = v
			}
		}
	}
	contact := func(d *ndcDoc) *ndcContact { return last(d.Contacts) }

	return handlers[ndcDoc]{
		start: map[string]func(*ndcDoc, xml.StartElement){
			pax: func(d *ndcDoc, _ xml.StartElement) { d.Pax = append(d.Pax, ndcPax{}) },
			seg: func(d *ndcDoc, _ xml.StartElement) { d.Segments = append(d.Segments, ndcSegment{}) },
			seg + "/OperatingCarrierInfo": func(d *ndcDoc, _ xml.StartElement) {
				seg1(d).HasOperating = true
			},
			jny: func(d *ndcDoc, _ xml.StartElement) { d.Journeys = append(d.Journeys, ndcJourney{}) },
			od:  func(d *ndcDoc, _ xml.StartElement) { d.OriginDests = append(d.OriginDests, ndcOriginDest{}) },
			pc:  func(d *ndcDoc, _ xml.StartElement) { d.PriceClasses = append(d.PriceClasses, ndcPriceClass{}) },
			bag: func(d *ndcDoc, _ xml.StartElement) { d.Bags = append(d.Bags, ndcBag{}) },
			bag + "/WeightAllowance/MaximumWeightMeasure": func(d *ndcDoc, t xml.StartElement) {
				lastBag(d).cur = attr(t, "UnitCode")
			},
			off:                             func(d *ndcDoc, _ xml.StartElement) { d.Offers = append(d.Offers, ndcOffer{}) },
			off + "/TotalPrice/TotalAmount": cur(offerTotal),
			jpc: func(d *ndcDoc, _ xml.StartElement) {
				o := offer(d)
				o.Classes = append(o.Classes, ndcJourneyClass{})
			},
			ob: func(d *ndcDoc, _ xml.StartElement) {
				o := offer(d)
				o.Bags = append(o.Bags, ndcOfferBag{})
			},
			itm: func(d *ndcDoc, _ xml.StartElement) {
				o := offer(d)
				o.Items = append(o.Items, ndcItem{})
			},
			itmP + "/BaseAmount":                cur(itemBase),
			itmP + "/TaxSummary/TotalTaxAmount": cur(itemTax),
			itmP + "/TotalAmount":               cur(itemTotal),
			itmP + "/TaxSummary/Tax": func(d *ndcDoc, _ xml.StartElement) {
				p := &item(d).Price
				p.Taxes = append(p.Taxes, ndcTax{})
			},
			itmP + "/TaxSummary/Tax/Amount": cur(lastTax),
			fd:                              func(d *ndcDoc, _ xml.StartElement) { item(d).HasFare = true },
			fc: func(d *ndcDoc, _ xml.StartElement) {
				i := item(d)
				i.Frags = append(i.Frags, ndcFrag{})
			},
			fc + "/FareRule": func(d *ndcDoc, _ xml.StartElement) { frag(d).HasRule = true },
			pen: func(d *ndcDoc, _ xml.StartElement) {
				f := frag(d)
				f.Penalties = append(f.Penalties, ndcPenalty{})
			},
			pen + "/PenaltyAmount": cur(penAmt),
			offE:                   func(d *ndcDoc, _ xml.StartElement) { d.Errors = append(d.Errors, ndcError{}) },
			ci:                     func(d *ndcDoc, _ xml.StartElement) { d.Contacts = append(d.Contacts, ndcContact{}) },
			tdi:                    func(d *ndcDoc, _ xml.StartElement) { d.TicketDocs = append(d.TicketDocs, ndcTicketDoc{}) },
			tkt: func(d *ndcDoc, _ xml.StartElement) {
				td := tdoc(d)
				td.Tickets = append(td.Tickets, ndcTicket{})
			},
			cpn: func(d *ndcDoc, _ xml.StartElement) {
				t := ticket(d)
				t.Coupons = append(t.Coupons, ndcCoupon{})
			},
		},
		leaf: map[string]func(*ndcDoc, string){
			pax + "/PaxID": func(d *ndcDoc, v string) { last(d.Pax).ID = v },
			pax + "/PTC":   func(d *ndcDoc, v string) { last(d.Pax).PTC = v },

			pax + "/ContactInfoRefID":             func(d *ndcDoc, v string) { pax1(d).Contact = v },
			pax + "/Individual/GivenName":         func(d *ndcDoc, v string) { pax1(d).First = v },
			pax + "/Individual/Surname":           func(d *ndcDoc, v string) { pax1(d).Last = v },
			pax + "/Individual/TitleName":         func(d *ndcDoc, v string) { pax1(d).Title = v },
			pax + "/Individual/Birthdate":         func(d *ndcDoc, v string) { pax1(d).BirthDate = v },
			ci + "/ContactInfoID":                 func(d *ndcDoc, v string) { contact(d).ID = v },
			ci + "/EmailAddress/EmailAddressText": first(func(d *ndcDoc) *string { return &contact(d).Email }),
			ci + "/Phone/PhoneNumber":             first(func(d *ndcDoc) *string { return &contact(d).Phone }),

			seg + "/PaxSegmentID":                      func(d *ndcDoc, v string) { seg1(d).ID = v },
			seg + "/Dep/IATALocationCode":              func(d *ndcDoc, v string) { seg1(d).Origin = v },
			seg + "/Dep/AircraftScheduledDateTime":     func(d *ndcDoc, v string) { seg1(d).DepAt = v },
			seg + "/Arrival/IATALocationCode":          func(d *ndcDoc, v string) { seg1(d).Dest = v },
			seg + "/Arrival/AircraftScheduledDateTime": func(d *ndcDoc, v string) { seg1(d).ArrAt = v },
			seg + "/MarketingCarrierInfo/CarrierDesigCode": func(d *ndcDoc, v string) {
				seg1(d).Marketing = v
			},
			seg + "/MarketingCarrierInfo/MarketingCarrierFlightNumberText": func(d *ndcDoc, v string) {
				seg1(d).Number = v
			},
			seg + "/MarketingCarrierInfo/RBDCode": func(d *ndcDoc, v string) { seg1(d).RBD = v },
			seg + "/OperatingCarrierInfo/CarrierDesigCode": func(d *ndcDoc, v string) {
				seg1(d).Operating = v
			},
			seg + "/OperatingCarrierInfo/OperatingCarrierFlightNumberText": func(d *ndcDoc, v string) {
				seg1(d).OpNumber = v
			},
			seg + "/OperatingCarrierInfo/CarrierName": func(d *ndcDoc, v string) { seg1(d).OpName = v },

			jny + "/PaxJourneyID": func(d *ndcDoc, v string) { last(d.Journeys).ID = v },
			jny + "/PaxSegmentRefID": func(d *ndcDoc, v string) {
				j := last(d.Journeys)
				j.SegRefs = append(j.SegRefs, v)
			},

			od + "/OriginDestID": func(d *ndcDoc, v string) { last(d.OriginDests).ID = v },
			od + "/PaxJourneyRefID": func(d *ndcDoc, v string) {
				o := last(d.OriginDests)
				o.JourneyRefs = append(o.JourneyRefs, v)
			},

			pc + "/PriceClassID":            func(d *ndcDoc, v string) { last(d.PriceClasses).ID = v },
			pc + "/Name":                    func(d *ndcDoc, v string) { last(d.PriceClasses).Name = v },
			pc + "/FareBasisCode":           func(d *ndcDoc, v string) { last(d.PriceClasses).FareBasis = v },
			pc + "/CabinType/CabinTypeName": func(d *ndcDoc, v string) { last(d.PriceClasses).Cabin = v },

			bag + "/BaggageAllowanceID":      func(d *ndcDoc, v string) { lastBag(d).ID = v },
			bag + "/TypeCode":                func(d *ndcDoc, v string) { lastBag(d).Type = v },
			bag + "/PieceAllowance/TotalQty": func(d *ndcDoc, v string) { lastBag(d).Qty = v },
			// An allowance may give the weight in KG and again in LBS: keep the KG one.
			bag + "/WeightAllowance/MaximumWeightMeasure": func(d *ndcDoc, v string) {
				if b := lastBag(d); b.cur == "KG" || b.Weight == "" {
					b.Weight, b.Unit = v, b.cur
				}
			},

			off + "/OfferID":                  func(d *ndcDoc, v string) { offer(d).ID = v },
			off + "/OrderID":                  func(d *ndcDoc, v string) { offer(d).ID = v },
			off + "/StatusCode":               func(d *ndcDoc, v string) { offer(d).Status = v },
			off + "/PaymentTimeLimitDateTime": func(d *ndcDoc, v string) { offer(d).TimeLimit = v },
			off + "/OwnerCode":                func(d *ndcDoc, v string) { offer(d).Owner = v },
			off + "/OfferExpirationDateTime":  func(d *ndcDoc, v string) { offer(d).Expires = v },
			off + "/TotalPrice/TotalAmount":   amt(offerTotal),
			jpc + "/PaxJourneyRefID":          func(d *ndcDoc, v string) { last(offer(d).Classes).Journey = v },
			jpc + "/PriceClassRefID":          func(d *ndcDoc, v string) { last(offer(d).Classes).PriceClass = v },
			ob + "/BaggageAllowanceRefID":     func(d *ndcDoc, v string) { last(offer(d).Bags).Ref = v },
			ob + "/PaxJourneyRefID": func(d *ndcDoc, v string) {
				b := last(offer(d).Bags)
				b.Journeys = append(b.Journeys, v)
			},
			ob + "/PaxRefID": func(d *ndcDoc, v string) {
				b := last(offer(d).Bags)
				b.Pax = append(b.Pax, v)
			},

			itm + "/OfferItemID":                func(d *ndcDoc, v string) { item(d).ID = v },
			itm + "/OrderItemID":                func(d *ndcDoc, v string) { item(d).ID = v },
			itm + "/StatusCode":                 func(d *ndcDoc, v string) { item(d).Status = v },
			itm + "/MandatoryInd":               func(d *ndcDoc, v string) { item(d).Mandatory = v == "true" },
			itmP + "/BaseAmount":                amt(itemBase),
			itmP + "/TaxSummary/TotalTaxAmount": amt(itemTax),
			itmP + "/TotalAmount":               amt(itemTotal),
			itmP + "/TaxSummary/Tax/TaxCode":    func(d *ndcDoc, v string) { last(item(d).Price.Taxes).Code = v },
			itmP + "/TaxSummary/Tax/Amount":     amt(lastTax),

			fd + "/PaxRefID": func(d *ndcDoc, v string) {
				i := item(d)
				i.Pax = append(i.Pax, v)
			},
			fd + "/FarePriceType/FarePriceTypeCode": func(d *ndcDoc, v string) { item(d).PriceType = v },
			fc + "/FareTypeCode":                    func(d *ndcDoc, v string) { frag(d).Type = v },
			fc + "/FareBasisCode":                   func(d *ndcDoc, v string) { frag(d).Basis = v },
			fc + "/PriceClassRefID":                 func(d *ndcDoc, v string) { frag(d).PriceClass = v },
			fc + "/PaxSegmentRefID": func(d *ndcDoc, v string) {
				f := frag(d)
				f.Segs = append(f.Segs, v)
			},
			pen + "/TypeCode":      func(d *ndcDoc, v string) { last(frag(d).Penalties).Type = v },
			pen + "/AppCode":       func(d *ndcDoc, v string) { last(frag(d).Penalties).App = v },
			pen + "/DescText":      func(d *ndcDoc, v string) { last(frag(d).Penalties).Desc = v },
			pen + "/PenaltyAmount": amt(penAmt),

			tdi + "/PaxRefID": func(d *ndcDoc, v string) { tdoc(d).Pax = v },
			tdi + "/RefdOrder/OrderItem/OrderItemRefID": func(d *ndcDoc, v string) {
				td := tdoc(d)
				td.Items = append(td.Items, v)
			},
			tkt + "/TicketNumber":      func(d *ndcDoc, v string) { ticket(d).Number = v },
			tkt + "/TicketDocTypeCode": func(d *ndcDoc, v string) { ticket(d).Type = v },
			cpn + "/CouponNumber":      func(d *ndcDoc, v string) { coupon(d).Number = v },
			cpn + "/CouponStatusCode":  func(d *ndcDoc, v string) { coupon(d).Status = v },
			cpn + "/CurrentCouponFlightInfo/CurrentAirlineInfo/PaxSegmentRefID": func(d *ndcDoc, v string) { coupon(d).Seg = v },
			"/PaymentInfo/PaymentStatusCode":                                    func(d *ndcDoc, v string) { d.Payments = append(d.Payments, v) },

			offE + "/Code":       func(d *ndcDoc, v string) { last(d.Errors).Code = v },
			offE + "/DescText":   func(d *ndcDoc, v string) { last(d.Errors).Text = v },
			offE + "/StatusText": func(d *ndcDoc, v string) { last(d.Errors).Status = v },
		},
	}
}
