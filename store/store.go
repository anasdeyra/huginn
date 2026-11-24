// Package store is the Storage hook: the state the engine keeps for offers,
// orders, descriptors, write leases and idempotency keys (D45). It imports
// nothing from Huginn. Bodies are opaque bytes the engine encodes (D66).
package store

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNotFound means the record is missing or belongs to another Owner (D28).
	ErrNotFound = errors.New("store: not found")
	// ErrExpired means the offer's ExpiresAt has passed.
	ErrExpired = errors.New("store: expired")
	// ErrBusy means another live write lease holds the record (D41).
	ErrBusy = errors.New("store: busy")
	// ErrInProgress means the first call for an idempotency key has not finished (D40).
	ErrInProgress = errors.New("store: request in progress")
	// ErrKeyReused means an idempotency key was reused with a different request (D40).
	ErrKeyReused = errors.New("store: idempotency key reused")
)

// Storage keeps offers, orders, descriptors, leases and idempotency keys.
// Every record is keyed by Owner plus ID, and a lookup with another Owner
// returns ErrNotFound (D28). Implementations must be safe for concurrent use.
type Storage interface {
	// PutOffers writes one supplier response's offers in one transaction.
	// Offers are immutable: writing an existing Owner and ID is an error and
	// writes nothing. Implementations delete offers expired for over an hour
	// on this call (D43).
	PutOffers(ctx context.Context, recs []OfferRecord) error
	// GetOffer returns ErrNotFound if the record is missing or another
	// Owner's, and ErrExpired once ExpiresAt has passed.
	GetOffer(ctx context.Context, owner, id string) (OfferRecord, error)

	// PutOrder creates or overwrites an order, with no version check (D41).
	PutOrder(ctx context.Context, rec OrderRecord) error
	// GetOrder returns ErrNotFound if missing or another Owner's.
	GetOrder(ctx context.Context, owner, id string) (OrderRecord, error)

	// PutDescriptor stores a merged descriptor under its hash (D56).
	// Writing an existing hash is a no-op.
	PutDescriptor(ctx context.Context, hash string, body []byte) error

	// Lease takes an exclusive write lease on Owner plus ID until `until`
	// (D41). While another live lease exists it returns ErrBusy at once and
	// never waits. An expired lease can be taken over, and the previous
	// holder's release then does nothing.
	Lease(ctx context.Context, owner, id string, until time.Time) (release func(context.Context) error, err error)

	// BeginIdempotent starts or replays a call for key (D40). A new key, or one
	// past its ttl, is recorded as in progress and returns (nil, nil): run the
	// call. The same reqHash with a finished result returns that result. The
	// same reqHash still running returns ErrInProgress. A different reqHash
	// returns ErrKeyReused. Keys past their ttl are deleted on this call (D43).
	BeginIdempotent(ctx context.Context, owner, key string, reqHash []byte, ttl time.Duration) (stored []byte, err error)
	// FinishIdempotent stores the first call's result. It returns ErrNotFound
	// if the key was never begun or has been purged.
	FinishIdempotent(ctx context.Context, owner, key string, result []byte) error
	// AbortIdempotent deletes a key that is still in progress, so a call that
	// never reached the supplier can be retried with the same key (D40). A
	// finished or missing key is left alone and gives no error.
	AbortIdempotent(ctx context.Context, owner, key string) error
}

// OfferRecord is a stored offer.
type OfferRecord struct {
	Owner, ID, ConnectionID string
	ExpiresAt               time.Time
	Body                    []byte // canonical air.Offer, encoded by the engine
	SupplierState           []byte // adapter-only blob (D29, D44)
}

// OrderRecord is a stored order.
type OrderRecord struct {
	Owner, ID, ConnectionID string
	SupplierRef             string // PNR locator or NDC order ID, kept outside the blob (D44)
	Status                  string // copy of the order status, for indexing only
	Body                    []byte
	SupplierState           []byte
}
