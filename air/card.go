package air

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// Card holds opaque payment card fields: real values, or vault tokens when a
// proxy swaps them on the way out. Every way of printing or encoding a Card
// redacts every value, so no log line, stored JSON or idempotency hash carries
// card data. JSON decoding is normal.
type Card struct {
	Number        string `json:"number,omitempty"`
	Expiry        string `json:"expiry,omitempty"`
	CVV           string `json:"cvv,omitempty"`
	Brand         string `json:"brand,omitempty"`
	HolderName    string `json:"holder_name,omitempty"`
	HolderAddress string `json:"holder_address,omitempty"`
	HolderEmail   string `json:"holder_email,omitempty"`
}

const redacted = "[REDACTED]"

// String implements fmt.Stringer and prints no card value.
func (Card) String() string { return "air.Card{" + redacted + "}" }

// GoString implements fmt.GoStringer for %#v and prints no card value.
func (Card) GoString() string { return "air.Card{" + redacted + "}" }

// Format makes every fmt verb print the redacted form.
func (c Card) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(c.String())) }

// LogValue implements slog.LogValuer and logs no card value.
func (Card) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalJSON encodes each field that is set as "[REDACTED]".
func (c Card) MarshalJSON() ([]byte, error) {
	r := func(s string) string {
		if s == "" {
			return ""
		}
		return redacted
	}
	type plain Card // no methods, so no recursion
	return json.Marshal(plain{r(c.Number), r(c.Expiry), r(c.CVV), r(c.Brand), r(c.HolderName), r(c.HolderAddress), r(c.HolderEmail)})
}
