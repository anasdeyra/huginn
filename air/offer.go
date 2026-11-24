package air

import "time"

// Cabin is a cabin class.
type Cabin string

// Cabins.
const (
	CabinEconomy        Cabin = "economy"
	CabinPremiumEconomy Cabin = "premium_economy"
	CabinBusiness       Cabin = "business"
	CabinFirst          Cabin = "first"
)

// FareType says how a fare is sold (D36). Unknown means the supplier did not
// say, and is never guessed.
type FareType string

// Fare types.
const (
	FarePublished FareType = "published"
	FarePrivate   FareType = "private"
	FareCorporate FareType = "corporate"
	FareUnknown   FareType = "unknown"
)

// Offer is an immutable, priced proposal from one Connection. A price change
// produces a new offer with a new ID.
type Offer struct {
	ID           string `json:"id"`
	ConnectionID string `json:"connection_id"`
	// DescriptorHash is the hash of the merged descriptor the offer was produced under (D56).
	DescriptorHash string    `json:"descriptor_hash,omitempty"`
	ExpiresAt      time.Time `json:"expires_at,omitzero"`      // zero when the supplier states none
	PriceGuarantee time.Time `json:"price_guarantee,omitzero"` // zero when none
	// Total is the supplier's total for every item, the amount ExpectedTotal is checked against (D46).
	Total    Money       `json:"total"`
	Journeys []Journey   `json:"journeys"`
	Items    []OfferItem `json:"items"`
	Services []Service   `json:"services,omitempty"` // extras sold with the offer
}

// Public reports whether every fare component is published, so the offer may
// feed the shared price tier (D36, D30). It is false for an offer with no fare
// components. It is derived, never stored.
func (o Offer) Public() bool {
	n := 0
	for _, it := range o.Items {
		for _, f := range it.Fares {
			if f.FareType != FarePublished {
				return false
			}
			n++
		}
	}
	return n > 0
}

// OfferItem prices one group of passengers.
type OfferItem struct {
	PassengerRefs []string        `json:"passenger_refs"`
	Price         Price           `json:"price"`
	Fares         []FareComponent `json:"fares"`
}

// Journey is one direction of travel: the segments between a slice's origin and destination.
type Journey struct {
	Segments []Segment `json:"segments"`
}

// Flight is a marketing flight: an airline code and flight number.
type Flight struct {
	Carrier string `json:"carrier"`
	Number  string `json:"number"`
}

// Operator is the operating carrier of a segment. Carrier and Number may be
// empty, because a supplier may state only a name such as "KLM Cityhopper".
type Operator struct {
	Carrier string `json:"carrier,omitempty"`
	Number  string `json:"number,omitempty"`
	Name    string `json:"name,omitempty"`
}

// Segment is one flight leg as sold. Times carry the airport's local offset.
type Segment struct {
	Ref       string `json:"ref"`
	Marketing Flight `json:"marketing"`
	// Operating is nil when the supplier did not say. Adapters never copy Marketing into it.
	Operating   *Operator `json:"operating,omitempty"`
	Origin      string    `json:"origin"`
	Destination string    `json:"destination"`
	DepartureAt time.Time `json:"departure_at"`
	ArrivalAt   time.Time `json:"arrival_at"`
}

// FareComponent is the fare one passenger type pays on one or more segments.
// Booking class and cabin live here, not on Segment, because they differ per
// passenger type.
type FareComponent struct {
	SegmentRefs    []string `json:"segment_refs"`
	FareBasis      string   `json:"fare_basis,omitempty"`
	BookingClass   string   `json:"booking_class,omitempty"`
	Cabin          Cabin    `json:"cabin,omitempty"`
	FareFamily     string   `json:"fare_family,omitempty"`      // the airline's code, such as LIGHT
	FareFamilyName string   `json:"fare_family_name,omitempty"` // its commercial name, such as Light
	FareType       FareType `json:"fare_type"`
	// CorporateCode is the code that unlocked a corporate fare (D36).
	CorporateCode *CorporateCode `json:"corporate_code,omitempty"`
	// Net is true only when the supplier says the amount is net (D38).
	Net        bool        `json:"net,omitempty"`
	Conditions Conditions  `json:"conditions,omitzero"`
	Inclusions []Inclusion `json:"inclusions,omitempty"`
	// FromBooking names the fields filled from the copy made at Book (D31).
	// Empty means every field came from the supplier.
	FromBooking []string `json:"from_booking,omitempty"`
}

// PenaltyStatus says whether a change, cancellation or no-show is permitted.
// Unknown is never reported as allowed or not allowed.
type PenaltyStatus string

// Penalty statuses.
const (
	PenaltyAllowed    PenaltyStatus = "allowed"
	PenaltyNotAllowed PenaltyStatus = "not_allowed"
	PenaltyUnknown    PenaltyStatus = "unknown"
)

// PenaltyTiming says when a penalty applies.
type PenaltyTiming string

// Penalty timings.
const (
	BeforeDeparture PenaltyTiming = "before_departure"
	AfterDeparture  PenaltyTiming = "after_departure"
	AnyTime         PenaltyTiming = "any_time"
)

// Penalty is one stated condition. A supplier that states one penalty per
// timing gives one Penalty each.
type Penalty struct {
	Status PenaltyStatus `json:"status"`
	// Fee is in the supplier's currency, which may differ from the selling currency (D32).
	// Nil when the supplier states none, which is not the same as free.
	Fee     *Money        `json:"fee,omitempty"`
	Applies PenaltyTiming `json:"applies,omitempty"` // empty when the supplier does not say
}

// RuleText is the supplier's rule text, kept verbatim under its category.
// Huginn never parses it into the structured fields.
type RuleText struct {
	Category string `json:"category"`
	Text     string `json:"text"`
}

// Conditions is what a fare allows.
type Conditions struct {
	Change []Penalty  `json:"change,omitempty"`
	Cancel []Penalty  `json:"cancel,omitempty"`
	NoShow []Penalty  `json:"no_show,omitempty"`
	Rules  []RuleText `json:"rules,omitempty"`
}

// ServiceKind is the closed vocabulary of service types.
type ServiceKind string

// Service kinds. A service with no canonical kind is ServiceOther and keeps its supplier name.
const (
	ServiceCheckedBag      ServiceKind = "checked_bag"
	ServiceCabinBag        ServiceKind = "cabin_bag"
	ServiceSeat            ServiceKind = "seat"
	ServiceMeal            ServiceKind = "meal"
	ServiceBundle          ServiceKind = "bundle"
	ServiceSportsEquipment ServiceKind = "sports_equipment"
	ServicePet             ServiceKind = "pet"
	ServiceLounge          ServiceKind = "lounge"
	ServicePriority        ServiceKind = "priority"
	ServiceFastTrack       ServiceKind = "fast_track"
	ServiceOther           ServiceKind = "other"
)

// Allowance is a quantity, such as 2 bags of 23 kg. Pieces and Kilograms are
// each nil when the supplier states no value (D53).
type Allowance struct {
	Pieces    *int   `json:"pieces,omitempty"`
	Kilograms *int   `json:"kilograms,omitempty"`
	Text      string `json:"text,omitempty"` // the supplier's own wording
}

// Inclusion is an extra that comes free with a fare component or a bundle. It
// has no price and no status, and goes with whatever grants it (D34).
type Inclusion struct {
	Kind          ServiceKind `json:"kind"`
	Name          string      `json:"name,omitempty"` // the supplier's name, kept for ServiceOther
	Allowance     *Allowance  `json:"allowance,omitempty"`
	SegmentRefs   []string    `json:"segment_refs,omitempty"`
	PassengerRefs []string    `json:"passenger_refs,omitempty"`
}

// Service is a seat, bag, meal or bundle sold for a price. It is priced the
// same way before and after booking.
type Service struct {
	ID   string      `json:"id"`
	Kind ServiceKind `json:"kind"`
	// Name is the supplier's name. It is the only description of a ServiceOther.
	Name          string      `json:"name,omitempty"`
	Price         Price       `json:"price"`
	SegmentRefs   []string    `json:"segment_refs,omitempty"`
	PassengerRefs []string    `json:"passenger_refs,omitempty"`
	Inclusions    []Inclusion `json:"inclusions,omitempty"` // what a bundle contains
}

// SharedPrice is a display-only public price from a search on another
// Connection. It has no offer ID and cannot be booked (D30).
type SharedPrice struct {
	ItineraryKey   string   `json:"itinerary_key"`
	ConnectionID   string   `json:"connection_id"` // the caller's Connection that would price it
	Total          Money    `json:"total"`
	FareFamily     string   `json:"fare_family,omitempty"`
	BookingClasses []string `json:"booking_classes,omitempty"` // per segment, when the source states them
	// Age is how old the source search is. It encodes as integer nanoseconds.
	Age time.Duration `json:"age"`
}

// SeatMap is the seats of an offer or order, by segment.
type SeatMap struct {
	Segments []SegmentSeatMap `json:"segments"`
}

// SegmentSeatMap is the seat map of one segment.
type SegmentSeatMap struct {
	SegmentRef string    `json:"segment_ref"`
	Rows       []SeatRow `json:"rows"`
}

// SeatRow is one row of seats.
type SeatRow struct {
	Number int    `json:"number"`
	Seats  []Seat `json:"seats"`
}

// Seat is one seat.
type Seat struct {
	Column          string   `json:"column"` // A, B, C…
	Available       bool     `json:"available"`
	Characteristics []string `json:"characteristics,omitempty"` // window, aisle, exit, extra_legroom, bassinet…
	ServiceID       string   `json:"service_id,omitempty"`      // the seat Service that sells it; empty when free or not for sale
}
