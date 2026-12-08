package afklm

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// agencyContactID is the ContactInfo ID of the agency in OrderCreate.
const agencyContactID = "CTC0"

// createRequest is the OrderCreate Request element (D69). It carries no
// payment: AF-KLM holds every order and issues it in a separate OrderChange.
type createRequest struct {
	CreateOrder struct{ SelectedOffer selectedOffer }
	DataLists   struct {
		ContactInfoList struct{ ContactInfo []contactInfo }
		PaxList         struct{ Pax []createPax }
	}
}

type contactInfo struct {
	ContactInfoID string
	EmailAddress  *struct{ EmailAddressText string } `xml:",omitempty"`
	Phone         *struct{ PhoneNumber string }      `xml:",omitempty"`
}

// agencyContact is the agency's ContactInfo, sent by OrderCreate and the
// issuance OrderChange.
func agencyContact(s settings) contactInfo {
	return contactInfo{
		ContactInfoID: agencyContactID,
		EmailAddress:  &struct{ EmailAddressText string }{s.agencyEmail},
		Phone:         &struct{ PhoneNumber string }{s.agencyPhone},
	}
}

type createPax struct {
	ContactInfoRefID string `xml:",omitempty"`
	Individual       struct {
		Birthdate    string `xml:",omitempty"`
		GivenName    string
		IndividualID string
		Surname      string
		TitleName    string `xml:",omitempty"`
	}
	PaxID string
	PTC   string
}

func invalid(format string, args ...any) error {
	return &air.Error{Code: air.CodeInvalidRequest, Detail: fmt.Sprintf(format, args...)}
}

// newCreateRequest builds the OrderCreate request for the offer in st. The
// passenger refs of req must equal the offer's, as a set.
func newCreateRequest(s settings, st offerState, req air.BookRequest) (createRequest, error) {
	byRef := map[string]air.Passenger{}
	known := map[string]bool{}
	for _, p := range st.Passengers {
		known[p.Ref] = true
	}
	for _, p := range req.Passengers {
		if _, dup := byRef[p.Ref]; dup || !known[p.Ref] {
			return createRequest{}, invalid("passenger ref %q is not one of the offer's passengers, or is repeated", p.Ref)
		}
		byRef[p.Ref] = p
	}
	for _, sp := range st.Passengers {
		if _, ok := byRef[sp.Ref]; !ok {
			return createRequest{}, invalid("passenger ref %q of the offer is missing", sp.Ref)
		}
	}

	var r createRequest
	r.CreateOrder.SelectedOffer = newSelectedOffer(st, "NOT_USED")
	r.DataLists.ContactInfoList.ContactInfo = []contactInfo{agencyContact(s)}

	for i, sp := range st.Passengers {
		p := byRef[sp.Ref]
		var cp createPax
		cp.PaxID, cp.PTC = paxID(i), sp.PTC
		ind := &cp.Individual
		ind.GivenName, ind.Surname, ind.TitleName, ind.IndividualID = p.FirstName, p.LastName, p.Title, "ID"+strconv.Itoa(i+1)
		if !p.BirthDate.IsZero() {
			ind.Birthdate = p.BirthDate.String()
		}
		// Only the first email and the first phone or mobile are sent; other contact kinds are not.
		var c contactInfo
		for _, k := range p.Contacts {
			switch {
			case k.Kind == air.ContactEmail && c.EmailAddress == nil:
				c.EmailAddress = &struct{ EmailAddressText string }{k.Value}
			case (k.Kind == air.ContactPhone || k.Kind == air.ContactMobile) && c.Phone == nil:
				c.Phone = &struct{ PhoneNumber string }{strings.ReplaceAll(k.Value, " ", "")}
			}
		}
		if c.EmailAddress != nil || c.Phone != nil {
			c.ContactInfoID = "CTC" + strconv.Itoa(len(r.DataLists.ContactInfoList.ContactInfo))
			cp.ContactInfoRefID = c.ContactInfoID
			r.DataLists.ContactInfoList.ContactInfo = append(r.DataLists.ContactInfoList.ContactInfo, c)
		}
		r.DataLists.PaxList.Pax = append(r.DataLists.PaxList.Pax, cp)
	}
	return r, nil
}

// Book implements adapter.Booker: one OrderCreate call, on hold.
func (*Adapter) Book(ctx context.Context, c adapter.Conn, offer adapter.OfferState, req air.BookRequest) (adapter.OrderState, error) {
	// shortcut: instant Book is refused, upgrade when M2 settles instant Book on separate channels (decisions.md, Open)
	if !req.Hold {
		return adapter.OrderState{}, &air.Error{Code: air.CodeUnsupported, Detail: "Air France-KLM books on hold only: book with hold, then pay"}
	}
	// shortcut: services at Book are refused rather than dropped, upgrade with the M2 services work
	if len(req.Services) > 0 {
		return adapter.OrderState{}, &air.Error{Code: air.CodeUnsupported, Detail: "services cannot be booked on this connection yet"}
	}
	// req.ExpectedTotal is not checked: a hold moves no money (D46).
	st, err := decodeOfferState(offer.State)
	if err != nil {
		return adapter.OrderState{}, err
	}
	s, err := parseSettings(c.ID, c.Credentials)
	if err != nil {
		return adapter.OrderState{}, err
	}
	rq, err := newCreateRequest(s, st, req)
	if err != nil {
		return adapter.OrderState{}, err
	}
	data, err := call(ctx, c, s, svcOrderCreate, []string{st.Owner}, rq)
	if err != nil {
		return adapter.OrderState{}, err
	}
	doc, err := decode(svcOrderCreate, data, orderHandlers)
	if err != nil {
		return adapter.OrderState{}, err
	}
	refs := map[string]string{}
	for i, p := range st.Passengers {
		refs[paxID(i)] = p.Ref
	}
	return mapOrder(doc, refs, false)
}
