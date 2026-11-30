package cellar

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseVintage(t *testing.T) {
	ok := map[string]Vintage{
		"2018": 2018, " 1996 ": 1996, "": UnknownVintage,
		"NV": NonVintage, "N.V.": NonVintage, "n/v": NonVintage,
		"Non vintage": NonVintage, "non-vintage": NonVintage,
	}
	for in, want := range ok {
		got, err := ParseVintage(in)
		if err != nil || got != want {
			t.Errorf("ParseVintage(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"1001", "9999", "18", "twenty", "2018.0"} {
		if v, err := ParseVintage(in); err == nil {
			t.Errorf("ParseVintage(%q) = %v; want error", in, v)
		}
	}
}

func TestVintageJSON(t *testing.T) {
	for v, want := range map[Vintage]string{2018: "2018", NonVintage: `"NV"`, UnknownVintage: "null"} {
		b, err := json.Marshal(v)
		if err != nil || string(b) != want {
			t.Errorf("Marshal(%v) = %s, %v; want %s", v, b, err, want)
		}
		var back Vintage
		if err := json.Unmarshal(b, &back); err != nil || back != v {
			t.Errorf("round trip %v: got %v, %v", v, back, err)
		}
	}
	var v Vintage
	for _, bad := range []string{"-1", "1001", `"soon"`, "true"} {
		if err := json.Unmarshal([]byte(bad), &v); err == nil {
			t.Errorf("Unmarshal(%s) succeeded; want error", bad)
		}
	}
	if _, err := json.Marshal(Vintage(5)); err == nil {
		t.Error("Marshal(Vintage(5)) succeeded; want error")
	}
}

func TestParseMoney(t *testing.T) {
	cases := []struct {
		amount, cur string
		minor       int64
		str         string
	}{
		{"55", "usd", 5500, "55.00 USD"},
		{"55.5", "USD", 5550, "55.50 USD"},
		{"55.00", "USD", 5500, "55.00 USD"},
		{"0.05", "GBP", 5, "0.05 GBP"},
		{"1,234.50", "USD", 123450, "1234.50 USD"},
		{"$22.99", "USD", 2299, "22.99 USD"},
		{"£ 9.99", "GBP", 999, "9.99 GBP"},
		{"399.990", "USD", 39999, "399.99 USD"},
		{"-12.10", "EUR", -1210, "-12.10 EUR"},
		{"4500", "JPY", 4500, "4500 JPY"},
		{".5", "", 50, "0.50"},
	}
	for _, c := range cases {
		m, err := ParseMoney(c.amount, c.cur)
		if err != nil || m.Minor != c.minor || m.String() != c.str {
			t.Errorf("ParseMoney(%q,%q) = %+v %q, %v; want %d %q", c.amount, c.cur, m, m.String(), err, c.minor, c.str)
		}
	}
	for _, bad := range []string{"", "12,50", "1,23", "12.345", "abc", "1.2.3", "12,3456.00", "4500.5|JPY"} {
		amount, cur := bad, "USD"
		if bad == "4500.5|JPY" {
			amount, cur = "4500.5", "JPY"
		}
		if m, err := ParseMoney(amount, cur); err == nil {
			t.Errorf("ParseMoney(%q,%q) = %+v; want error", amount, cur, m)
		}
	}
}

func TestMoneyJSON(t *testing.T) {
	m := Money{Minor: 5500, Currency: "USD"}
	b, err := json.Marshal(m)
	if err != nil || string(b) != `{"amount":"55.00","currency":"USD"}` {
		t.Fatalf("Marshal = %s, %v", b, err)
	}
	var back Money
	if err := json.Unmarshal(b, &back); err != nil || back != m {
		t.Fatalf("round trip = %+v, %v", back, err)
	}
	if err := json.Unmarshal([]byte(`{"amount":"oops"}`), &back); err == nil {
		t.Error("bad amount accepted")
	}
}

func TestDate(t *testing.T) {
	d, err := ParseDate("2024-12-15")
	if err != nil || d != NewDate(2024, time.December, 15) {
		t.Fatalf("ParseDate = %v, %v", d, err)
	}
	b, _ := json.Marshal(d)
	if string(b) != `"2024-12-15"` {
		t.Errorf("Marshal = %s", b)
	}
	var back Date
	if err := json.Unmarshal(b, &back); err != nil || back != d {
		t.Errorf("round trip = %v, %v", back, err)
	}
	for _, bad := range []string{"2024-02-30", "15/12/2024", ""} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("ParseDate(%q) succeeded", bad)
		}
	}
	if NewDate(2024, time.February, 30).Valid() {
		t.Error("Feb 30 is valid")
	}
	if _, err := json.Marshal(Date{}); err == nil {
		t.Error("zero Date marshalled")
	}
	if !NewDate(2024, 1, 1).Before(NewDate(2024, 1, 2)) {
		t.Error("Before")
	}
}

func TestParseSize(t *testing.T) {
	ok := map[string]int{
		"750ml": 750, "750mL": 750, "750 ml": 750, "75cl": 750, "750": 750, "0.75": 750, "0,75": 750,
		"375ml": 375, "1500ml": 1500, "1.5L": 1500, "1,5 l": 1500, "1.5": 1500,
		"Magnum": 1500, "MAGNUM 1.5L": 1500, "Double Magnum": 3000, "3L": 3000, "half bottle": 375,
	}
	for in, want := range ok {
		got, err := ParseSize(in)
		if err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "big", "-750ml", "0", "ml"} {
		if got, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) = %d; want error", bad, got)
		}
	}
}
