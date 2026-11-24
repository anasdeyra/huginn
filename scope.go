package huginn

import "context"

// Scope is what one call may use: an opaque Owner plus the Connections, in the
// order coverage is reported (D24). Huginn knows no tenants or agents. The
// caller resolves them into a Scope.
type Scope struct {
	// Owner keys every stored offer, order and idempotency key (D28).
	Owner       string
	Connections []ConnectionRef
}

// ConnectionRef names one Connection, a point of sale reached through one
// access credential (D25). It carries everything the engine needs, because
// Huginn keeps no connection registry (D67).
type ConnectionRef struct {
	// ID is stable and supplied by the caller. It keys credentials.
	ID string
	// Adapter is the name of an adapter registered with WithAdapter.
	Adapter string
	// LimitKey is shared by Connections behind one access credential. Empty
	// means ID (D26).
	LimitKey string
	// Restrict is optional descriptor YAML that narrows the adapter's
	// descriptor, never widens it (D50, D67).
	Restrict []byte
}

// CredentialProvider supplies a Connection's secrets.
type CredentialProvider interface {
	// Credentials returns the adapter's own fields, such as api_key or
	// office_id, user and password. The engine calls it on a Connection's first
	// use and again after an auth failure (D25).
	Credentials(ctx context.Context, connectionID string) (map[string]string, error)
}

// StaticCredentials is a CredentialProvider backed by a map of Connection ID
// to credential fields.
type StaticCredentials map[string]map[string]string

// Credentials returns a copy of the Connection's fields, or an empty map when
// the Connection is not in s.
func (s StaticCredentials) Credentials(_ context.Context, connectionID string) (map[string]string, error) {
	out := make(map[string]string, len(s[connectionID]))
	for k, v := range s[connectionID] {
		out[k] = v
	}
	return out, nil
}
