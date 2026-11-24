package air

import "time"

// EventKind names a search event, and the HTTP stream's event (D13).
type EventKind string

// Search event kinds.
const (
	EventOffers           EventKind = "offers"
	EventSharedPrices     EventKind = "shared_prices"
	EventMerge            EventKind = "merge"
	EventConnectionFailed EventKind = "connection_failed"
	EventDone             EventKind = "done"
)

// CoverageSource says where a Connection's answer came from.
type CoverageSource string

// Coverage sources.
const (
	SourceLive   CoverageSource = "live"
	SourceCache  CoverageSource = "cache"
	SourceShared CoverageSource = "shared"
)

// CoverageStatus is how one Connection fared in a search. A Connection's
// problem is reported here and never fails the search.
type CoverageStatus string

// Coverage statuses.
const (
	StatusOK                   CoverageStatus = "ok"
	StatusTimeout              CoverageStatus = "timeout"
	StatusRateLimited          CoverageStatus = "rate_limited"
	StatusBreakerOpen          CoverageStatus = "breaker_open"
	StatusAuthFailed           CoverageStatus = "auth_failed"
	StatusFailed               CoverageStatus = "failed"
	StatusUnsupported          CoverageStatus = "unsupported"
	StatusCorporateUnsupported CoverageStatus = "corporate_unsupported"
	StatusCorporateInvalid     CoverageStatus = "corporate_invalid"
	StatusCorporateRejected    CoverageStatus = "corporate_rejected"
)

// SearchEvent is one item of a search stream. Done is always last, and its
// Coverage has one entry per Connection in the Scope.
type SearchEvent struct {
	Kind         EventKind     `json:"kind"`
	ConnectionID string        `json:"connection_id,omitempty"` // offers, shared_prices, connection_failed
	Offers       []Offer       `json:"offers,omitempty"`
	SharedPrices []SharedPrice `json:"shared_prices,omitempty"` // D30
	Merge        *Merge        `json:"merge,omitempty"`
	Coverage     []Coverage    `json:"coverage,omitempty"` // connection_failed: one entry. done: one per Connection
}

// Merge says several offers sell the same itinerary (D47).
type Merge struct {
	ItineraryKey string   `json:"itinerary_key"`
	OfferIDs     []string `json:"offer_ids"` // every offer, across Connections, that sells it
}

// Coverage reports one Connection's part in a search.
type Coverage struct {
	ConnectionID string         `json:"connection_id"`
	Source       CoverageSource `json:"source"`
	Status       CoverageStatus `json:"status"`
	Offers       int            `json:"offers"`
	// Latency encodes as integer nanoseconds, the encoding/json default.
	Latency time.Duration `json:"latency"`
	// FilteredLocally lists the filters the engine applied because the supplier does not (D58).
	FilteredLocally []string `json:"filtered_locally,omitempty"`
}
