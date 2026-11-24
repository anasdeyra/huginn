// Package air is the canonical air model and the Client contract.
//
// Adapters translate supplier shapes into these types, and nothing outside an
// adapter sees a supplier's shapes. The package follows semantic versioning:
// the commercial product Odin depends on it like any other user. Every value
// has snake_case JSON field names, used both for storage (D66) and over HTTP.
package air
