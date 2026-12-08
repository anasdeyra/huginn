// Package afklm is the Air France-KLM NDC adapter: IATA NDC 18.2 over SOAP,
// one POST per operation (M1). It implements search, price, book on hold, pay (agency cash) and retrieve.
package afklm

import (
	_ "embed"

	"github.com/anasdeyra/huginn/adapter"
)

// Name is the adapter's name. It prefixes every state blob (D44) and equals
// the descriptor's adapter key.
const Name = "afklm-ndc"

//go:embed descriptor.yaml
var descriptor []byte

// Adapter is the Air France-KLM NDC adapter. It holds no state: everything a
// call needs comes from its Conn (D25).
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Name implements adapter.Adapter.
func (*Adapter) Name() string { return Name }

// Descriptor implements adapter.Adapter.
func (*Adapter) Descriptor() []byte { return descriptor }

// Redaction implements adapter.Redactor. The transport already masks every
// credential value and the standard headers; these are the NDC fields that
// can carry secrets or personal data, passenger names and birth dates among
// them. Emails and phones are fields too,
// because AF-KLM echoes the agency's contact in another form (an email in
// upper case, a phone without its +), which the credential mask misses.
func (*Adapter) Redaction() adapter.Redaction {
	return adapter.Redaction{
		Fields: []string{"Password", "CardNumber", "SeriesCode", "EnrollmentStatusText", "IdentityDocID", "EmailAddressText", "PhoneNumber", "GivenName", "Surname", "Birthdate"},
	}
}
