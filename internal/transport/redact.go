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

// redact masks a whole HTTP message: its head, then its body.
func (rd *redactor) redact(b []byte) []byte {
	head, body, found := strings.Cut(string(b), "\r\n\r\n")
	s := rd.redactHead(head)
	if found {
		s += "\r\n\r\n" + rd.redactBody(body)
	}
	return []byte(s)
}

// redactHead masks credentials, the secret headers and card numbers in a
// request or status line and its header lines.
func (rd *redactor) redactHead(head string) string {
	lines := strings.Split(rd.maskCreds(head), "\r\n")
	for i, l := range lines[1:] { // line 0 is the request or status line
		if name, _, ok := strings.Cut(l, ":"); ok && rd.headers[textproto.CanonicalMIMEHeaderKey(name)] {
			lines[i+1] = name + ": " + mask
		}
	}
	return maskCards(strings.Join(lines, "\r\n"))
}

// redactBody masks credentials, the Redaction fields and card numbers in a body.
func (rd *redactor) redactBody(body string) string {
	body = rd.maskCreds(body)
	if rd.xml != nil {
		body = rd.xml.ReplaceAllString(body, "${1}"+mask)
		body = rd.json.ReplaceAllString(body, `${1}"`+mask+`"`)
	}
	return maskCards(body)
}

func (rd *redactor) maskCreds(s string) string {
	for _, c := range rd.creds {
		s = strings.ReplaceAll(s, c, mask)
	}
	return s
}

// maskCards masks digit runs that pass the Luhn check, as card numbers.
func maskCards(s string) string {
	return digitRun.ReplaceAllStringFunc(s, func(run string) string {
		if len(run) >= 13 && len(run) <= 19 && luhn(run) {
			return mask
		}
		return run
	})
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
