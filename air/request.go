package air

// SearchRequest asks for offers. The deadline is the context's.
type SearchRequest struct {
	Slices            []Slice         `json:"slices"` // one per direction: 1 one-way, 2 return, more multi-city
	Passengers        []PassengerSpec `json:"passengers"`
	Cabin             Cabin           `json:"cabin,omitempty"`               // optional preference
	Carriers          []string        `json:"carriers,omitempty"`            // optional: only these marketing carriers (D58)
	DirectOnly        bool            `json:"direct_only,omitempty"`         // optional: no connections (D58)
	AllowSharedPrices bool            `json:"allow_shared_prices,omitempty"` // D30
	CorporateCodes    []CorporateCode `json:"corporate_codes,omitempty"`     // D37
}

// Slice is one direction of a search.
type Slice struct {
	Origin      string `json:"origin"`      // IATA airport or city code
	Destination string `json:"destination"` // IATA airport or city code
	Date        Date   `json:"date"`        // local calendar date at the origin
}

// PassengerSpec describes a traveller in a search.
type PassengerSpec struct {
	Ref  string `json:"ref,omitempty"` // chosen by the caller, reused by Book
	Type string `json:"type"`          // ADT, CHD, INF or another passenger type code
	// Age is required for CHD and INF. It is a pointer because an infant's age is 0.
	Age *int `json:"age,omitempty"`
}

// CorporateCode identifies a company's deal on one Connection (D37).
type CorporateCode struct {
	ConnectionID string            `json:"connection"`
	Carrier      string            `json:"carrier,omitempty"` // aggregator channels only
	Fields       map[string]string `json:"fields,omitempty"`  // keys from the descriptor's corporate.fields
}

// PriceRequest reprices an offer or buys a shared price. Exactly one field is set.
type PriceRequest struct {
	OfferID string              `json:"offer_id,omitempty"`
	Shared  *SharedPriceRequest `json:"shared,omitempty"` // D51
}

// SharedPriceRequest turns a shared price into an offer on the caller's own Connection (D51).
type SharedPriceRequest struct {
	ItineraryKey   string          `json:"itinerary_key"`
	ConnectionID   string          `json:"connection"` // the caller's own Connection
	Passengers     []PassengerSpec `json:"passengers"`
	FareFamily     string          `json:"fare_family,omitempty"`
	BookingClasses []string        `json:"booking_classes,omitempty"` // per segment, when the shared price states them
}

// BookRequest books an offer, instantly or on hold.
type BookRequest struct {
	OfferID        string             `json:"offer_id"`
	Passengers     []Passenger        `json:"passengers"` // Refs match the search's PassengerSpecs
	Services       []ServiceSelection `json:"services,omitempty"`
	Hold           bool               `json:"hold,omitempty"`            // book now, Pay before the time limit
	Payment        *Payment           `json:"payment,omitempty"`         // required unless Hold
	ExpectedTotal  *Money             `json:"expected_total,omitempty"`  // price guard (D46)
	IdempotencyKey string             `json:"idempotency_key,omitempty"` // D40
}

// PayRequest pays and issues a held order.
type PayRequest struct {
	OrderID        string  `json:"order_id"`
	Payment        Payment `json:"payment"`
	ExpectedTotal  *Money  `json:"expected_total,omitempty"`  // D46
	IdempotencyKey string  `json:"idempotency_key,omitempty"` // D40
}

// PaymentKind is how a payment is made.
type PaymentKind string

// Payment kinds, the same vocabulary as the descriptor's pay.methods (D62).
const (
	PaymentCash    PaymentKind = "cash"     // agency settlement, such as BSP
	PaymentCard    PaymentKind = "card"     // card fields, or vault tokens through a proxy
	PaymentCredit  PaymentKind = "credit"   // retained airline credit
	PaymentEasyPay PaymentKind = "easy_pay" // IATA Easy Pay
)

// Payment says how to pay.
type Payment struct {
	Kind PaymentKind `json:"kind"`
	Card *Card       `json:"card,omitempty"` // opaque fields: vault tokens with a proxy, never logged or stored
}

// ServiceSelection picks a service for a passenger.
type ServiceSelection struct {
	ServiceID    string   `json:"service_id"`
	PassengerRef string   `json:"passenger_ref"`
	SegmentRefs  []string `json:"segment_refs,omitempty"`
	Seat         string   `json:"seat,omitempty"` // seat number, for seat services
}

// SeatMapRequest asks for a seat map. Exactly one of OfferID and OrderID is set.
type SeatMapRequest struct {
	OfferID     string   `json:"offer_id,omitempty"`
	OrderID     string   `json:"order_id,omitempty"`
	SegmentRefs []string `json:"segment_refs,omitempty"` // empty: every segment
}

// ServicesRequest lists services. Exactly one of OfferID and OrderID is set.
type ServicesRequest struct {
	OfferID string `json:"offer_id,omitempty"`
	OrderID string `json:"order_id,omitempty"`
}

// AddServicesRequest buys services on an order.
type AddServicesRequest struct {
	OrderID        string             `json:"order_id"`
	Services       []ServiceSelection `json:"services"`
	Payment        *Payment           `json:"payment,omitempty"` // nil on a held order: paid with the order
	ExpectedTotal  *Money             `json:"expected_total,omitempty"`
	IdempotencyKey string             `json:"idempotency_key,omitempty"`
}

// ItemSelection names what to act on (D35): whole items, or some passengers of them.
type ItemSelection struct {
	ItemIDs       []string `json:"item_ids,omitempty"`
	PassengerRefs []string `json:"passenger_refs,omitempty"` // empty: every passenger of the items
}

// CancelRequest cancels, voids or refunds an order or some of its items.
type CancelRequest struct {
	OrderID        string        `json:"order_id"`
	Items          ItemSelection `json:"items,omitzero"`            // empty: the whole order
	IdempotencyKey string        `json:"idempotency_key,omitempty"` // ignored by QuoteCancel
}

// ReshopRequest asks for exchange alternatives.
type ReshopRequest struct {
	OrderID string        `json:"order_id"`
	Items   ItemSelection `json:"items,omitzero"`
	Slices  []Slice       `json:"slices"` // the new journeys
}

// ReshopQuoteRequest prices one exchange alternative.
type ReshopQuoteRequest struct {
	OrderID string `json:"order_id"`
	OfferID string `json:"offer_id"`
}

// ReshopConfirmRequest commits an exchange.
type ReshopConfirmRequest struct {
	OrderID        string   `json:"order_id"`
	OfferID        string   `json:"offer_id"`
	Payment        *Payment `json:"payment,omitempty"`        // nil when nothing is due
	ExpectedTotal  *Money   `json:"expected_total,omitempty"` // amount due: fare difference plus penalty
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
}

// PassengerUpdateRequest changes passenger data on an order.
type PassengerUpdateRequest struct {
	OrderID        string      `json:"order_id"`
	Passengers     []Passenger `json:"passengers"` // by Ref; only contacts and documents the descriptor allows
	IdempotencyKey string      `json:"idempotency_key,omitempty"`
}

// OrderRef names an order.
type OrderRef struct {
	OrderID string `json:"order_id"`
}

// Validate checks the request is well formed. It returns an invalid_request Error.
func (r SearchRequest) Validate() error {
	if len(r.Slices) == 0 {
		return invalid("no slices")
	}
	for i, s := range r.Slices {
		switch {
		case s.Origin == "" || s.Destination == "":
			return invalid("slice %d: origin and destination are required", i)
		case !s.Date.IsValid():
			return invalid("slice %d: invalid date", i)
		}
	}
	if len(r.Passengers) == 0 {
		return invalid("no passengers")
	}
	seen := map[string]bool{}
	for i, p := range r.Passengers {
		if p.Type == "" {
			return invalid("passenger %d: type is required", i)
		}
		if p.Age != nil && (*p.Age < 0 || *p.Age > 120) {
			return invalid("passenger %d: age %d out of range", i, *p.Age)
		}
		if (p.Type == "CHD" || p.Type == "INF") && p.Age == nil {
			return invalid("passenger %d: age is required for %s", i, p.Type)
		}
		if p.Ref != "" {
			if seen[p.Ref] {
				return invalid("duplicate passenger ref %q", p.Ref)
			}
			seen[p.Ref] = true
		}
	}
	switch r.Cabin {
	case "", CabinEconomy, CabinPremiumEconomy, CabinBusiness, CabinFirst:
	default:
		return invalid("unknown cabin %q", r.Cabin)
	}
	return nil
}

// Validate checks the request is well formed. It returns an invalid_request Error.
func (r BookRequest) Validate() error {
	if r.OfferID == "" {
		return invalid("offer_id is required")
	}
	if len(r.Passengers) == 0 {
		return invalid("no passengers")
	}
	refs := map[string]bool{}
	for i, p := range r.Passengers {
		switch {
		case p.Ref == "":
			return invalid("passenger %d: ref is required", i)
		case refs[p.Ref]:
			return invalid("duplicate passenger ref %q", p.Ref)
		case p.Type == "":
			return invalid("passenger %q: type is required", p.Ref)
		case p.FirstName == "" || p.LastName == "":
			return invalid("passenger %q: first and last name are required", p.Ref)
		}
		refs[p.Ref] = true
	}
	for i, s := range r.Services {
		if s.ServiceID == "" || !refs[s.PassengerRef] {
			return invalid("service %d: service_id and a passenger ref of this booking are required", i)
		}
	}
	if r.Payment == nil && !r.Hold {
		return invalid("payment is required unless hold is set")
	}
	if r.Payment != nil {
		if err := r.Payment.validate(); err != nil {
			return err
		}
	}
	return validateMoney(r.ExpectedTotal)
}

// Validate checks the request is well formed. It returns an invalid_request Error.
func (r PayRequest) Validate() error {
	if r.OrderID == "" {
		return invalid("order_id is required")
	}
	if err := r.Payment.validate(); err != nil {
		return err
	}
	return validateMoney(r.ExpectedTotal)
}

func (p Payment) validate() error {
	switch p.Kind {
	case PaymentCash, PaymentCredit, PaymentEasyPay:
	case PaymentCard:
		if p.Card == nil || p.Card.Number == "" || p.Card.Expiry == "" {
			return invalid("card payment needs a card number and expiry")
		}
	default:
		return invalid("unknown payment kind %q", p.Kind)
	}
	return nil
}

func validateMoney(m *Money) error {
	if m == nil {
		return nil
	}
	if _, ok := CurrencyDecimals(m.Currency); !ok {
		return invalid("expected_total: unknown currency %q", m.Currency)
	}
	return nil
}
