package cellar

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Vintage is a harvest year, or one of the special values [NonVintage] and
// [UnknownVintage].
//
// In JSON a Vintage is a number (2018), the string "NV", or null when unknown.
type Vintage int

const (
	// UnknownVintage means the vintage hasn't been recorded. It is the zero value.
	UnknownVintage Vintage = 0
	// NonVintage marks a deliberately non-vintage wine, such as most Champagne.
	NonVintage Vintage = -1
)

// minYear and maxYear bound plausible vintages. Old bottles exist, but nothing
// before 1700 will turn up in a personal cellar export.
const (
	minYear = 1700
	maxYear = 2200
)

// Year returns the harvest year and true, or 0 and false for the special values.
func (v Vintage) Year() (int, bool) {
	if v > 0 {
		return int(v), true
	}
	return 0, false
}

// IsNV reports whether v is [NonVintage].
func (v Vintage) IsNV() bool { return v == NonVintage }

// String returns the year, "NV", or "" when unknown.
func (v Vintage) String() string {
	switch {
	case v == NonVintage:
		return "NV"
	case v > 0:
		return strconv.Itoa(int(v))
	default:
		return ""
	}
}

// Valid reports whether v is a special value or a plausible year.
func (v Vintage) Valid() bool {
	return v == UnknownVintage || v == NonVintage || (v >= minYear && v <= maxYear)
}

// ParseVintage accepts a four-digit year or a common spelling of
// "non-vintage": NV, N.V., N/V, "Non vintage" or "non-vintage". An empty
// string gives [UnknownVintage].
//
// App-specific sentinels, such as CellarTracker's 1001 for NV, are handled by
// the codec for that app rather than here.
func ParseVintage(s string) (Vintage, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return UnknownVintage, nil
	}
	switch normaliseWord(s) {
	case "nv", "nonvintage":
		return NonVintage, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < minYear || n > maxYear {
		return UnknownVintage, fmt.Errorf("decant: invalid vintage %q", s)
	}
	return Vintage(n), nil
}

// normaliseWord lower-cases s and drops everything except letters and digits,
// so "N.V." and "Non-Vintage" become "nv" and "nonvintage".
func normaliseWord(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MarshalJSON implements [json.Marshaler].
func (v Vintage) MarshalJSON() ([]byte, error) {
	switch {
	case v == NonVintage:
		return []byte(`"NV"`), nil
	case v == UnknownVintage:
		return []byte("null"), nil
	case v.Valid():
		return []byte(strconv.Itoa(int(v))), nil
	default:
		return nil, fmt.Errorf("decant: invalid vintage %d", int(v))
	}
}

// UnmarshalJSON implements [json.Unmarshaler].
func (v *Vintage) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*v = UnknownVintage
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		p, err := ParseVintage(s)
		if err != nil {
			return err
		}
		*v = p
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("decant: invalid vintage %s", b)
	}
	p := Vintage(n)
	if !p.Valid() || p == NonVintage {
		return fmt.Errorf("decant: invalid vintage %d", n)
	}
	*v = p
	return nil
}
