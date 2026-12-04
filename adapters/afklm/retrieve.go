package afklm

import (
	"context"
	"strings"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// retrieveRequest is the OrderRetrieve Request element (D69).
type retrieveRequest struct {
	OrderFilterCriteria struct {
		Order struct{ OrderID, OwnerCode string }
	}
}

// Retrieve implements adapter.Booker: one OrderRetrieve call. It rebuilds the
// state when it cannot read it (D44).
func (*Adapter) Retrieve(ctx context.Context, c adapter.Conn, os adapter.OrderState) (adapter.OrderState, error) {
	s, err := parseSettings(c.ID, c.Credentials)
	if err != nil {
		return adapter.OrderState{}, err
	}
	st, err := decodeOrderState(os.State)
	rebuilt := err != nil
	if rebuilt {
		// shortcut: a rebuilt state maps passengers by name and takes the owner from the order ID, upgrade if AF-KLM order IDs change form
		id := os.Order.SupplierRef
		if len(id) < 2 {
			return adapter.OrderState{}, err
		}
		st = orderState{OrderID: id, Owner: id[:2]}
	}
	var rq retrieveRequest
	rq.OrderFilterCriteria.Order.OrderID, rq.OrderFilterCriteria.Order.OwnerCode = st.OrderID, st.Owner
	data, err := call(ctx, c, s, svcOrderRetrieve, []string{st.Owner}, rq)
	if err != nil {
		return adapter.OrderState{}, err
	}
	doc, err := decode(data, orderHandlers)
	if err != nil {
		return adapter.OrderState{}, err
	}
	refs := map[string]string{}
	if rebuilt {
		refs = rebuildRefs(doc.Pax, os.Order.Passengers)
	}
	for _, p := range st.Passengers {
		refs[p.PaxID] = p.Ref
	}
	return mapOrder(doc, refs, false)
}

// rebuildRefs maps each NDC passenger to the stored order's passenger with the
// same last name, first name and type code, ignoring case. Each stored
// passenger is used once. An unmatched passenger is left out, so it keeps its NDC ID.
func rebuildRefs(pax []ndcPax, stored []air.Passenger) map[string]string {
	refs := map[string]string{}
	used := map[int]bool{}
	for _, p := range pax {
		for i, sp := range stored {
			if !used[i] && strings.EqualFold(sp.LastName, p.Last) && strings.EqualFold(sp.FirstName, p.First) && strings.EqualFold(sp.Type, p.PTC) {
				used[i], refs[p.ID] = true, sp.Ref
				break
			}
		}
	}
	return refs
}
