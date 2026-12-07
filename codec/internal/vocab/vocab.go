// Package vocab holds the small vocabularies the app codecs share:
// country names, removal reasons, dates in the formats apps write, and
// helpers for wine names.
package vocab

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/simonwistow/decant/cellar"
)

// countryAliases maps common short or variant country names to the form
// decant stores.
var countryAliases = map[string]string{
	"usa": "United States", "us": "United States", "u.s.a.": "United States", "u.s.": "United States",
	"united states of america": "United States", "america": "United States",
	"uk": "United Kingdom", "great britain": "United Kingdom",
	"czechia": "Czech Republic", "türkiye": "Turkey", "turkiye": "Turkey",
	"rsa": "South Africa", "nz": "New Zealand",
}

// Country returns the canonical form of a country name. Unknown names pass
// through unchanged.
func Country(s string) string {
	s = strings.TrimSpace(s)
	if c, ok := countryAliases[strings.ToLower(s)]; ok {
		return c
	}
	return s
}

// countryCodes maps ISO 3166 two-letter codes of wine countries to the
// names decant stores.
var countryCodes = map[string]string{
	"AM": "Armenia", "AR": "Argentina", "AT": "Austria", "AU": "Australia", "BE": "Belgium",
	"BG": "Bulgaria", "BR": "Brazil", "CA": "Canada", "CH": "Switzerland", "CL": "Chile",
	"CN": "China", "CY": "Cyprus", "CZ": "Czech Republic", "DE": "Germany", "DK": "Denmark",
	"ES": "Spain", "FR": "France", "GB": "United Kingdom", "GE": "Georgia", "GR": "Greece",
	"HR": "Croatia", "HU": "Hungary", "IL": "Israel", "IN": "India", "IT": "Italy",
	"JP": "Japan", "LB": "Lebanon", "LU": "Luxembourg", "MA": "Morocco", "MD": "Moldova",
	"MK": "North Macedonia", "MX": "Mexico", "NL": "Netherlands", "NZ": "New Zealand",
	"PE": "Peru", "PT": "Portugal", "RO": "Romania", "RS": "Serbia", "SE": "Sweden",
	"SI": "Slovenia", "SK": "Slovakia", "TN": "Tunisia", "TR": "Turkey", "UA": "Ukraine",
	"UK": "United Kingdom", "US": "United States", "UY": "Uruguay", "ZA": "South Africa",
}

// CountryCode returns the country a two-letter code names, as [Country]
// would store it. Anything else goes through [Country].
func CountryCode(s string) string {
	if c, ok := countryCodes[strings.ToUpper(strings.TrimSpace(s))]; ok {
		return c
	}
	return Country(s)
}

// Placeholder reports whether s is a value apps write to mean "nothing",
// such as CellarTracker's "Unknown" and "(n/a)".
func Placeholder(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "unknown", "(unknown)", "(n/a)", "n/a", "na", "(pending)", "-", "none":
		return true
	}
	return false
}

// Clean returns "" for placeholders and s trimmed otherwise.
func Clean(s string) string {
	if Placeholder(s) {
		return ""
	}
	return strings.TrimSpace(s)
}

// DateLayouts are the date formats seen in app exports, tried in order.
// Month-first layouts come before day-first ones because the apps seen so
// far (InVintory, CellarTracker, VinoCell on a US device) write US dates.
var DateLayouts = []string{
	"2006-01-02",
	"2006-01-02 15:04",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05Z07:00",
	"January 2, 2006",
	"Jan 2, 2006",
	"1/2/2006",
	"1/2/06",
	"02.01.2006",
	"2.1.2006",
}

// ParseDate parses s using layouts, or, when none are given, the layouts
// from [DateLayouts] that fit s's shape. Choosing by shape matters for
// speed: each failed attempt allocates an error, and exports hold
// thousands of dates.
func ParseDate(s string, layouts ...string) (cellar.Date, error) {
	s = strings.TrimSpace(s)
	if len(layouts) == 0 {
		layouts = shaped(s)
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return cellar.DateOf(t), nil
		}
	}
	return cellar.Date{}, fmt.Errorf("unrecognised date %q", s)
}

// shaped returns the layouts in DateLayouts that could match s.
func shaped(s string) []string {
	switch {
	case len(s) >= 10 && s[4] == '-':
		switch {
		case strings.ContainsRune(s, 'T'):
			return []string{"2006-01-02T15:04:05Z07:00"}
		case len(s) == 10:
			return []string{"2006-01-02"}
		case len(s) == 16:
			return []string{"2006-01-02 15:04"}
		}
		return []string{"2006-01-02 15:04:05"}
	case strings.IndexFunc(s, unicode.IsLetter) >= 0:
		return []string{"January 2, 2006", "Jan 2, 2006"}
	case strings.Contains(s, "/"):
		if i := strings.LastIndexByte(s, '/'); len(s)-i-1 == 2 {
			return []string{"1/2/06"}
		}
		return []string{"1/2/2006"}
	case strings.Contains(s, "."):
		return []string{"02.01.2006", "2.1.2006"}
	}
	return DateLayouts
}

// DatePtr parses s into a *Date, returning nil for an empty or unparseable
// value. A non-empty value that fails to parse is reported through warn.
func DatePtr(s string, warn func(format string, args ...any), layouts ...string) *cellar.Date {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	d, err := ParseDate(s, layouts...)
	if err != nil {
		warn("%v", err)
		return nil
	}
	return &d
}

// Year parses a year cell. Empty and non-numeric values give 0.
func Year(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1000 || n > 3000 {
		return 0
	}
	return n
}

// Window builds a YearRange, or nil when both ends are unknown.
func Window(from, until int) *cellar.YearRange {
	if from == 0 && until == 0 {
		return nil
	}
	return &cellar.YearRange{From: from, Until: until}
}

// Percent parses "13.5%", "13.5 %" or "13.5". It returns 0 when empty or
// unparseable.
func Percent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	s = strings.ReplaceAll(s, ",", ".")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > 100 {
		return 0
	}
	return f
}

// Money parses an amount, treating empty and zero as "not recorded":
// apps write 0 for prices nobody entered.
func Money(amount, currency string, warn func(format string, args ...any)) *cellar.Money {
	amount = strings.TrimSpace(amount)
	if amount == "" {
		return nil
	}
	m, err := cellar.ParseMoney(amount, currency)
	if err != nil {
		warn("%v", err)
		return nil
	}
	if m.Minor == 0 {
		return nil
	}
	return &m
}

// LocaleAmount rewrites an amount for [cellar.ParseMoney]: it drops
// currency signs and words, and reads a comma as the decimal point when one
// or two digits follow it ("12,50") or when dots group the thousands
// ("1.250,50"). "1,250" stays a thousand and more.
func LocaleAmount(s string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' || r == '-' {
			return r
		}
		return -1
	}, s)
	i := strings.LastIndexByte(clean, ',')
	switch {
	case i < 0:
	case !strings.Contains(clean, "."):
		if d := len(clean) - i - 1; d == 1 || d == 2 {
			clean = clean[:i] + "." + clean[i+1:]
		}
	case i > strings.LastIndexByte(clean, '.'):
		clean = strings.ReplaceAll(clean[:i], ".", "") + "." + clean[i+1:]
	}
	return clean
}

// Varietals splits a comma-separated grape list.
func Varietals(s string) []cellar.Varietal {
	var out []cellar.Varietal
	for _, g := range strings.Split(s, ",") {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, cellar.Varietal{Grape: g})
		}
	}
	return out
}

// Grapes joins varietal names with ", ".
func Grapes(vs []cellar.Varietal) string {
	names := make([]string, len(vs))
	for i, v := range vs {
		names[i] = v.Grape
	}
	return strings.Join(names, ", ")
}

// StripProducer removes a leading producer name from a full wine name, as
// apps that show "Producer Wine" in one column do. If name doesn't start
// with the producer, or nothing would be left, it is returned unchanged.
func StripProducer(name, producer string) string {
	name, producer = strings.TrimSpace(name), strings.TrimSpace(producer)
	if producer == "" || len(name) <= len(producer) {
		return name
	}
	if strings.EqualFold(name[:len(producer)], producer) {
		rest := strings.TrimLeft(name[len(producer):], " ,-–")
		if rest != "" && (name[len(producer)] == ' ' || name[len(producer)] == ',') {
			return rest
		}
	}
	return name
}

// FormatSize writes millilitres the way CellarTracker and InVintory do:
// "750ml", "375ml", "1.5L", "3.0L".
func FormatSize(ml int) string {
	if ml < 1000 {
		return strconv.Itoa(ml) + "ml"
	}
	return strconv.FormatFloat(float64(ml)/1000, 'f', 1, 64) + "L"
}

// USDate formats d as M/D/YYYY.
func USDate(d *cellar.Date) string {
	if d == nil {
		return ""
	}
	return fmt.Sprintf("%d/%d/%d", int(d.Month), d.Day, d.Year)
}

// ISODate formats d as YYYY-MM-DD, or "" for nil.
func ISODate(d *cellar.Date) string {
	if d == nil {
		return ""
	}
	return d.String()
}

// Amount formats m's amount, or "" for nil.
func Amount(m *cellar.Money) string {
	if m == nil {
		return ""
	}
	return m.Amount()
}

// Currency returns m's currency, or "" for nil.
func Currency(m *cellar.Money) string {
	if m == nil {
		return ""
	}
	return m.Currency
}

// IntString formats n, or "" for 0.
func IntString(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// FloatString formats f without trailing zeros, or "" for 0.
func FloatString(f float64) string {
	if f == 0 {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// DayFirstDates returns a reader for a file's dates: "12/03/2024" (or with
// - or .) is day first unless one of samples can only be month first; ISO
// dates and Unix seconds are read too. ok is false for a date it can't
// read; an empty one is nil and ok.
func DayFirstDates(samples []string) func(string) (*cellar.Date, bool) {
	dayFirst := true
	for _, s := range samples {
		a, b, _, ok := parts(s)
		if !ok {
			continue
		}
		if a > 12 && b <= 12 {
			break
		}
		if b > 12 && a <= 12 {
			dayFirst = false
			break
		}
	}
	return func(s string) (*cellar.Date, bool) {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, true
		}
		if len(s) >= 9 && len(s) <= 11 && strings.Trim(s, "0123456789") == "" {
			n, _ := strconv.ParseInt(s, 10, 64)
			t := time.Unix(n, 0).UTC()
			return &cellar.Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}, true
		}
		if d, err := cellar.ParseDate(s); err == nil {
			return &d, true
		}
		a, b, y, ok := parts(s)
		if !ok {
			return nil, false
		}
		day, month := a, b
		if a <= 12 && (b > 12 || !dayFirst) {
			day, month = b, a
		}
		d := cellar.Date{Year: y, Month: time.Month(month), Day: day}
		if month < 1 || month > 12 || day < 1 || day > 31 || y < 1900 || y > 2200 {
			return nil, false
		}
		return &d, true
	}
}

// parts splits "12/03/2024" (or with - or .) into its numbers; a two-digit
// year is in 1970 to 2069.
func parts(s string) (a, b, year int, ok bool) {
	f := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool { return r == '/' || r == '-' || r == '.' })
	if len(f) != 3 || len(f[0]) > 2 || len(f[1]) > 2 {
		return 0, 0, 0, false
	}
	var err1, err2, err3 error
	a, err1 = strconv.Atoi(f[0])
	b, err2 = strconv.Atoi(f[1])
	year, err3 = strconv.Atoi(f[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	if len(f[2]) == 2 {
		if year < 70 {
			year += 2000
		} else {
			year += 1900
		}
	}
	return a, b, year, true
}
