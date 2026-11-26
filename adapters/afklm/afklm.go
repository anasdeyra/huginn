// Package afklm is the Air France-KLM NDC adapter: IATA NDC 18.2 over SOAP,
// one POST per operation (M1). It implements search, price, book on hold and retrieve.
package afklm

import (
	"context"
	_ "embed"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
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
// can carry secrets or personal data.
func (*Adapter) Redaction() adapter.Redaction {
	return adapter.Redaction{
		Fields: []string{"Password", "CardNumber", "SeriesCode", "EnrollmentStatusText", "IdentityDocID"},
	}
}

// Pay is a stub: phase 3 implements it. The engine never calls it, because
// the descriptor does not declare pay yet.
func (*Adapter) Pay(context.Context, adapter.Conn, adapter.OrderState, air.PayRequest) (adapter.OrderState, error) {
	return adapter.OrderState{}, &air.Error{Code: air.CodeUnsupported, Detail: "pay is not implemented yet"}
}
