package afklm

import (
	"encoding/json"
	"fmt"

	"github.com/anasdeyra/huginn/adapter"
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

func encodeOfferState(s offerState) []byte {
	b, _ := json.Marshal(s) // plain strings and slices cannot fail
	return adapter.EncodeState(Name, stateVersion, b)
}

// decodeOfferState wraps adapter.ErrStateUnreadable for any blob it cannot read (D44).
func decodeOfferState(blob []byte) (offerState, error) {
	var s offerState
	payload, err := adapter.DecodeState(blob, Name, stateVersion)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(payload, &s); err != nil {
		return offerState{}, fmt.Errorf("%w: %v", adapter.ErrStateUnreadable, err)
	}
	return s, nil
}
