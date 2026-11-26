package afklm

import (
	"encoding/json"
	"fmt"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// stateVersion is the format version of the state blobs (D44).
const stateVersion = 1

// offerState is what the adapter needs to price or book an offer later: the
// NDC identifiers the engine's canonical offer does not carry.
type offerState struct {
	OfferID    string      `json:"offer_id"`
	Owner      string      `json:"owner"`
	Items      []stateItem `json:"items"`
	Passengers []statePax  `json:"passengers"` // Passengers[i] is NDC passenger PAX{i+1}
}

type stateItem struct {
	ID  string   `json:"id"`
	Pax []string `json:"pax"` // NDC passenger IDs, PAX1, PAX2…
}

type statePax struct {
	Ref string `json:"ref"`
	PTC string `json:"ptc"`
}

// orderState is what Pay and Retrieve need to act on an order later.
type orderState struct {
	OrderID    string          `json:"order_id"`
	Owner      string          `json:"owner"`
	Passengers []orderStatePax `json:"passengers"`
	Items      []string        `json:"items"` // AF-KLM order item IDs, in order
	Total      air.Money       `json:"total"`
}

type orderStatePax struct {
	Ref   string `json:"ref"`
	PTC   string `json:"ptc"`
	PaxID string `json:"pax_id"` // NDC passenger ID
}

func encodeState(v any) []byte {
	b, _ := json.Marshal(v) // plain strings, slices and Money cannot fail
	return adapter.EncodeState(Name, stateVersion, b)
}

// decodeState wraps adapter.ErrStateUnreadable for any blob it cannot read (D44).
func decodeState[T any](blob []byte) (T, error) {
	var s T
	payload, err := adapter.DecodeState(blob, Name, stateVersion)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(payload, &s); err != nil {
		var zero T
		return zero, fmt.Errorf("%w: %v", adapter.ErrStateUnreadable, err)
	}
	return s, nil
}

func encodeOfferState(s offerState) []byte { return encodeState(s) }

func decodeOfferState(blob []byte) (offerState, error) { return decodeState[offerState](blob) }

func encodeOrderState(s orderState) []byte { return encodeState(s) }

func decodeOrderState(blob []byte) (orderState, error) { return decodeState[orderState](blob) }
