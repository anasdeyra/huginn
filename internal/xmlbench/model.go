// Package xmlbench compares two ways to decode a supplier's XML reply into
// typed structs: encoding/xml Unmarshal and a hand-written streaming decoder
// over xml.Decoder.Token. It only serves the benchmarks in this directory.
//
// The structs model the subset an adapter would read. Amounts and dates stay
// strings so the comparison measures XML decoding, not number parsing.
package xmlbench

// MPEnvelope is a MasterPricer SOAP reply (Amadeus XML, no namespaces on the payload).
type MPEnvelope struct {
	Reply MPReply `xml:"Body>Fare_MasterPricerTravelBoardSearchReply"`
}

// MPReply is the payload of a Fare_MasterPricerTravelBoardSearch reply.
type MPReply struct {
	Currency string        `xml:"conversionRate>conversionRateDetail>currency"`
	Families []MPFamily    `xml:"familyInformation"`
	Legs     []MPLeg       `xml:"flightIndex"`
	Recs     []MPRecommend `xml:"recommendation"`
}

// MPFamily is a fare family a fare refers to by number.
type MPFamily struct {
	Ref  string `xml:"refNumber"`
	Name string `xml:"fareFamilyname"`
}

// MPLeg holds the flight proposals for one requested segment.
type MPLeg struct {
	SegRef string    `xml:"requestedSegmentRef>segRef"`
	Groups []MPGroup `xml:"groupOfFlights"`
}

// MPGroup is one flight proposal: its flights chained, in order.
type MPGroup struct {
	Refs    []string   `xml:"propFlightGrDetail>flightProposal>ref"`
	Flights []MPFlight `xml:"flightDetails>flightInformation"`
}

// MPFlight is one flight with carrier, number, airports, dates and times.
type MPFlight struct {
	DepDate   string   `xml:"productDateTime>dateOfDeparture"`
	DepTime   string   `xml:"productDateTime>timeOfDeparture"`
	ArrDate   string   `xml:"productDateTime>dateOfArrival"`
	ArrTime   string   `xml:"productDateTime>timeOfArrival"`
	Airports  []string `xml:"location>locationId"` // departure, then arrival
	Marketing string   `xml:"companyId>marketingCarrier"`
	Operating string   `xml:"companyId>operatingCarrier"`
	Number    string   `xml:"flightOrtrainNumber"`
}

// MPRecommend is a priced combination of flight proposals.
type MPRecommend struct {
	Number     string      `xml:"itemNumber>itemNumberId>number"`
	Amounts    []string    `xml:"recPriceInfo>monetaryDetail>amount"` // total, then taxes
	FlightRefs []string    `xml:"segmentFlightRef>referencingDetail>refNumber"`
	Pax        []MPPaxFare `xml:"paxFareProduct"`
}

// MPPaxFare is the price and fare components for one passenger type.
type MPPaxFare struct {
	PTC       string      `xml:"paxReference>ptc"`
	Traveller string      `xml:"paxReference>traveller>ref"`
	Total     string      `xml:"paxFareDetail>totalFareAmount"`
	Tax       string      `xml:"paxFareDetail>totalTaxAmount"`
	Fares     []MPFareSeg `xml:"fareDetails"`
}

// MPFareSeg is the fare components of one requested segment.
type MPFareSeg struct {
	SegRef     string        `xml:"segmentRef>segRef"`
	Components []MPComponent `xml:"groupOfFares"`
}

// MPComponent is one fare component with its booking class.
type MPComponent struct {
	BookingClass string `xml:"productInformation>cabinProduct>rbd"`
	Cabin        string `xml:"productInformation>cabinProduct>cabin"`
	FareBasis    string `xml:"productInformation>fareProductDetail>fareBasis"`
	FareType     string `xml:"productInformation>fareProductDetail>fareType"`
	FamilyRef    string `xml:"fareFamiliesRef>referencingDetail>refNumber"`
}

// RSEnvelope is an NDC OrderReshop SOAP reply (IATA NDC style, namespaced).
type RSEnvelope struct {
	Reply RSReply `xml:"Body>AMA_TravelOrderReshopRS>Response"`
}

// RSReply is the Response of an OrderReshop reply.
type RSReply struct {
	Segments     []RSSegment    `xml:"DataLists>PaxSegmentList>PaxSegment"`
	Journeys     []RSJourney    `xml:"DataLists>PaxJourneyList>PaxJourney"`
	Passengers   []RSPax        `xml:"DataLists>PaxList>Pax"`
	PriceClasses []RSPriceClass `xml:"DataLists>PriceClassList>PriceClass"`
	Offers       []RSOffer      `xml:"ReshopResults>ReshopOffers>ReshopOffer"`
}

// RSSegment is one passenger segment.
type RSSegment struct {
	ID        string `xml:"PaxSegmentID"`
	Origin    string `xml:"Dep>IATA_LocationCode"`
	DepAt     string `xml:"Dep>AircraftScheduledDateTime"`
	Dest      string `xml:"Arrival>IATA_LocationCode"`
	ArrAt     string `xml:"Arrival>AircraftScheduledDateTime"`
	Marketing string `xml:"MarketingCarrierInfo>CarrierDesigCode"`
	Number    string `xml:"MarketingCarrierInfo>MarketingCarrierFlightNumberText"`
	Operating string `xml:"OperatingCarrierInfo>CarrierDesigCode"`
}

// RSJourney is a journey: an ordered list of segment IDs.
type RSJourney struct {
	ID      string   `xml:"PaxJourneyID"`
	SegRefs []string `xml:"PaxSegmentRefID"`
}

// RSPax is a passenger. Personal fields are deliberately not modelled.
type RSPax struct {
	ID  string `xml:"PaxID"`
	PTC string `xml:"PTC"`
}

// RSPriceClass is a fare family a fare component refers to.
type RSPriceClass struct {
	ID   string `xml:"PriceClassID"`
	Name string `xml:"Name"`
}

// RSOffer is one reshop offer.
type RSOffer struct {
	ID      string           `xml:"OfferID"`
	Owner   string           `xml:"OwnerCode"`
	Expires string           `xml:"OfferExpirationDateTime"`
	Total   string           `xml:"TotalPrice>TotalAmount"`
	Classes []RSJourneyClass `xml:"JourneyOverview>JourneyPriceClass"`
	Items   []RSItem         `xml:"AddOfferItem"`
}

// RSJourneyClass pairs a journey with the price class offered on it.
type RSJourneyClass struct {
	PriceClass string `xml:"PriceClassRefID"`
	Journey    string `xml:"PaxJourneyRefID"`
}

// RSItem is an offer item with its price and fare components.
type RSItem struct {
	ID      string   `xml:"OfferItemID"`
	PaxRefs string   `xml:"FareDetail>PassengerRefs"`
	Total   RSMoney  `xml:"FareDetail>Price>TotalAmount>DetailCurrencyPrice>Total"`
	Base    RSMoney  `xml:"FareDetail>Price>BaseAmount"`
	Tax     RSMoney  `xml:"FareDetail>Price>Taxes>Total"`
	Fares   []RSFare `xml:"FareDetail>FareComponent"`
}

// RSMoney is an amount with its currency.
type RSMoney struct {
	Currency string `xml:"Code,attr"`
	Amount   string `xml:",chardata"`
}

// RSFare is one fare component.
type RSFare struct {
	FareBasis  string `xml:"FareBasis>FareBasisCode>Code"`
	RBD        string `xml:"FareBasis>RBD"`
	Cabin      string `xml:"FareBasis>CabinType>CabinTypeCode"`
	PriceClass string `xml:"PriceClassRef"`
	SegRefs    string `xml:"SegmentRefs"`
}
