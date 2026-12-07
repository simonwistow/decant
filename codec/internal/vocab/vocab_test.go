package vocab

import "testing"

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
