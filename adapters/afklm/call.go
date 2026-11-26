package afklm

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/anasdeyra/huginn/adapter"
	"github.com/anasdeyra/huginn/air"
)

// maxResponse caps what one response may read. The largest sample is 4.7 MB.
const maxResponse = 64 << 20

// call sends one request to svc and returns the response body of an HTTP 200.
// The request body is a *bytes.Reader so the transport can retry reads. Errors never
// carry a credential, a request body or a response body. An NDC error inside a
// 200 body is for the decoder to map (mapNDCError).
func call(ctx context.Context, c adapter.Conn, s settings, svc service, recipients []string, request any) ([]byte, error) {
	env, err := newEnvelope(s, svc, recipients, request, time.Now())
	if err != nil {
		return nil, err
	}
	body, err := xml.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("afklm: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.endpoint, "/")+svc.path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("afklm: build request: %w", err)
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", `"`+svc.action+`"`)
	// No Accept-Encoding: Go's transport asks for gzip and decompresses by itself.

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("afklm: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode, data)
	}
	return data, nil
}

// statusError maps a non-200 response. 401 and 403 are auth failures. A SOAP
// fault is a refusal on a 4xx and a plain error otherwise: a plain error is
// supplier_unavailable on a read and ambiguous_outcome on a write (D18), which
// is right for a gateway timeout that may have reached the airline.
func statusError(status int, data []byte) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return fmt.Errorf("afklm: http %d: %w", status, adapter.ErrAuth)
	}
	if f, _ := walk(data, &struct{}{}, handlers[struct{}]{}); f != nil {
		return faultError(f, status)
	}
	return fmt.Errorf("afklm: http %d", status)
}

func faultError(f *soapFault, status int) error {
	if status >= 400 && status < 500 {
		return &air.Error{Code: air.CodeSupplierRejected, SupplierCode: f.Code, SupplierText: f.String}
	}
	return fmt.Errorf("afklm: soap fault %s - %s (http %d)", f.Code, f.String, status)
}

// mapNDCError maps the first NDC Error of a 200 response, or returns nil when
// there is none. Every operation's decoder uses it.
//
// shortcut: codes map the same for every operation (375 on OrderChange means the agency does not own the order, not an expired offer), upgrade to per-operation maps with M2 servicing
func mapNDCError(errs []ndcError) error {
	if len(errs) == 0 {
		return nil
	}
	e := errs[0]
	switch e.Code {
	case "254", "900": // provider timeouts
		return fmt.Errorf("afklm: ndc error %s: %s", e.Code, e.Text)
	case "293", "375", "490": // the offer no longer exists
		return &air.Error{Code: air.CodeOfferExpired, SupplierCode: e.Code, SupplierText: e.Text}
	}
	text := e.Text
	if e.Status != "" && e.Status != e.Text { // AF-KLM often repeats the text as the status
		text += " (" + e.Status + ")"
	}
	return &air.Error{Code: air.CodeSupplierRejected, SupplierCode: e.Code, SupplierText: text}
}

// decode walks a 200 body into an ndcDoc and maps a fault or NDC error to an error.
func decode(data []byte, h handlers[ndcDoc]) (*ndcDoc, error) {
	var doc ndcDoc
	fault, err := walk(data, &doc, h)
	if err != nil {
		return nil, fmt.Errorf("afklm: decode response: %w", err)
	}
	if fault != nil {
		return nil, faultError(fault, http.StatusOK)
	}
	if err := mapNDCError(doc.Errors); err != nil {
		return nil, err
	}
	return &doc, nil
}
