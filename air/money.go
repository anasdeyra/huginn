package air

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in the minor units of its ISO 4217 currency. Every amount
// carries its own currency and Huginn never converts (D32). There are no floats.
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// ErrCurrencyMismatch is returned when amounts in two currencies are combined (D32).
var ErrCurrencyMismatch = errors.New("air: currency mismatch")

// Add returns m + o, or ErrCurrencyMismatch when the currencies differ.
func (m Money) Add(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("%w: %s and %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	return Money{m.Amount + o.Amount, m.Currency}, nil
}

// Sub returns m - o, or ErrCurrencyMismatch when the currencies differ.
func (m Money) Sub(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("%w: %s and %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	return Money{m.Amount - o.Amount, m.Currency}, nil
}

// String formats m as a decimal followed by its currency, such as "123.45 EUR".
// A currency missing from the table prints with 2 decimals.
func (m Money) String() string {
	dec, ok := CurrencyDecimals(m.Currency)
	if !ok {
		dec = 2
	}
	u, sign := uint64(m.Amount), ""
	if m.Amount < 0 {
		u, sign = -u, "-"
	}
	s := strconv.FormatUint(u, 10)
	if dec > 0 {
		if len(s) <= dec {
			s = strings.Repeat("0", dec-len(s)+1) + s
		}
		s = s[:len(s)-dec] + "." + s[len(s)-dec:]
	}
	return sign + s + " " + m.Currency
}

// ParseMoney converts a supplier's decimal amount, such as "123.45", into
// Money. It rejects an unknown currency and any amount with more decimals than
// the currency allows, so nothing is ever rounded silently (D32). Extra
// trailing zeros are accepted because they lose nothing.
func ParseMoney(decimal, currency string) (Money, error) {
	dec, ok := CurrencyDecimals(currency)
	if !ok {
		return Money{}, fmt.Errorf("air: unknown currency %q", currency)
	}
	s := decimal
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if !isDigits(whole) || (hasDot && !isDigits(frac)) {
		return Money{}, fmt.Errorf("air: invalid amount %q", decimal)
	}
	if len(frac) > dec {
		if strings.Trim(frac[dec:], "0") != "" {
			return Money{}, fmt.Errorf("air: amount %q has more than %d decimals for %s", decimal, dec, currency)
		}
		frac = frac[:dec]
	}
	frac += strings.Repeat("0", dec-len(frac))
	digits := whole + frac
	if neg {
		digits = "-" + digits
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return Money{}, fmt.Errorf("air: amount %q out of range", decimal)
	}
	return Money{n, currency}, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
