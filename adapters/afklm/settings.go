package afklm

import (
	"fmt"

	"github.com/anasdeyra/huginn/air"
)

// settings are one Connection's parameters, read from Conn.Credentials. The
// non-secret ones ride in the same map because ConnectionRef carries none (D67).
type settings struct {
	endpoint       string // base URL, no trailing slash
	user, password string
	partyID        string
	iataNumber     string
	pseudoCity     string
	agencyName     string
	agencyEmail    string
	agencyPhone    string
	aggregatorID   string // optional: replaces the enabled system in Participant
	aggregatorName string
}

// parseSettings fails with the missing key and the Connection ID, never a value.
// The error is supplier_unavailable, so a write that never reached AF-KLM does
// not read as an ambiguous outcome (D18).
func parseSettings(connID string, cred map[string]string) (settings, error) {
	var s settings
	for _, f := range []struct {
		key string
		dst *string
	}{
		{"endpoint", &s.endpoint}, {"user", &s.user}, {"password", &s.password},
		{"party_id", &s.partyID}, {"iata_number", &s.iataNumber}, {"pseudo_city", &s.pseudoCity},
		{"agency_name", &s.agencyName}, {"agency_email", &s.agencyEmail}, {"agency_phone", &s.agencyPhone},
	} {
		if *f.dst = cred[f.key]; *f.dst == "" {
			return settings{}, &air.Error{Code: air.CodeSupplierUnavailable, Detail: fmt.Sprintf("afklm: connection %q: credential field %q is missing", connID, f.key)}
		}
	}
	s.aggregatorID, s.aggregatorName = cred["aggregator_id"], cred["aggregator_name"]
	return s, nil
}
