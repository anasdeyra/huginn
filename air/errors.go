package air

import (
	"fmt"
	"strings"
)

// ErrorCode is the stable, machine-readable code of an Error (D20).
type ErrorCode string

// The error codes. HTTP statuses are mapped by the server, not here.
const (
	CodeInvalidRequest       ErrorCode = "invalid_request"
	CodeNotFound             ErrorCode = "not_found"
	CodeOfferExpired         ErrorCode = "offer_expired"
	CodeUnsupported          ErrorCode = "unsupported"
	CodeIdempotencyKeyReused ErrorCode = "idempotency_key_reused"
	CodePriceChanged         ErrorCode = "price_changed"
	CodeOrderBusy            ErrorCode = "order_busy"
	CodeRequestInProgress    ErrorCode = "request_in_progress"
	CodeRateLimited          ErrorCode = "rate_limited"
	CodeSupplierRejected     ErrorCode = "supplier_rejected"
	CodeSupplierUnavailable  ErrorCode = "supplier_unavailable"
	CodeAmbiguousOutcome     ErrorCode = "ambiguous_outcome"
)

// Error is the error every Client method returns for a failure the caller can
// act on. Find it with errors.As.
type Error struct {
	Code   ErrorCode `json:"code"`
	Detail string    `json:"detail,omitempty"`
	// NewTotal is the supplier's amount, set on price_changed (D46).
	NewTotal *Money `json:"new_total,omitempty"`
	// SupplierCode and SupplierText keep the supplier's own words on supplier_rejected.
	SupplierCode string `json:"supplier_code,omitempty"`
	SupplierText string `json:"supplier_text,omitempty"`
}

// Error implements the error interface.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString(string(e.Code))
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	if e.SupplierCode != "" || e.SupplierText != "" {
		fmt.Fprintf(&b, " (supplier %s %s)", e.SupplierCode, e.SupplierText)
	}
	return b.String()
}

// Is makes errors.Is(err, &Error{Code: c}) match any Error with code c.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func invalid(format string, a ...any) error {
	return &Error{Code: CodeInvalidRequest, Detail: fmt.Sprintf(format, a...)}
}

// CheckExpectedTotal is the price guard (D46). It returns nil when expected is
// nil or equal to actual, and otherwise a price_changed Error carrying actual.
// A different currency counts as a change. Adapters call it at the last point
// before money moves, because only they see the supplier's amount.
func CheckExpectedTotal(expected *Money, actual Money) error {
	if expected == nil || *expected == actual {
		return nil
	}
	return &Error{
		Code:     CodePriceChanged,
		Detail:   fmt.Sprintf("expected %s, supplier says %s", expected, actual),
		NewTotal: &actual,
	}
}
