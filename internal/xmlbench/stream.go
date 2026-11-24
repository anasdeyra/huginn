package xmlbench

import (
	"bytes"
	"encoding/xml"
	"io"
)

// handlers maps element paths, relative to the root element, to the code that
// fills the result: start runs when an element opens, leaf when it closes,
// with the element's own text.
type handlers[S any] struct {
	start map[string]func(*S, xml.StartElement)
	leaf  map[string]func(*S, string)
}

// last returns a pointer to the final element of s.
func last[T any](s []T) *T { return &s[len(s)-1] }

// stream walks data with Decoder.RawToken and dispatches on the element path.
// RawToken skips namespace translation and end-tag checks, which made it about
// 20% faster than Token on the M0 samples. That is safe here, because paths use
// local names only (D68). The path lives in one reused buffer and the map
// lookups use string(path) directly, which the compiler does without allocating.
func stream[S any](data []byte, s *S, h handlers[S]) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	var path, text []byte
	var marks []int
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			marks = append(marks, len(path))
			if len(marks) > 1 { // the root element has the empty path
				path = append(append(path, '/'), t.Name.Local...)
			}
			if f := h.start[string(path)]; f != nil {
				f(s, t)
			}
			text = text[:0]
		case xml.CharData:
			text = append(text, t...)
		case xml.EndElement:
			if f := h.leaf[string(path)]; f != nil {
				f(s, string(text))
			}
			path = path[:marks[len(marks)-1]]
			marks = marks[:len(marks)-1]
			text = text[:0]
		}
	}
}

// UnmarshalMasterPricer decodes a MasterPricer reply with xml.Unmarshal.
func UnmarshalMasterPricer(data []byte) (*MPReply, error) {
	var e MPEnvelope
	if err := xml.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	return &e.Reply, nil
}

// UnmarshalReshop decodes an OrderReshop reply with xml.Unmarshal.
func UnmarshalReshop(data []byte) (*RSReply, error) {
	var e RSEnvelope
	if err := xml.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	return &e.Reply, nil
}

// StreamMasterPricer decodes a MasterPricer reply token by token into the
// same structs UnmarshalMasterPricer fills.
func StreamMasterPricer(data []byte) (*MPReply, error) {
	r := &MPReply{}
	return r, stream(data, r, mpHandlers)
}

// StreamReshop decodes an OrderReshop reply token by token into the same
// structs UnmarshalReshop fills.
func StreamReshop(data []byte) (*RSReply, error) {
	r := &RSReply{}
	return r, stream(data, r, rsHandlers)
}

const mp = "/Body/Fare_MasterPricerTravelBoardSearchReply"

func mpLeg(r *MPReply) *MPLeg         { return last(r.Legs) }
func mpGroup(r *MPReply) *MPGroup     { return last(mpLeg(r).Groups) }
func mpFlight(r *MPReply) *MPFlight   { return last(mpGroup(r).Flights) }
func mpRec(r *MPReply) *MPRecommend   { return last(r.Recs) }
func mpPax(r *MPReply) *MPPaxFare     { return last(mpRec(r).Pax) }
func mpFareSeg(r *MPReply) *MPFareSeg { return last(mpPax(r).Fares) }
func mpComp(r *MPReply) *MPComponent  { return last(mpFareSeg(r).Components) }

const (
	mpFl   = mp + "/flightIndex/groupOfFlights/flightDetails/flightInformation"
	mpPDT  = mpFl + "/productDateTime"
	mpRecP = mp + "/recommendation"
	mpPaxP = mpRecP + "/paxFareProduct"
	mpFSeg = mpPaxP + "/fareDetails"
	mpComP = mpFSeg + "/groupOfFares"
)

var mpHandlers = handlers[MPReply]{
	start: map[string]func(*MPReply, xml.StartElement){
		mp + "/familyInformation":          func(r *MPReply, _ xml.StartElement) { r.Families = append(r.Families, MPFamily{}) },
		mp + "/flightIndex":                func(r *MPReply, _ xml.StartElement) { r.Legs = append(r.Legs, MPLeg{}) },
		mp + "/flightIndex/groupOfFlights": func(r *MPReply, _ xml.StartElement) { l := mpLeg(r); l.Groups = append(l.Groups, MPGroup{}) },
		mpFl:                               func(r *MPReply, _ xml.StartElement) { g := mpGroup(r); g.Flights = append(g.Flights, MPFlight{}) },
		mpRecP:                             func(r *MPReply, _ xml.StartElement) { r.Recs = append(r.Recs, MPRecommend{}) },
		mpPaxP:                             func(r *MPReply, _ xml.StartElement) { c := mpRec(r); c.Pax = append(c.Pax, MPPaxFare{}) },
		mpFSeg:                             func(r *MPReply, _ xml.StartElement) { p := mpPax(r); p.Fares = append(p.Fares, MPFareSeg{}) },
		mpComP: func(r *MPReply, _ xml.StartElement) {
			f := mpFareSeg(r)
			f.Components = append(f.Components, MPComponent{})
		},
	},
	leaf: map[string]func(*MPReply, string){
		mp + "/conversionRate/conversionRateDetail/currency": func(r *MPReply, v string) { r.Currency = v },
		mp + "/familyInformation/refNumber":                  func(r *MPReply, v string) { last(r.Families).Ref = v },
		mp + "/familyInformation/fareFamilyname":             func(r *MPReply, v string) { last(r.Families).Name = v },
		mp + "/flightIndex/requestedSegmentRef/segRef":       func(r *MPReply, v string) { mpLeg(r).SegRef = v },
		mp + "/flightIndex/groupOfFlights/propFlightGrDetail/flightProposal/ref": func(r *MPReply, v string) {
			g := mpGroup(r)
			g.Refs = append(g.Refs, v)
		},
		mpPDT + "/dateOfDeparture": func(r *MPReply, v string) { mpFlight(r).DepDate = v },
		mpPDT + "/timeOfDeparture": func(r *MPReply, v string) { mpFlight(r).DepTime = v },
		mpPDT + "/dateOfArrival":   func(r *MPReply, v string) { mpFlight(r).ArrDate = v },
		mpPDT + "/timeOfArrival":   func(r *MPReply, v string) { mpFlight(r).ArrTime = v },
		mpFl + "/location/locationId": func(r *MPReply, v string) {
			f := mpFlight(r)
			f.Airports = append(f.Airports, v)
		},
		mpFl + "/companyId/marketingCarrier": func(r *MPReply, v string) { mpFlight(r).Marketing = v },
		mpFl + "/companyId/operatingCarrier": func(r *MPReply, v string) { mpFlight(r).Operating = v },
		mpFl + "/flightOrtrainNumber":        func(r *MPReply, v string) { mpFlight(r).Number = v },

		mpRecP + "/itemNumber/itemNumberId/number": func(r *MPReply, v string) { mpRec(r).Number = v },
		mpRecP + "/recPriceInfo/monetaryDetail/amount": func(r *MPReply, v string) {
			c := mpRec(r)
			c.Amounts = append(c.Amounts, v)
		},
		mpRecP + "/segmentFlightRef/referencingDetail/refNumber": func(r *MPReply, v string) {
			c := mpRec(r)
			c.FlightRefs = append(c.FlightRefs, v)
		},
		mpPaxP + "/paxReference/ptc":                               func(r *MPReply, v string) { mpPax(r).PTC = v },
		mpPaxP + "/paxReference/traveller/ref":                     func(r *MPReply, v string) { mpPax(r).Traveller = v },
		mpPaxP + "/paxFareDetail/totalFareAmount":                  func(r *MPReply, v string) { mpPax(r).Total = v },
		mpPaxP + "/paxFareDetail/totalTaxAmount":                   func(r *MPReply, v string) { mpPax(r).Tax = v },
		mpFSeg + "/segmentRef/segRef":                              func(r *MPReply, v string) { mpFareSeg(r).SegRef = v },
		mpComP + "/productInformation/cabinProduct/rbd":            func(r *MPReply, v string) { mpComp(r).BookingClass = v },
		mpComP + "/productInformation/cabinProduct/cabin":          func(r *MPReply, v string) { mpComp(r).Cabin = v },
		mpComP + "/productInformation/fareProductDetail/fareBasis": func(r *MPReply, v string) { mpComp(r).FareBasis = v },
		mpComP + "/productInformation/fareProductDetail/fareType":  func(r *MPReply, v string) { mpComp(r).FareType = v },
		mpComP + "/fareFamiliesRef/referencingDetail/refNumber":    func(r *MPReply, v string) { mpComp(r).FamilyRef = v },
	},
}

const (
	rs    = "/Body/AMA_TravelOrderReshopRS/Response"
	rsSeg = rs + "/DataLists/PaxSegmentList/PaxSegment"
	rsJny = rs + "/DataLists/PaxJourneyList/PaxJourney"
	rsOff = rs + "/ReshopResults/ReshopOffers/ReshopOffer"
	rsItm = rsOff + "/AddOfferItem"
	rsFD  = rsItm + "/FareDetail"
	rsFC  = rsFD + "/FareComponent"
	rsTot = rsFD + "/Price/TotalAmount/DetailCurrencyPrice/Total"
	rsBas = rsFD + "/Price/BaseAmount"
	rsTax = rsFD + "/Price/Taxes/Total"
)

func rsSegment(r *RSReply) *RSSegment { return last(r.Segments) }
func rsOffer(r *RSReply) *RSOffer     { return last(r.Offers) }
func rsItem(r *RSReply) *RSItem       { return last(rsOffer(r).Items) }
func rsFare(r *RSReply) *RSFare       { return last(rsItem(r).Fares) }

// currency copies the Code attribute of a money element, which Unmarshal
// reads through the `Code,attr` tag of RSMoney.
func currency(m func(*RSReply) *RSMoney) func(*RSReply, xml.StartElement) {
	return func(r *RSReply, t xml.StartElement) {
		for _, a := range t.Attr {
			if a.Name.Local == "Code" {
				m(r).Currency = a.Value
			}
		}
	}
}

func rsTotal(r *RSReply) *RSMoney { return &rsItem(r).Total }
func rsBase(r *RSReply) *RSMoney  { return &rsItem(r).Base }
func rsTaxes(r *RSReply) *RSMoney { return &rsItem(r).Tax }

var rsHandlers = handlers[RSReply]{
	start: map[string]func(*RSReply, xml.StartElement){
		rsSeg:                         func(r *RSReply, _ xml.StartElement) { r.Segments = append(r.Segments, RSSegment{}) },
		rsJny:                         func(r *RSReply, _ xml.StartElement) { r.Journeys = append(r.Journeys, RSJourney{}) },
		rs + "/DataLists/PaxList/Pax": func(r *RSReply, _ xml.StartElement) { r.Passengers = append(r.Passengers, RSPax{}) },
		rs + "/DataLists/PriceClassList/PriceClass": func(r *RSReply, _ xml.StartElement) {
			r.PriceClasses = append(r.PriceClasses, RSPriceClass{})
		},
		rsOff: func(r *RSReply, _ xml.StartElement) { r.Offers = append(r.Offers, RSOffer{}) },
		rsOff + "/JourneyOverview/JourneyPriceClass": func(r *RSReply, _ xml.StartElement) {
			o := rsOffer(r)
			o.Classes = append(o.Classes, RSJourneyClass{})
		},
		rsItm: func(r *RSReply, _ xml.StartElement) { o := rsOffer(r); o.Items = append(o.Items, RSItem{}) },
		rsFC:  func(r *RSReply, _ xml.StartElement) { i := rsItem(r); i.Fares = append(i.Fares, RSFare{}) },
		rsTot: currency(rsTotal),
		rsBas: currency(rsBase),
		rsTax: currency(rsTaxes),
	},
	leaf: map[string]func(*RSReply, string){
		rsSeg + "/PaxSegmentID":                          func(r *RSReply, v string) { rsSegment(r).ID = v },
		rsSeg + "/Dep/IATA_LocationCode":                 func(r *RSReply, v string) { rsSegment(r).Origin = v },
		rsSeg + "/Dep/AircraftScheduledDateTime":         func(r *RSReply, v string) { rsSegment(r).DepAt = v },
		rsSeg + "/Arrival/IATA_LocationCode":             func(r *RSReply, v string) { rsSegment(r).Dest = v },
		rsSeg + "/Arrival/AircraftScheduledDateTime":     func(r *RSReply, v string) { rsSegment(r).ArrAt = v },
		rsSeg + "/MarketingCarrierInfo/CarrierDesigCode": func(r *RSReply, v string) { rsSegment(r).Marketing = v },
		rsSeg + "/MarketingCarrierInfo/MarketingCarrierFlightNumberText": func(r *RSReply, v string) {
			rsSegment(r).Number = v
		},
		rsSeg + "/OperatingCarrierInfo/CarrierDesigCode": func(r *RSReply, v string) { rsSegment(r).Operating = v },
		rsJny + "/PaxJourneyID":                          func(r *RSReply, v string) { last(r.Journeys).ID = v },
		rsJny + "/PaxSegmentRefID": func(r *RSReply, v string) {
			j := last(r.Journeys)
			j.SegRefs = append(j.SegRefs, v)
		},
		rs + "/DataLists/PaxList/Pax/PaxID":                      func(r *RSReply, v string) { last(r.Passengers).ID = v },
		rs + "/DataLists/PaxList/Pax/PTC":                        func(r *RSReply, v string) { last(r.Passengers).PTC = v },
		rs + "/DataLists/PriceClassList/PriceClass/PriceClassID": func(r *RSReply, v string) { last(r.PriceClasses).ID = v },
		rs + "/DataLists/PriceClassList/PriceClass/Name":         func(r *RSReply, v string) { last(r.PriceClasses).Name = v },

		rsOff + "/OfferID":                 func(r *RSReply, v string) { rsOffer(r).ID = v },
		rsOff + "/OwnerCode":               func(r *RSReply, v string) { rsOffer(r).Owner = v },
		rsOff + "/OfferExpirationDateTime": func(r *RSReply, v string) { rsOffer(r).Expires = v },
		rsOff + "/TotalPrice/TotalAmount":  func(r *RSReply, v string) { rsOffer(r).Total = v },
		rsOff + "/JourneyOverview/JourneyPriceClass/PriceClassRefID": func(r *RSReply, v string) {
			last(rsOffer(r).Classes).PriceClass = v
		},
		rsOff + "/JourneyOverview/JourneyPriceClass/PaxJourneyRefID": func(r *RSReply, v string) {
			last(rsOffer(r).Classes).Journey = v
		},
		rsItm + "/OfferItemID":                 func(r *RSReply, v string) { rsItem(r).ID = v },
		rsFD + "/PassengerRefs":                func(r *RSReply, v string) { rsItem(r).PaxRefs = v },
		rsTot:                                  func(r *RSReply, v string) { rsTotal(r).Amount = v },
		rsBas:                                  func(r *RSReply, v string) { rsBase(r).Amount = v },
		rsTax:                                  func(r *RSReply, v string) { rsTaxes(r).Amount = v },
		rsFC + "/FareBasis/FareBasisCode/Code": func(r *RSReply, v string) { rsFare(r).FareBasis = v },
		rsFC + "/FareBasis/RBD":                func(r *RSReply, v string) { rsFare(r).RBD = v },
		rsFC + "/FareBasis/CabinType/CabinTypeCode": func(r *RSReply, v string) { rsFare(r).Cabin = v },
		rsFC + "/PriceClassRef":                     func(r *RSReply, v string) { rsFare(r).PriceClass = v },
		rsFC + "/SegmentRefs":                       func(r *RSReply, v string) { rsFare(r).SegRefs = v },
	},
}
