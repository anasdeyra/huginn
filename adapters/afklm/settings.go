package afklm

import "fmt"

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
			return settings{}, fmt.Errorf("afklm: connection %q: credential field %q is missing", connID, f.key)
		}
	}
	s.aggregatorID, s.aggregatorName = cred["aggregator_id"], cred["aggregator_name"]
	return s, nil
}
