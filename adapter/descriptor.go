package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"
)

// SchemaVersion is the only descriptor schema this build reads (D56).
const SchemaVersion = 1

// State is where an order stands for an operation: the `when` vocabulary (D53).
type State string

// The states of D42 item statuses that an operation can be limited to.
const (
	StateShop   State = "shop" // no order yet
	StateHeld   State = "held"
	StateIssued State = "issued"
)

// Operation names a key of the descriptor's operations map.
type Operation string

// The operations of v1. The reserved split, schedule_change and reprice_order
// (D55) are refused.
const (
	OpShop            Operation = "shop"
	OpPrice           Operation = "price"
	OpBook            Operation = "book"
	OpPay             Operation = "pay"
	OpRetrieve        Operation = "retrieve"
	OpSeatMap         Operation = "seat_map"
	OpServices        Operation = "services"
	OpReshop          Operation = "reshop"
	OpPassengerUpdate Operation = "passenger_update"
	OpCancel          Operation = "cancel"
)

// Scope is the part of an operation that limits states and overrides keys per
// state. A state key overrides only the keys it names (D53).
type Scope[T any] struct {
	When   []State `json:"when,omitempty"` // absent: every state
	Held   *T      `json:"held,omitempty"`
	Issued *T      `json:"issued,omitempty"`
}

// None is the settings type of an operation with no settings of its own.
type None struct{}

// Feature flags are *bool: true, false, or nil for unknown (D61).

// ShopSettings is what shop declares (D58, D62).
type ShopSettings struct {
	TripTypes        []string `json:"trip_types,omitempty"`
	MaxSlices        *int     `json:"max_slices,omitempty"`
	MaxPassengers    *int     `json:"max_passengers,omitempty"`
	PassengerTypes   []string `json:"passenger_types,omitempty"`
	CurrencyOverride *bool    `json:"currency_override,omitempty"`
	FareRequest      []string `json:"fare_request,omitempty"`
	Filters          []string `json:"filters,omitempty"` // filters the supplier applies itself
}

// PriceSettings is what price declares.
type PriceSettings struct {
	Guarantee   string `json:"guarantee,omitempty"`
	ByItinerary *bool  `json:"by_itinerary,omitempty"` // D51
}

// PassengerData is what the supplier accepts at Book (D62).
type PassengerData struct {
	NameMaxLength *int     `json:"name_max_length,omitempty"`
	Genders       []string `json:"genders,omitempty"`
	DocumentKinds []string `json:"document_kinds,omitempty"`
	ContactKinds  []string `json:"contact_kinds,omitempty"`
	Loyalty       []string `json:"loyalty,omitempty"`
}

// BookSettings is what book declares (D57, D62).
type BookSettings struct {
	Hold          *bool          `json:"hold,omitempty"`
	Payment       string         `json:"payment,omitempty"` // separate | with-book
	PassengerData *PassengerData `json:"passenger_data,omitempty"`
}

// PaySettings is what pay declares (D62).
type PaySettings struct {
	Methods            []string `json:"methods,omitempty"`
	CardBrands         []string `json:"card_brands,omitempty"`
	CardFieldsRequired []string `json:"card_fields_required,omitempty"`
	Settlement         []string `json:"settlement,omitempty"`
	TicketStock        string   `json:"ticket_stock,omitempty"`
	SameDay            *bool    `json:"same_day,omitempty"`
	Installments       *bool    `json:"installments,omitempty"`
	ThreeDS            string   `json:"three_ds,omitempty"`
}

// ServicesSettings is what services declares, for Services and AddServices alike.
type ServicesSettings struct {
	Kinds       []string `json:"kinds,omitempty"`
	ByPassenger *bool    `json:"by_passenger,omitempty"` // D60
}

// ReshopSettings is what reshop declares.
type ReshopSettings struct {
	AllSegments    *bool    `json:"all_segments,omitempty"`
	ChangeKinds    []string `json:"change_kinds,omitempty"`
	ChangeLocation *bool    `json:"change_location,omitempty"`
	Ancillaries    *bool    `json:"ancillaries,omitempty"`
	ByPassenger    *bool    `json:"by_passenger,omitempty"` // D60
}

// PassengerUpdateSettings is what passenger_update declares.
type PassengerUpdateSettings struct {
	Fields []string `json:"fields,omitempty"`
}

// CancelSettings is what cancel declares.
type CancelSettings struct {
	Modes       []string `json:"modes,omitempty"`
	Quote       *bool    `json:"quote,omitempty"` // D48
	ByPassenger *bool    `json:"by_passenger,omitempty"`
}

// An operation entry is its settings plus its Scope, flattened in YAML. Read
// the settings for a state with Effective.
type (
	ShopOp struct {
		ShopSettings
		Scope[ShopSettings]
	}
	PriceOp struct {
		PriceSettings
		Scope[PriceSettings]
	}
	BookOp struct {
		BookSettings
		Scope[BookSettings]
	}
	PayOp struct {
		PaySettings
		Scope[PaySettings]
	}
	RetrieveOp struct{ Scope[None] }
	SeatMapOp  struct{ Scope[None] }
	ServicesOp struct {
		ServicesSettings
		Scope[ServicesSettings]
	}
	ReshopOp struct {
		ReshopSettings
		Scope[ReshopSettings]
	}
	PassengerUpdateOp struct {
		PassengerUpdateSettings
		Scope[PassengerUpdateSettings]
	}
	CancelOp struct {
		CancelSettings
		Scope[CancelSettings]
	}
)

// Operations is the typed operations map. A nil entry is an operation the
// channel does not offer (D61).
type Operations struct {
	Shop            *ShopOp            `json:"shop,omitempty"`
	Price           *PriceOp           `json:"price,omitempty"`
	Book            *BookOp            `json:"book,omitempty"`
	Pay             *PayOp             `json:"pay,omitempty"`
	Retrieve        *RetrieveOp        `json:"retrieve,omitempty"`
	SeatMap         *SeatMapOp         `json:"seat_map,omitempty"`
	Services        *ServicesOp        `json:"services,omitempty"`
	Reshop          *ReshopOp          `json:"reshop,omitempty"`
	PassengerUpdate *PassengerUpdateOp `json:"passenger_update,omitempty"`
	Cancel          *CancelOp          `json:"cancel,omitempty"`
}

// Conditions lists which fare-condition data the supplier returns (D53).
type Conditions struct {
	Offer []string `json:"offer,omitempty"`
	Order []string `json:"order,omitempty"`
}

// Content declares what fare data the adapter can tell apart (D53, D59, D62).
type Content struct {
	FareFamilies   *bool       `json:"fare_families,omitempty"`
	FareTypes      []string    `json:"fare_types,omitempty"` // published | private | corporate
	NetFares       *bool       `json:"net_fares,omitempty"`
	Commissions    *bool       `json:"commissions,omitempty"`
	Conditions     *Conditions `json:"conditions,omitempty"`
	PenaltyAmounts string      `json:"penalty_amounts,omitempty"` // stated | none
}

// Corporate is present only when the channel takes a corporate code (D37).
type Corporate struct {
	Fields   []string `json:"fields,omitempty"`
	Required []string `json:"required,omitempty"`
}

// Timeouts are the per-kind call timeouts in milliseconds.
type Timeouts struct {
	Read  *int `json:"read,omitempty"`
	Write *int `json:"write,omitempty"`
}

// Limits are the channel's rate and time limits.
type Limits struct {
	MaxTPS      *int      `json:"max_tps,omitempty"`
	Sessions    string    `json:"sessions,omitempty"` // stateless | pooled
	MaxSessions *int      `json:"max_sessions,omitempty"`
	TimeoutMS   *Timeouts `json:"timeout_ms,omitempty"`
}

// Doc mirrors the whole descriptor schema. A Carriers entry is a partial Doc.
type Doc struct {
	Adapter    string          `json:"adapter,omitempty"`
	Schema     int             `json:"schema,omitempty"`
	Operations Operations      `json:"operations"`
	Content    Content         `json:"content"`
	Corporate  *Corporate      `json:"corporate,omitempty"`
	Limits     Limits          `json:"limits"`
	Carriers   map[string]*Doc `json:"carriers,omitempty"`
}

// Descriptor is a validated, immutable capability descriptor: an adapter's
// own, or one merged with a restrict or carrier entry. The zero value is not
// usable; get one from Load.
type Descriptor struct {
	Doc
	tree  map[string]any // source of truth for merging and hashing (D56)
	canon []byte
	hash  string
}

var carrierCode = regexp.MustCompile(`^[A-Z0-9]{2}$`)

// Load parses and validates descriptor YAML. It refuses unknown keys, unknown
// vocabulary values, a schema other than 1 (D56), reserved operations (D55)
// and with-book together with pay (D57).
func Load(raw []byte) (Descriptor, error) {
	tree, err := parseTree(raw)
	if err != nil {
		return Descriptor{}, err
	}
	// A bare `retrieve:` is a null entry: treat it as `{}` (D53).
	if ops, ok := tree["operations"].(map[string]any); ok {
		for k, v := range ops {
			if v == nil {
				ops[k] = map[string]any{}
			}
		}
	}
	return build(tree)
}

func parseTree(raw []byte) (map[string]any, error) {
	var t map[string]any
	if err := yaml.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("adapter: parse descriptor: %w", err)
	}
	// A JSON round trip fixes number types (all float64) and rejects keys
	// that are not strings.
	b, err := json.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("adapter: parse descriptor: %w", err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(b, &out); err != nil || out == nil {
		return nil, fmt.Errorf("adapter: parse descriptor: %v", err)
	}
	return out, nil
}

func build(tree map[string]any) (Descriptor, error) {
	if ops, ok := tree["operations"].(map[string]any); ok {
		for k, v := range ops {
			if slices.Contains([]string{"split", "schedule_change", "reprice_order"}, k) {
				return Descriptor{}, fmt.Errorf("adapter: operations.%s is reserved and cannot be declared (D55)", k)
			}
			if _, ok := v.(map[string]any); !ok {
				return Descriptor{}, fmt.Errorf("adapter: operations.%s must be an object, use {} for a bare entry", k)
			}
		}
	}
	doc, err := decode(tree)
	if err != nil {
		return Descriptor{}, err
	}
	v := &validator{}
	doc.validate(v, false)
	if err := errors.Join(v.errs...); err != nil {
		return Descriptor{}, err
	}
	canon := canonical(tree)
	sum := sha256.Sum256(canon)
	return Descriptor{Doc: *doc, tree: tree, canon: canon, hash: hex.EncodeToString(sum[:])}, nil
}

// decode strictly decodes a tree into Doc. `false` operations are legal only
// in a partial descriptor (D54), so they are stripped from carrier entries
// first and rejected at the top level by build.
func decode(tree map[string]any) (*Doc, error) {
	t := maps.Clone(tree)
	if cs, ok := tree["carriers"].(map[string]any); ok {
		c := map[string]any{}
		for code, e := range cs {
			if m, ok := e.(map[string]any); ok {
				e = stripFalseOps(m)
			}
			c[code] = e
		}
		t["carriers"] = c
	}
	b, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var doc Doc
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("adapter: invalid descriptor: %w", err)
	}
	return &doc, nil
}

func stripFalseOps(m map[string]any) map[string]any {
	out := maps.Clone(m)
	if ops, ok := m["operations"].(map[string]any); ok {
		o := map[string]any{}
		for k, v := range ops {
			if v != false {
				o[k] = v
			}
		}
		out["operations"] = o
	}
	return out
}

// Hash is the lowercase hex SHA-256 of JSON, the descriptor's version (D56).
func (d Descriptor) Hash() string { return d.hash }

// JSON is the canonical JSON of the merged descriptor (sorted keys, no
// whitespace). The engine stores it under Hash (D56). Do not modify it.
func (d Descriptor) JSON() []byte { return d.canon }

func canonical(tree map[string]any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(tree) // a tree of maps, slices and scalars cannot fail
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// Offered reports whether op is declared and offered in state s. A bare entry
// is offered in every state (D53); an operation missing from the descriptor is
// not offered (D61).
func (d Descriptor) Offered(op Operation, s State) bool {
	ops, _ := d.tree["operations"].(map[string]any)
	o, ok := ops[string(op)].(map[string]any)
	if !ok {
		return false
	}
	when, ok := o["when"].([]any)
	return !ok || slices.Contains(when, any(string(s)))
}

// Shop returns the effective shop settings for s (D53), and false when shop is
// not offered in s.
func (d Descriptor) Shop(s State) (ShopSettings, bool) {
	o := d.Operations.Shop
	if o == nil || !d.Offered(OpShop, s) {
		return ShopSettings{}, false
	}
	return Effective(o.ShopSettings, o.Scope, s), true
}

// Book returns the effective book settings for s, and false when book is not
// offered in s.
func (d Descriptor) Book(s State) (BookSettings, bool) {
	o := d.Operations.Book
	if o == nil || !d.Offered(OpBook, s) {
		return BookSettings{}, false
	}
	return Effective(o.BookSettings, o.Scope, s), true
}

// Pay returns the effective pay settings for s, and false when pay is not
// offered in s.
func (d Descriptor) Pay(s State) (PaySettings, bool) {
	o := d.Operations.Pay
	if o == nil || !d.Offered(OpPay, s) {
		return PaySettings{}, false
	}
	return Effective(o.PaySettings, o.Scope, s), true
}

// Effective returns base with the override for state s laid over it. An
// override replaces only the keys it names (D53); a nested object is replaced
// key by key too.
func Effective[T any](base T, sc Scope[T], s State) T {
	var over *T
	switch s {
	case StateHeld:
		over = sc.Held
	case StateIssued:
		over = sc.Issued
	}
	if over != nil {
		overlay(reflect.ValueOf(&base).Elem(), reflect.ValueOf(over).Elem())
	}
	return base
}

func overlay(b, o reflect.Value) {
	for i := range b.NumField() {
		bf, of := b.Field(i), o.Field(i)
		if of.IsZero() {
			continue
		}
		if of.Kind() == reflect.Pointer && of.Elem().Kind() == reflect.Struct && !bf.IsNil() {
			c := reflect.New(bf.Elem().Type()) // copy: never mutate the shared base
			c.Elem().Set(bf.Elem())
			overlay(c.Elem(), of.Elem())
			bf.Set(c)
			continue
		}
		bf.Set(of)
	}
}

func (o *PriceOp) anyByItinerary() bool {
	on := func(p *PriceSettings) bool { return p != nil && p.ByItinerary != nil && *p.ByItinerary }
	return on(&o.PriceSettings) || on(o.Held) || on(o.Issued)
}

// validator collects every problem so one Load reports them all.
type validator struct{ errs []error }

func (v *validator) fail(format string, a ...any) {
	v.errs = append(v.errs, fmt.Errorf("adapter: "+format, a...))
}

func (v *validator) one(path, val string, allowed ...string) {
	if val != "" && !slices.Contains(allowed, val) {
		v.fail("%s: %q is not one of %v", path, val, allowed)
	}
}

func (v *validator) all(path string, vals []string, allowed ...string) {
	for _, s := range vals {
		v.one(path, s, allowed...)
	}
}

// Closed vocabularies (D53, D56, D57, D58, D59, D62).
var (
	states        = []string{"shop", "held", "issued"}
	tripTypes     = []string{"one_way", "return", "multi_city"}
	fareTypes     = []string{"published", "private", "corporate"}
	filters       = []string{"cabin", "carriers", "direct_only", "max_stops", "time_window", "flight_number", "free_baggage", "refundable"}
	guarantees    = []string{"until-deadline", "in-session", "none"}
	payments      = []string{"separate", "with-book"}
	methods       = []string{"cash", "card", "credit", "easy_pay"}
	settlements   = []string{"bsp", "arc", "direct"}
	ticketStocks  = []string{"airline", "neutral"}
	threeDS       = []string{"one_step", "none"}
	serviceKinds  = []string{"checked_bag", "cabin_bag", "seat", "meal", "bundle", "sports_equipment", "pet", "lounge", "priority", "fast_track", "other"}
	changeKinds   = []string{"date", "time_only", "cabin", "itinerary", "partially_flown"}
	passengerFlds = []string{"contacts", "documents", "frequent_flyer", "title", "first_name", "last_name", "gender", "birth_date", "special_services"}
	cancelModes   = []string{"release", "void", "refund"}
	penalties     = []string{"stated", "none"}
	sessions      = []string{"stateless", "pooled"}
)

type checker interface{ check(v *validator, p string) }

func (None) check(*validator, string) {}

func (s ShopSettings) check(v *validator, p string) {
	v.all(p+".trip_types", s.TripTypes, tripTypes...)
	v.all(p+".fare_request", s.FareRequest, fareTypes...)
	v.all(p+".filters", s.Filters, filters...)
}
func (s PriceSettings) check(v *validator, p string) {
	v.one(p+".guarantee", s.Guarantee, guarantees...)
}
func (s BookSettings) check(v *validator, p string) { v.one(p+".payment", s.Payment, payments...) }
func (s PaySettings) check(v *validator, p string) {
	v.all(p+".methods", s.Methods, methods...)
	v.all(p+".settlement", s.Settlement, settlements...)
	v.one(p+".ticket_stock", s.TicketStock, ticketStocks...)
	v.one(p+".three_ds", s.ThreeDS, threeDS...)
}
func (s ServicesSettings) check(v *validator, p string) { v.all(p+".kinds", s.Kinds, serviceKinds...) }
func (s ReshopSettings) check(v *validator, p string) {
	v.all(p+".change_kinds", s.ChangeKinds, changeKinds...)
}
func (s PassengerUpdateSettings) check(v *validator, p string) {
	v.all(p+".fields", s.Fields, passengerFlds...)
}
func (s CancelSettings) check(v *validator, p string) { v.all(p+".modes", s.Modes, cancelModes...) }

func checkOp[T checker](v *validator, p string, base T, sc Scope[T]) {
	base.check(v, p)
	for _, st := range sc.When {
		v.one(p+".when", string(st), states...)
	}
	if sc.Held != nil {
		(*sc.Held).check(v, p+".held")
	}
	if sc.Issued != nil {
		(*sc.Issued).check(v, p+".issued")
	}
}

func (d *Doc) validate(v *validator, partial bool) {
	if !partial {
		if d.Adapter == "" {
			v.fail("adapter is required")
		}
		if d.Schema != SchemaVersion {
			v.fail("schema %d is not supported, want %d", d.Schema, SchemaVersion)
		}
	}
	o := &d.Operations
	if p := "operations.shop"; o.Shop != nil {
		checkOp(v, p, o.Shop.ShopSettings, o.Shop.Scope)
	}
	if p := "operations.price"; o.Price != nil {
		checkOp(v, p, o.Price.PriceSettings, o.Price.Scope)
	}
	if p := "operations.book"; o.Book != nil {
		checkOp(v, p, o.Book.BookSettings, o.Book.Scope)
	}
	if p := "operations.pay"; o.Pay != nil {
		checkOp(v, p, o.Pay.PaySettings, o.Pay.Scope)
	}
	if p := "operations.retrieve"; o.Retrieve != nil {
		checkOp(v, p, None{}, o.Retrieve.Scope)
	}
	if p := "operations.seat_map"; o.SeatMap != nil {
		checkOp(v, p, None{}, o.SeatMap.Scope)
	}
	if p := "operations.services"; o.Services != nil {
		checkOp(v, p, o.Services.ServicesSettings, o.Services.Scope)
	}
	if p := "operations.reshop"; o.Reshop != nil {
		checkOp(v, p, o.Reshop.ReshopSettings, o.Reshop.Scope)
	}
	if p := "operations.passenger_update"; o.PassengerUpdate != nil {
		checkOp(v, p, o.PassengerUpdate.PassengerUpdateSettings, o.PassengerUpdate.Scope)
	}
	if p := "operations.cancel"; o.Cancel != nil {
		checkOp(v, p, o.Cancel.CancelSettings, o.Cancel.Scope)
	}
	v.all("content.fare_types", d.Content.FareTypes, fareTypes...)
	v.one("content.penalty_amounts", d.Content.PenaltyAmounts, penalties...)
	v.one("limits.sessions", d.Limits.Sessions, sessions...)

	if !partial {
		// D57: with-book means one call books and pays, so there is no pay.
		if o.Pay != nil && o.Book != nil && o.Book.Payment == "with-book" {
			v.fail("book.payment with-book cannot be combined with a pay operation (D57)")
		}
		for code, c := range d.Carriers {
			if !carrierCode.MatchString(code) {
				v.fail("carriers.%s: key must be a two-character airline code", code)
			}
			if c == nil {
				v.fail("carriers.%s: entry must be a partial descriptor", code)
				continue
			}
			if len(c.Carriers) > 0 {
				v.fail("carriers.%s: carriers cannot nest", code)
			}
			c.validate(v, true)
		}
	}
}
