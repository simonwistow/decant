package cellar

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in a currency, held as an integer number of minor units
// (cents, pence, yen) so that sums are exact.
//
// In JSON it is {"amount": "55.00", "currency": "USD"}. The amount is a
// decimal string so that no float rounding creeps in.
type Money struct {
	Minor    int64
	Currency string // ISO 4217 code, upper case; may be empty if a source didn't say
}

// zeroDecimal lists currencies with no minor unit. Every other currency is
// assumed to have two decimal places, which covers the ones wine apps use.
var zeroDecimal = map[string]bool{"JPY": true, "KRW": true, "ISK": true, "CLP": true, "VND": true}

func decimals(currency string) int {
	if zeroDecimal[currency] {
		return 0
	}
	return 2
}

// ParseMoney parses a plain decimal amount, such as "55", "55.5", "55.00" or
// "1,234.50". It also tolerates surrounding spaces and a leading currency
// symbol ($, £, €). Amounts with a decimal comma ("12,50") are ambiguous, so
// they are an error here; codecs that know their locale convert them first.
func ParseMoney(amount, currency string) (Money, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	s := strings.TrimSpace(amount)
	s = strings.TrimLeft(s, "$£€¥ ")
	if s == "" {
		return Money{}, fmt.Errorf("decant: empty amount")
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	// Thousands separators are only allowed in groups of three.
	if strings.Contains(whole, ",") {
		groups := strings.Split(whole, ",")
		for i, g := range groups {
			if (i == 0 && (len(g) == 0 || len(g) > 3)) || (i > 0 && len(g) != 3) {
				return Money{}, fmt.Errorf("decant: ambiguous amount %q", amount)
			}
		}
		whole = strings.Join(groups, "")
	}
	d := decimals(currency)
	if hasFrac && len(frac) > d {
		// Accept trailing zeros beyond the currency's precision ("55.000").
		if strings.Trim(frac[d:], "0") != "" {
			return Money{}, fmt.Errorf("decant: amount %q has more than %d decimal places", amount, d)
		}
		frac = frac[:d]
	}
	frac += strings.Repeat("0", d-len(frac))
	if whole == "" {
		whole = "0"
	}
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil || !isDigits(whole) || !isDigits(frac) {
		return Money{}, fmt.Errorf("decant: invalid amount %q", amount)
	}
	if neg {
		n = -n
	}
	return Money{Minor: n, Currency: currency}, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Amount formats the value as a plain decimal string, such as "55.00".
func (m Money) Amount() string {
	d := decimals(m.Currency)
	n := m.Minor
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	if d == 0 {
		return sign + s
	}
	if len(s) <= d {
		s = strings.Repeat("0", d-len(s)+1) + s
	}
	return sign + s[:len(s)-d] + "." + s[len(s)-d:]
}

// String formats the value as "55.00 USD".
func (m Money) String() string {
	if m.Currency == "" {
		return m.Amount()
	}
	return m.Amount() + " " + m.Currency
}

type moneyJSON struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency,omitempty"`
}

// MarshalJSON implements [json.Marshaler].
func (m Money) MarshalJSON() ([]byte, error) {
	return json.Marshal(moneyJSON{Amount: m.Amount(), Currency: m.Currency})
}

// UnmarshalJSON implements [json.Unmarshaler].
func (m *Money) UnmarshalJSON(b []byte) error {
	var j moneyJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	p, err := ParseMoney(j.Amount, j.Currency)
	if err != nil {
		return err
	}
	*m = p
	return nil
}
