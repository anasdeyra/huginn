package transport

import (
	"net/textproto"
	"regexp"
	"strings"

	"github.com/anasdeyra/huginn/adapter"
)

const mask = "***"

// redactor masks one Connection's secrets in recorded wire text. It never
// touches the real request.
type redactor struct {
	creds   []string
	headers map[string]bool
	fields  *regexp.Regexp // XML elements and JSON keys, nil when none
	xml     *regexp.Regexp
	json    *regexp.Regexp
}

var (
	digitRun       = regexp.MustCompile(`\d+`)
	builtinHeaders = []string{"Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie"}
)

func newRedactor(creds []string, r adapter.Redaction) *redactor {
	rd := &redactor{headers: map[string]bool{}}
	for _, c := range creds {
		if len(c) >= 4 { // shorter values would mask unrelated text
			rd.creds = append(rd.creds, c)
		}
	}
	for _, h := range append(builtinHeaders, r.Headers...) {
		rd.headers[textproto.CanonicalMIMEHeaderKey(h)] = true
	}
	if len(r.Fields) > 0 {
		quoted := make([]string, len(r.Fields))
		for i, f := range r.Fields {
			quoted[i] = regexp.QuoteMeta(f)
		}
		names := strings.Join(quoted, "|")
		// Text up to the next tag. A self-closing element has no text to mask.
		rd.xml = regexp.MustCompile(`(<(?:[\w.-]+:)?(?:` + names + `)(?:\s[^<>]*[^/<>])?>)[^<]+`)
		rd.json = regexp.MustCompile(`("(?:` + names + `)"\s*:\s*)("(?:[^"\\]|\\.)*"|-?[\d.eE+-]+|true|false|null)`)
	}
	return rd
}

func (rd *redactor) redact(b []byte) []byte {
	s := string(b)
	for _, c := range rd.creds {
		s = strings.ReplaceAll(s, c, mask)
	}
	head, body, found := strings.Cut(s, "\r\n\r\n")
	lines := strings.Split(head, "\r\n")
	for i, l := range lines[1:] { // line 0 is the request or status line
		if name, _, ok := strings.Cut(l, ":"); ok && rd.headers[textproto.CanonicalMIMEHeaderKey(name)] {
			lines[i+1] = name + ": " + mask
		}
	}
	s = strings.Join(lines, "\r\n")
	if found {
		if rd.xml != nil {
			body = rd.xml.ReplaceAllString(body, "${1}"+mask)
			body = rd.json.ReplaceAllString(body, `${1}"`+mask+`"`)
		}
		s += "\r\n\r\n" + body
	}
	return []byte(digitRun.ReplaceAllStringFunc(s, func(run string) string {
		if len(run) >= 13 && len(run) <= 19 && luhn(run) {
			return mask
		}
		return run
	}))
}

func luhn(digits string) bool {
	sum := 0
	for i, alt := 0, false; i < len(digits); i++ {
		d := int(digits[len(digits)-1-i] - '0')
		if alt {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}
