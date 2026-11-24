// Package adapter is the adapter SDK: the operation interfaces a supplier
// adapter implements, the capability descriptor it ships with (D50, D53), and
// the helpers every adapter shares.
package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strconv"

	"github.com/anasdeyra/huginn/air"
)

// ErrStateUnreadable means an adapter cannot decode a supplier state blob, for
// example after a format change (D44). The engine rebuilds an order through
// Retrieve and treats an offer as expired.
var ErrStateUnreadable = errors.New("adapter: supplier state unreadable")

// ErrAuth means the supplier refused the Connection's credentials. Supplier
// refusals and price changes are *air.Error values, not sentinels.
var ErrAuth = errors.New("adapter: supplier refused credentials")

// Adapter is the value registered with the engine (D22).
type Adapter interface {
	// Name is the adapter's identity, such as "afklm-ndc". It prefixes every
	// state blob (D44) and must equal the descriptor's adapter key.
	Name() string
	// Descriptor returns the raw descriptor YAML, usually from go:embed.
	Descriptor() []byte
}

// Redactor is optionally implemented by an Adapter so recordings mask its
// supplier-specific secrets.
type Redactor interface {
	Redaction() Redaction
}

// Redaction names what the transport masks in recorded copies, on top of its
// built-in rules.
type Redaction struct {
	Headers []string // HTTP header names
	Fields  []string // XML element local names or JSON keys
}

// Conn is everything an adapter gets about the Connection it serves.
type Conn struct {
	ID          string
	Credentials map[string]string // from CredentialProvider
	HTTP        *http.Client      // pooling, limits, breaker, recording and redaction already applied
	Descriptor  Descriptor        // after the Connection's restrict (D50)
}

// OfferState is a canonical offer plus the adapter's supplier state blob (D29).
type OfferState struct {
	Offer air.Offer
	State []byte
}

// OrderState is a canonical order plus the adapter's supplier state blob (D29).
type OrderState struct {
	Order air.Order
	State []byte
}

// Shopper searches and prices. Required for the shop and price operations.
type Shopper interface {
	Shop(ctx context.Context, c Conn, req air.SearchRequest) iter.Seq2[[]OfferState, error]
	Price(ctx context.Context, c Conn, offer OfferState) (OfferState, error)
}

// ItineraryPricer prices given flights without a search. Required when the
// descriptor declares price.by_itinerary (D51).
type ItineraryPricer interface {
	PriceItinerary(ctx context.Context, c Conn, req air.SharedPriceRequest) (OfferState, error)
}

// Booker creates, pays and retrieves orders. Required for book, pay and retrieve.
type Booker interface {
	Book(ctx context.Context, c Conn, offer OfferState, req air.BookRequest) (OrderState, error)
	Pay(ctx context.Context, c Conn, order OrderState, req air.PayRequest) (OrderState, error)
	// Retrieve rebuilds State when it cannot decode it (D44).
	Retrieve(ctx context.Context, c Conn, order OrderState) (OrderState, error)
}

// Ancillaries serves seat maps and services. Required for seat_map and services.
type Ancillaries interface {
	SeatMap(ctx context.Context, c Conn, offer *OfferState, order *OrderState, req air.SeatMapRequest) (air.SeatMap, error)
	Services(ctx context.Context, c Conn, offer *OfferState, order *OrderState) ([]air.Service, error)
	AddServices(ctx context.Context, c Conn, order OrderState, req air.AddServicesRequest) (OrderState, error)
}

// Exchanger changes an issued or held order. Required for reshop.
type Exchanger interface {
	Reshop(ctx context.Context, c Conn, order OrderState, req air.ReshopRequest) ([]OfferState, error)
	ReshopQuote(ctx context.Context, c Conn, order OrderState, offer OfferState) (OfferState, error)
	ReshopConfirm(ctx context.Context, c Conn, order OrderState, offer OfferState, req air.ReshopConfirmRequest) (OrderState, error)
}

// PassengerUpdater edits passenger data on an order. Required for passenger_update.
type PassengerUpdater interface {
	PassengerUpdate(ctx context.Context, c Conn, order OrderState, req air.PassengerUpdateRequest) (OrderState, error)
}

// Canceller quotes and performs cancellation. Required for cancel.
type Canceller interface {
	QuoteCancel(ctx context.Context, c Conn, order OrderState, req air.CancelRequest) (air.CancelQuote, error)
	Cancel(ctx context.Context, c Conn, order OrderState, req air.CancelRequest) (OrderState, error)
}

// EncodeState prefixes a supplier payload with the adapter name and format
// version (D44). Adapter names never contain a NUL byte.
func EncodeState(adapter string, version int, payload []byte) []byte {
	head := adapter + "\x00" + strconv.Itoa(version) + "\x00"
	return append([]byte(head), payload...)
}

// DecodeState returns the payload of a blob made by EncodeState. Any mismatch
// of adapter name or version, or a malformed blob, returns ErrStateUnreadable
// (D44).
func DecodeState(blob []byte, adapter string, version int) ([]byte, error) {
	name, rest, ok1 := bytes.Cut(blob, []byte{0})
	ver, payload, ok2 := bytes.Cut(rest, []byte{0})
	if !ok1 || !ok2 || string(name) != adapter || string(ver) != strconv.Itoa(version) {
		return nil, fmt.Errorf("%w: want %s v%d", ErrStateUnreadable, adapter, version)
	}
	return payload, nil
}

// Check fails when a's descriptor declares an operation a does not implement,
// or names another adapter. It is the first conformance condition: the adapter
// implements every operation its descriptor claims.
func Check(a Adapter) error {
	d, err := Load(a.Descriptor())
	if err != nil {
		return err
	}
	var errs []error
	if d.Adapter != a.Name() {
		errs = append(errs, fmt.Errorf("adapter %q: descriptor names adapter %q", a.Name(), d.Adapter))
	}
	need := func(op string, ok bool, iface string) {
		if !ok {
			errs = append(errs, fmt.Errorf("adapter %q: descriptor declares %s but adapter does not implement %s", a.Name(), op, iface))
		}
	}
	o := d.Operations
	_, shopper := a.(Shopper)
	_, booker := a.(Booker)
	_, anc := a.(Ancillaries)
	if o.Shop != nil {
		need("shop", shopper, "Shopper")
	}
	if o.Price != nil {
		need("price", shopper, "Shopper")
		_, ok := a.(ItineraryPricer)
		need("price.by_itinerary", ok || !o.Price.anyByItinerary(), "ItineraryPricer")
	}
	if o.Book != nil {
		need("book", booker, "Booker")
	}
	if o.Pay != nil {
		need("pay", booker, "Booker")
	}
	if o.Retrieve != nil {
		need("retrieve", booker, "Booker")
	}
	if o.SeatMap != nil {
		need("seat_map", anc, "Ancillaries")
	}
	if o.Services != nil {
		need("services", anc, "Ancillaries")
	}
	if o.Reshop != nil {
		_, ok := a.(Exchanger)
		need("reshop", ok, "Exchanger")
	}
	if o.PassengerUpdate != nil {
		_, ok := a.(PassengerUpdater)
		need("passenger_update", ok, "PassengerUpdater")
	}
	if o.Cancel != nil {
		_, ok := a.(Canceller)
		need("cancel", ok, "Canceller")
	}
	return errors.Join(errs...)
}
