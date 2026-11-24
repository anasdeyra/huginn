package air

import "time"

// OrderStatus is the status of an order. It mirrors the supplier's status, or
// is derived from item statuses when the supplier has none (D42).
type OrderStatus string

// Order statuses.
const (
	OrderOnHold    OrderStatus = "on_hold"
	OrderIssued    OrderStatus = "issued"
	OrderVoided    OrderStatus = "voided"
	OrderRefunded  OrderStatus = "refunded"
	OrderCancelled OrderStatus = "cancelled"
	OrderClosed    OrderStatus = "closed"
	OrderUnknown   OrderStatus = "unknown"
)

// ItemStatus is the status of one order item, mirroring the supplier's (D42).
// A status the adapter cannot map is ItemUnknown, never guessed.
type ItemStatus string

// Item statuses.
const (
	ItemHeld      ItemStatus = "held"
	ItemIssued    ItemStatus = "issued"
	ItemVoided    ItemStatus = "voided"
	ItemRefunded  ItemStatus = "refunded"
	ItemCancelled ItemStatus = "cancelled"
	ItemUnknown   ItemStatus = "unknown"
)

// ItemKind is the kind of an order item (D33).
type ItemKind string

// Item kinds.
const (
	KindFlight  ItemKind = "flight"
	KindService ItemKind = "service"
	KindFee     ItemKind = "fee"
)

// Order is the supplier's confirmed record: an NDC order or a PNR. The
// supplier is the source of truth for every field it returns.
type Order struct {
	ID             string      `json:"id"`
	ConnectionID   string      `json:"connection_id"`
	SupplierRef    string      `json:"supplier_ref,omitempty"`    // PNR locator or NDC order ID
	DescriptorHash string      `json:"descriptor_hash,omitempty"` // D56
	Status         OrderStatus `json:"status"`
	// PaymentTimeLimit is when a hold lapses. Zero when there is none (D43).
	PaymentTimeLimit time.Time   `json:"payment_time_limit,omitzero"`
	Passengers       []Passenger `json:"passengers"`
	Journeys         []Journey   `json:"journeys"`
	Items            []OrderItem `json:"items"`
}

// OrderItem is one priced part of an order, as the supplier records it (D33).
type OrderItem struct {
	ID            string     `json:"id"`
	Kind          ItemKind   `json:"kind"`
	Status        ItemStatus `json:"status"`
	Price         Price      `json:"price"`
	PassengerRefs []string   `json:"passenger_refs,omitempty"`
	SegmentRefs   []string   `json:"segment_refs,omitempty"`
	// Fares are the fare components the item was sold with, copied at Book (D31). Flight items only.
	Fares     []FareComponent  `json:"fares,omitempty"`
	Services  []Service        `json:"services,omitempty"`
	Documents []TravelDocument `json:"documents,omitempty"`
}

// DocumentKind is the kind of a travel document.
type DocumentKind string

// Travel document kinds.
const (
	DocTicket DocumentKind = "ticket"
	DocEMD    DocumentKind = "emd"
)

// CouponStatus is the state of one coupon. Residual value is derived from it, never stored.
type CouponStatus string

// Coupon statuses.
const (
	CouponOpen      CouponStatus = "open"
	CouponUsed      CouponStatus = "used"
	CouponRefunded  CouponStatus = "refunded"
	CouponExchanged CouponStatus = "exchanged"
	CouponVoided    CouponStatus = "voided"
	CouponUnknown   CouponStatus = "unknown"
)

// Coupon is one coupon of a travel document.
type Coupon struct {
	Number     int          `json:"number"`
	SegmentRef string       `json:"segment_ref,omitempty"`
	Status     CouponStatus `json:"status"`
}

// TravelDocument is a ticket or EMD with its coupons.
type TravelDocument struct {
	Number       string       `json:"number"`
	Kind         DocumentKind `json:"kind"`
	PassengerRef string       `json:"passenger_ref,omitempty"`
	Coupons      []Coupon     `json:"coupons,omitempty"`
}

// ContactKind is the kind of a passenger contact.
type ContactKind string

// Contact kinds.
const (
	ContactPhone      ContactKind = "phone"
	ContactEmail      ContactKind = "email"
	ContactMobile     ContactKind = "mobile"
	ContactRepContact ContactKind = "rep_contact"
)

// Contact is one way to reach a passenger.
type Contact struct {
	Kind  ContactKind `json:"kind"`
	Value string      `json:"value"`
}

// IdentityDocumentKind is the kind of an identity document.
type IdentityDocumentKind string

// Identity document kinds.
const (
	IDPassport IdentityDocumentKind = "passport"
	IDVisa     IdentityDocumentKind = "visa"
	IDAddress  IdentityDocumentKind = "address"
)

// IdentityDocument is a document or address supplied for border control.
type IdentityDocument struct {
	Kind           IdentityDocumentKind `json:"kind"`
	Number         string               `json:"number,omitempty"`
	IssuingCountry string               `json:"issuing_country,omitempty"`
	ExpiresOn      Date                 `json:"expires_on,omitzero"`
}

// FrequentFlyer is a loyalty membership.
type FrequentFlyer struct {
	Carrier string `json:"carrier"`
	Number  string `json:"number"`
}

// Passenger is the traveller data for one order. Names are as on the identity document.
type Passenger struct {
	Ref               string             `json:"ref"`  // matches a PassengerSpec ref from the search
	Type              string             `json:"type"` // ADT, CHD, INF or another passenger type code
	Title             string             `json:"title,omitempty"`
	FirstName         string             `json:"first_name"`
	LastName          string             `json:"last_name"`
	Gender            string             `json:"gender,omitempty"`
	BirthDate         Date               `json:"birth_date,omitzero"`
	Contacts          []Contact          `json:"contacts,omitempty"`
	IdentityDocuments []IdentityDocument `json:"identity_documents,omitempty"`
	FrequentFlyers    []FrequentFlyer    `json:"frequent_flyers,omitempty"`
}

// CancelAction is what a cancel would do.
type CancelAction string

// Cancel actions.
const (
	CancelVoid     CancelAction = "void"
	CancelRefund   CancelAction = "refund"
	CancelNoRefund CancelAction = "cancel" // cancel with no refund
)

// CancelQuote is informational (D48). Cancel does not reference it and
// refunds what the supplier decides when it runs.
type CancelQuote struct {
	Action CancelAction `json:"action"`
	Refund *Money       `json:"refund,omitempty"` // nil when nothing is refunded
	// Penalty is in the supplier's currency (D32).
	Penalty   *Money    `json:"penalty,omitempty"`
	Taxes     []TaxLine `json:"taxes,omitempty"` // refundable taxes, by tax code
	ExpiresAt time.Time `json:"expires_at,omitzero"`
}
