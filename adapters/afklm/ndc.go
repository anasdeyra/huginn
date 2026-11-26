package afklm

import "encoding/xml"

// The ndc* types are the NDC-shaped result of the walker: strings as the
// supplier sent them. mapOffers turns them into air values.

type ndcDoc struct {
	Pax          []ndcPax
	Segments     []ndcSegment
	Journeys     []ndcJourney
	OriginDests  []ndcOriginDest
	PriceClasses []ndcPriceClass
	Bags         []ndcBag
	Offers       []ndcOffer
	Errors       []ndcError
}

type ndcPax struct{ ID, PTC string }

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

// newNDCHandlers returns the handlers for an offer response whose offers sit
// at offerPath, such as "/Response/OffersGroup/CarrierOffers/Offer" for
// AirShopping. OfferPrice differs only in that path (phase 2); the DataLists
// are the same.
func newNDCHandlers(offerPath string) handlers[ndcDoc] {
	const dl = "/Response/DataLists/"
	var (
		pax  = dl + "PaxList/Pax"
		seg  = dl + "PaxSegmentList/PaxSegment"
		jny  = dl + "PaxJourneyList/PaxJourney"
		od   = dl + "OriginDestList/OriginDest"
		pc   = dl + "PriceClassList/PriceClass"
		bag  = dl + "BaggageAllowanceList/BaggageAllowance"
		off  = offerPath
		itm  = off + "/OfferItem"
		itmP = itm + "/Price"
		fd   = itm + "/FareDetail"
		fc   = fd + "/FareComponent"
		pen  = fc + "/FareRule/Penalty"
		ob   = off + "/BaggageAllowance"
		jpc  = off + "/JourneyOverview/JourneyPriceClass"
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
				lastBag(d).Unit = attr(t, "UnitCode")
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
		},
		leaf: map[string]func(*ndcDoc, string){
			pax + "/PaxID": func(d *ndcDoc, v string) { last(d.Pax).ID = v },
			pax + "/PTC":   func(d *ndcDoc, v string) { last(d.Pax).PTC = v },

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

			bag + "/BaggageAllowanceID":                   func(d *ndcDoc, v string) { lastBag(d).ID = v },
			bag + "/TypeCode":                             func(d *ndcDoc, v string) { lastBag(d).Type = v },
			bag + "/PieceAllowance/TotalQty":              func(d *ndcDoc, v string) { lastBag(d).Qty = v },
			bag + "/WeightAllowance/MaximumWeightMeasure": func(d *ndcDoc, v string) { lastBag(d).Weight = v },

			off + "/OfferID":                 func(d *ndcDoc, v string) { offer(d).ID = v },
			off + "/OwnerCode":               func(d *ndcDoc, v string) { offer(d).Owner = v },
			off + "/OfferExpirationDateTime": func(d *ndcDoc, v string) { offer(d).Expires = v },
			off + "/TotalPrice/TotalAmount":  amt(offerTotal),
			jpc + "/PaxJourneyRefID":         func(d *ndcDoc, v string) { last(offer(d).Classes).Journey = v },
			jpc + "/PriceClassRefID":         func(d *ndcDoc, v string) { last(offer(d).Classes).PriceClass = v },
			ob + "/BaggageAllowanceRefID":    func(d *ndcDoc, v string) { last(offer(d).Bags).Ref = v },
			ob + "/PaxJourneyRefID": func(d *ndcDoc, v string) {
				b := last(offer(d).Bags)
				b.Journeys = append(b.Journeys, v)
			},
			ob + "/PaxRefID": func(d *ndcDoc, v string) {
				b := last(offer(d).Bags)
				b.Pax = append(b.Pax, v)
			},

			itm + "/OfferItemID":                func(d *ndcDoc, v string) { item(d).ID = v },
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

			offE + "/Code":       func(d *ndcDoc, v string) { last(d.Errors).Code = v },
			offE + "/DescText":   func(d *ndcDoc, v string) { last(d.Errors).Text = v },
			offE + "/StatusText": func(d *ndcDoc, v string) { last(d.Errors).Status = v },
		},
	}
}
