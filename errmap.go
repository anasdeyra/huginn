package huginn

import (
	"errors"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
	"github.com/anasdeyra/huginn/internal/transport"
)

// callErr maps an error from an adapter call to the error a caller sees. An
// *air.Error passes through. A read that fails any other way is safe to retry
// (supplier_unavailable). A write that fails any other way, a timeout
// included, may have reached the supplier, so it is ambiguous_outcome and is
// never retried (D18, vision principle 6). onOffer says the call used an
// offer's state blob, whose loss means the offer is gone (D44).
func (c *client) callErr(err error, connID string, write, onOffer bool) error {
	var ae *air.Error
	switch {
	case errors.As(err, &ae):
		return err
	case errors.Is(err, transport.ErrRateLimited):
		return &air.Error{Code: air.CodeRateLimited, Detail: err.Error()}
	case errors.Is(err, adapter.ErrAuth):
		c.e.drop(connID)
		return &air.Error{Code: air.CodeSupplierUnavailable, Detail: "the supplier refused the connection's credentials"}
	case onOffer && errors.Is(err, adapter.ErrStateUnreadable):
		return &air.Error{Code: air.CodeOfferExpired, Detail: "the offer's supplier state can no longer be read: search again"}
	case write:
		return &air.Error{Code: air.CodeAmbiguousOutcome, Detail: "the supplier may have acted: " + err.Error()}
	}
	return &air.Error{Code: air.CodeSupplierUnavailable, Detail: err.Error()}
}
