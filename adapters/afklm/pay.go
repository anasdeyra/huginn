package afklm

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// payRequest is the OrderChange Request element that issues a held order (D69).
type payRequest struct {
	DataLists struct {
		ContactInfoList struct{ ContactInfo []contactInfo }
	}
	Order       struct{ OrderID, OwnerCode string }
	PaymentInfo struct {
		Amount           string
		ContactInfoRefID string
		OrderItemRefID   []string
		PaymentInfoID    string
		PaymentMethod    struct{ Cash struct{} }
		TypeCode         string
	}
}

// newPayRequest builds the agency cash issuance request for the order in st.
// The Amount is the stored order total without its currency.
func newPayRequest(s settings, st orderState) payRequest {
	var r payRequest
	r.DataLists.ContactInfoList.ContactInfo = []contactInfo{agencyContact(s)}
	r.Order.OrderID, r.Order.OwnerCode = st.OrderID, st.Owner
	p := &r.PaymentInfo
	p.Amount = strings.TrimSuffix(st.Total.String(), " "+st.Total.Currency)
	p.ContactInfoRefID, p.OrderItemRefID, p.PaymentInfoID, p.TypeCode = agencyContactID, st.Items, "PMT1", "NAV"
	return r
}

// Pay implements adapter.Booker: one OrderChange call that issues the order
// with an agency cash payment (D39). It is the only call that moves money, so
// every check that needs no request runs first.
func (a *Adapter) Pay(ctx context.Context, c adapter.Conn, order adapter.OrderState, req air.PayRequest) (adapter.OrderState, error) {
	if req.Payment.Kind != air.PaymentCash {
		return adapter.OrderState{}, &air.Error{Code: air.CodeUnsupported, Detail: "Air France-KLM takes agency cash only"}
	}
	s, err := parseSettings(c.ID, c.Credentials)
	if err != nil {
		return adapter.OrderState{}, err
	}
	st, err := decodeOrderState(order.State)
	if err != nil {
		// Nothing is paid yet, so a failed retrieve is not an ambiguous outcome (D44).
		fresh, rerr := a.Retrieve(ctx, c, order)
		if rerr == nil {
			st, rerr = decodeOrderState(fresh.State)
		}
		if rerr != nil {
			var ae *air.Error
			if errors.As(rerr, &ae) {
				return adapter.OrderState{}, rerr
			}
			return adapter.OrderState{}, &air.Error{Code: air.CodeSupplierUnavailable, Detail: "the order could not be retrieved before paying: " + rerr.Error()}
		}
		// The stored status may be stale: never send a payment for an order AF-KLM no longer holds.
		if got := fresh.Order.Status; got != air.OrderOnHold && got != air.OrderUnknown {
			return adapter.OrderState{}, &air.Error{Code: air.CodeUnsupported, Detail: "Air France-KLM reports the order as " + string(got) + ": it cannot be paid"}
		}
	}
	// shortcut: the guard uses the total stored at Book or the last Retrieve, upgrade to a retrieve before pay if AF-KLM reprices held orders
	if err := air.CheckExpectedTotal(req.ExpectedTotal, st.Total); err != nil {
		return adapter.OrderState{}, err
	}

	data, err := call(ctx, c, s, svcOrderChange, []string{st.Owner}, newPayRequest(s, st))
	if err != nil {
		return adapter.OrderState{}, err
	}
	doc, err := decode(svcOrderChange, data, orderHandlers)
	if err != nil {
		return adapter.OrderState{}, err
	}
	// AF-KLM states a payment status per order, item and ticket. PENDING means
	// started or unknown, and FAILED beside SUCCESSFUL means part was taken: both
	// are ambiguous, so the engine retrieves the order (D18). Only a payment that
	// failed everywhere is a refusal a caller may retry.
	failed := slices.Contains(doc.Payments, "FAILED")
	if slices.Contains(doc.Payments, "PENDING") || failed && slices.Contains(doc.Payments, "SUCCESSFUL") {
		return adapter.OrderState{}, ambiguousPay()
	}
	if failed {
		return adapter.OrderState{}, &air.Error{Code: air.CodeSupplierRejected, Detail: "Air France-KLM refused the payment"}
	}
	refs := map[string]string{}
	for _, p := range st.Passengers {
		refs[p.PaxID] = p.Ref
	}
	// A mapping failure stays a plain error: the payment may have been taken (D18).
	out, err := mapOrder(doc, refs, true)
	if err != nil {
		return adapter.OrderState{}, err
	}
	switch out.Order.Status {
	case air.OrderOnHold: // no refusal, yet nothing issued: never report it paid
		return adapter.OrderState{}, ambiguousPay()
	case air.OrderUnknown: // SB: payment taken, issuance failed (D42)
		slog.Warn("afklm: order needs Air France-KLM support", "connection", c.ID, "order", out.Order.SupplierRef)
	}
	return out, nil
}

// ambiguousPay is Pay's answer when AF-KLM answered but the payment's fate is unclear.
func ambiguousPay() error {
	return &air.Error{Code: air.CodeAmbiguousOutcome, Detail: "Air France-KLM has not confirmed the payment: retrieve the order before paying again"}
}
