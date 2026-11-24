package air

import "strings"

// currencyDecimals maps every active ISO 4217 code to its minor-unit digits.
// Withdrawn codes (HRK, CUC, ZWL and the like) are left out on purpose.
var currencyDecimals = func() map[string]int {
	m := map[string]int{}
	for dec, codes := range map[int]string{
		0: "BIF CLP DJF GNF ISK JPY KMF KRW PYG RWF UGX UYI VND VUV XAF XOF XPF",
		3: "BHD IQD JOD KWD LYD OMR TND",
		4: "CLF UYW",
		2: "AED AFN ALL AMD ANG AOA ARS AUD AWG AZN BAM BBD BDT BMD BND BOB BOV BRL BSD BTN BWP BYN BZD " +
			"CAD CDF CHE CHF CHW CNY COP COU CRC CUP CVE CZK DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL " +
			"GHS GIP GMD GTQ GYD HKD HNL HTG HUF IDR ILS INR IRR JMD KES KGS KHR KPW KYD KZT LAK LBP LKR " +
			"LRD LSL MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MXV MYR MZN NAD NGN NIO NOK NPR NZD " +
			"PAB PEN PGK PHP PKR PLN QAR RON RSD RUB SAR SBD SCR SDG SEK SGD SHP SLE SOS SRD SSP STN SVC " +
			"SYP SZL THB TJS TMT TOP TRY TTD TWD TZS UAH USD USN UYU UZS VED VES WST XCD XCG YER ZAR ZMW ZWG",
	} {
		for _, c := range strings.Fields(codes) {
			m[c] = dec
		}
	}
	return m
}()

// CurrencyDecimals returns the number of minor-unit digits of an ISO 4217
// currency code, such as 0 for JPY, 2 for EUR and 3 for KWD. ok is false for a
// code that is not an active currency (D32).
func CurrencyDecimals(code string) (decimals int, ok bool) {
	decimals, ok = currencyDecimals[code]
	return
}
