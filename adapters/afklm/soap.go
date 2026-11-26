package afklm

import (
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"time"
)

// service describes one AF-KLM web service: where it lives and what its body is.
type service struct {
	path   string // appended to the endpoint
	action string // the SOAPAction, sent in double quotes
	body   string // the request element; its namespace is ndcNS + body
}

const ndcNS = "http://www.iata.org/IATA/2015/00/2018.2/"

// namespace is the body element's namespace.
func (s service) namespace() string { return ndcNS + s.body }

// shortcut: paths unverified against the live sandbox, confirmed in M1 phase 4
var (
	svcAirShopping   = service{"/W001448/V02", "http://www.af-klm.com/services/passenger/ProvideAirShopping/airShopping", "IATA_AirShoppingRQ"}
	svcOfferPrice    = service{"/W002083/V01", "http://www.af-klm.com/services/passenger/OfferPrice/offerPrice", "IATA_OfferPriceRQ"}
	svcOrderCreate   = service{"/W001451/V02", "http://www.af-klm.com/services/passenger/ProvideOrderCreate/provideOrderCreate", "IATA_OrderCreateRQ"}
	svcOrderChange   = service{"/W001739/V02", "http://www.af-klm.com/services/passenger/OrderChange/orderChange", "IATA_OrderChangeRQ"}
	svcOrderRetrieve = service{"/W001724/V02", "http://www.af-klm.com/services/passenger/OrderRetrieve/orderRetrieve", "IATA_OrderRetrieveRQ"}
)

// Request structs hold only the fields sent (D69). NDC 18.2 sequences are
// alphabetical, so fields are declared in that order.

type envelope struct {
	XMLName xml.Name `xml:"soapenv:Envelope"`
	NS      string   `xml:"xmlns:soapenv,attr"`
	Header  header   `xml:"soapenv:Header"`
	Body    struct {
		RQ any // named by its own XMLName
	} `xml:"soapenv:Body"`
}

type header struct {
	Security  security       `xml:"wsse:Security"`
	Tracking  tracking       `xml:"trackingMessageHeader"`
	MessageID addressing     `xml:"MessageID"`
	RelatesTo []relationship `xml:"RelatesTo"`
}

type security struct {
	NS    string `xml:"xmlns:wsse,attr"`
	Token struct {
		Username string `xml:"wsse:Username"`
		Password struct {
			Type  string `xml:"Type,attr"`
			Value string `xml:",chardata"`
		} `xml:"wsse:Password"`
	} `xml:"wsse:UsernameToken"`
}

type tracking struct {
	NS       string `xml:"xmlns,attr"`
	Consumer struct {
		UserID           string `xml:"userId"`
		PartyID          string `xml:"partyID"`
		ConsumerID       string `xml:"consumerID"`
		ConsumerLocation string `xml:"consumerLocation"`
		ConsumerType     string `xml:"consumerType"`
		ConsumerTime     string `xml:"consumerTime"`
	} `xml:"consumerRef"`
}

type addressing struct {
	NS string `xml:"xmlns,attr"`
	ID string `xml:",chardata"`
}

type relationship struct {
	NS   string `xml:"xmlns,attr"`
	Type string `xml:"RelationshipType,attr"`
	ID   string `xml:",chardata"`
}

// rq is the body shared by every operation; Request is the operation's own part.
type rq struct {
	XMLName           xml.Name
	Party             party
	PayloadAttributes struct {
		CorrelationID string
		VersionNumber string
	}
	Request any
}

type party struct {
	Participant struct {
		Aggregator    *aggregator    `xml:",omitempty"`
		EnabledSystem *enabledSystem `xml:",omitempty"`
	}
	Recipient struct {
		ORA []ora
	}
	Sender struct {
		TravelAgency travelAgency
	}
}

type aggregator struct {
	AggregatorID string
	Name         string
}

type enabledSystem struct {
	Name     string
	SystemID string
}

type ora struct{ AirlineDesigCode string }

type travelAgency struct {
	AgencyID         string
	ContactInfoRefID string `xml:",omitempty"` // OrderCreate only
	IATANumber       string
	Name             string
	PseudoCityID     string
}

const (
	wsseNS       = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"
	passwordType = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordText"
	trackingNS   = "http://www.af-klm.com/soa/xsd/MessageHeader-V1_0"
	addressingNS = "http://www.w3.org/2005/08/addressing"
	relTrackBase = "http://www.af-klm.com/soa/tracking/"
)

// newEnvelope wraps request, the operation's own Request element, for svc.
// recipients are the airline codes that get an ORA.
func newEnvelope(s settings, svc service, recipients []string, request any, now time.Time) (envelope, error) {
	id, err := newUUID()
	if err != nil {
		return envelope{}, err
	}
	var e envelope
	e.NS = "http://schemas.xmlsoap.org/soap/envelope/"

	e.Header.Security.NS = wsseNS
	e.Header.Security.Token.Username = s.user
	e.Header.Security.Token.Password.Type = passwordType
	e.Header.Security.Token.Password.Value = s.password

	e.Header.Tracking.NS = trackingNS
	c := &e.Header.Tracking.Consumer
	c.UserID, c.PartyID, c.ConsumerID = s.user, s.partyID, s.user
	c.ConsumerLocation, c.ConsumerType = "External", "A"
	c.ConsumerTime = now.UTC().Format("2006-01-02T15:04:05Z")

	e.Header.MessageID = addressing{addressingNS, id}
	e.Header.RelatesTo = []relationship{
		{addressingNS, relTrackBase + "InitiatedBy", id},
		{addressingNS, relTrackBase + "PrecededBy", id},
	}

	b := rq{XMLName: xml.Name{Space: svc.namespace(), Local: svc.body}, Request: request}
	if s.aggregatorID != "" {
		b.Party.Participant.Aggregator = &aggregator{s.aggregatorID, s.aggregatorName}
	} else {
		b.Party.Participant.EnabledSystem = &enabledSystem{s.partyID, s.partyID}
	}
	for _, r := range recipients {
		b.Party.Recipient.ORA = append(b.Party.Recipient.ORA, ora{r})
	}
	b.Party.Sender.TravelAgency = travelAgency{
		AgencyID: s.iataNumber, IATANumber: s.iataNumber, Name: s.agencyName, PseudoCityID: s.pseudoCity,
	}
	if svc == svcOrderCreate { // the request's ContactInfoList carries the agency contact
		b.Party.Sender.TravelAgency.ContactInfoRefID = agencyContactID
	}
	b.PayloadAttributes.CorrelationID, b.PayloadAttributes.VersionNumber = id, "18.2"
	e.Body.RQ = b
	return e, nil
}

// newUUID returns a random lowercase UUID v4.
func newUUID() (string, error) {
	var u [16]byte
	if _, err := rand.Read(u[:]); err != nil {
		return "", err
	}
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:]), nil
}
