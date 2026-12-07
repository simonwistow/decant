package vocab

import (
	"testing"

	"github.com/simonwistow/decant/cellar"
)

func TestLocaleAmount(t *testing.T) {
	for in, want := range map[string]string{
		"48.50": "48.50", "48,50": "48.50", "€38": "38", "12,5": "12.5", "1,250": "1,250",
		"1,250.50": "1,250.50", "1.250,50": "1250.50", "AUD 45.00": "45.00", "": "", "n/a": "",
	} {
		if got := LocaleAmount(in); got != want {
			t.Errorf("LocaleAmount(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestCountryCode(t *testing.T) {
	for in, want := range map[string]string{"NZ": "New Zealand", "fr": "France", " GB ": "United Kingdom", "Spain": "Spain", "ZZ": "ZZ"} {
		if got := CountryCode(in); got != want {
			t.Errorf("CountryCode(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestDayFirstDates(t *testing.T) {
	day := DayFirstDates([]string{"03/04/2025", "28/06/2025"})
	month := DayFirstDates([]string{"03/04/2025", "06/28/2025"})
	for _, tc := range []struct {
		read func(string) (*cellar.Date, bool)
		in   string
		want string
	}{
		{day, "03/04/2025", "2025-04-03"}, {month, "03/04/2025", "2025-03-04"}, {month, "06/28/2025", "2025-06-28"},
		{day, "2025-04-03", "2025-04-03"}, {day, "1700000000", "2023-11-14"}, {day, "3.4.25", "2025-04-03"},
	} {
		d, ok := tc.read(tc.in)
		if !ok || d.String() != tc.want {
			t.Errorf("%s = %v, %v; want %s", tc.in, d, ok, tc.want)
		}
	}
	if _, ok := day("45/45/2025"); ok {
		t.Error("45/45 read")
	}
}
