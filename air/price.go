package air

import "fmt"

// TaxLine is one tax, keyed by the supplier's tax code such as FR, QX or YQ.
// Every code survives from offer to ticket to refund.
type TaxLine struct {
	Code   string `json:"code"`
	Amount Money  `json:"amount"`
}

// Price is base fare, taxes and total in one selling currency (D32).
type Price struct {
	Base  Money     `json:"base"`
	Taxes []TaxLine `json:"taxes,omitempty"`
	Total Money     `json:"total"`
	// FiledBase is the fare in the currency the airline filed it in, when that
	// differs. It is informational and never enters a sum.
	FiledBase *Money `json:"filed_base,omitempty"`
}

// Validate checks that base, taxes and total share one known currency and that
// base plus taxes equals total.
func (p Price) Validate() error {
	if _, ok := CurrencyDecimals(p.Total.Currency); !ok {
		return fmt.Errorf("air: price currency %q is not an ISO 4217 code", p.Total.Currency)
	}
	sum := p.Base
	for _, t := range p.Taxes {
		var err error
		if sum, err = sum.Add(t.Amount); err != nil {
			return fmt.Errorf("air: tax %s: %w", t.Code, err)
		}
	}
	if p.Base.Currency != p.Total.Currency {
		return fmt.Errorf("air: base %w with total: %s and %s", ErrCurrencyMismatch, p.Base.Currency, p.Total.Currency)
	}
	if sum != p.Total {
		return fmt.Errorf("air: base plus taxes is %s, total says %s", sum, p.Total)
	}
	return nil
}
