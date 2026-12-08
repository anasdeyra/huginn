package afklm

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// handlers maps element paths, relative to the NDC root, to the code that
// fills the result: start runs when an element opens (and may read its
// attributes), leaf when it closes, with the element's own text. A start
// handler appends a new element and a leaf handler sets a field on the last
// one, so nothing depends on sibling order, which NDC makes alphabetical (D68).
type handlers[S any] struct {
	start map[string]func(*S, xml.StartElement)
	leaf  map[string]func(*S, string)
}

// soapFault is a SOAP 1.1 Fault found outside the NDC root.
type soapFault struct{ Code, String string }

var (
	errNoRoot    = errors.New("afklm: response has no IATA_ element")
	errTruncated = errors.New("afklm: response ends inside the IATA_ element")
	errMismatch  = errors.New("afklm: response closes an element it did not open")
)

// walk streams data with Decoder.RawToken (D68). The first element whose local
// name starts with "IATA_" is the root and has the empty path, so a full
// envelope, a bare Body and no wrapper at all give the same paths. RawToken
// checks neither prefixes nor balanced tags, which is what lets the bare Body
// variant decode, so walk checks that each element inside the root closes with
// its own local name. Names are matched by local name only. Elements outside the
// root never reach a handler, except a SOAP Fault, which walk returns. It
// stops when the root closes.
func walk[S any](data []byte, s *S, h handlers[S]) (*soapFault, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var (
		path, text []byte
		marks      []int    // path length before each open root-level element
		open       []string // local name of each open element in the root
		inRoot     bool
		fault      *soapFault
		field      *string // the Fault child being read
	)
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fault, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			text = text[:0]
			if !inRoot {
				switch {
				case strings.HasPrefix(t.Name.Local, "IATA_"):
					inRoot = true
					marks, open = append(marks, 0), append(open, t.Name.Local)
					if f := h.start[""]; f != nil {
						f(s, t)
					}
				case t.Name.Local == "Fault":
					fault = &soapFault{}
				case fault != nil && t.Name.Local == "faultcode":
					field = &fault.Code
				case fault != nil && t.Name.Local == "faultstring":
					field = &fault.String
				}
				continue
			}
			marks, open = append(marks, len(path)), append(open, t.Name.Local)
			path = append(append(path, '/'), t.Name.Local...)
			if f := h.start[string(path)]; f != nil {
				f(s, t)
			}
		case xml.CharData:
			text = append(text, t...)
		case xml.EndElement:
			if !inRoot {
				if field != nil {
					*field = strings.TrimSpace(string(text))
					field = nil
				}
				text = text[:0]
				continue
			}
			if open[len(open)-1] != t.Name.Local {
				return fault, errMismatch
			}
			if f := h.leaf[string(path)]; f != nil {
				f(s, strings.TrimSpace(string(text)))
			}
			path = path[:marks[len(marks)-1]]
			marks, open = marks[:len(marks)-1], open[:len(open)-1]
			text = text[:0]
			if len(marks) == 0 { // the root closed
				return fault, nil
			}
		}
	}
	switch {
	case inRoot:
		return fault, errTruncated
	case fault == nil:
		return nil, errNoRoot
	}
	return fault, nil
}

// last returns a pointer to the final element of s.
func last[T any](s []T) *T { return &s[len(s)-1] }
