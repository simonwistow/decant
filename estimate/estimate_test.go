package estimate

import (
	"testing"

	"github.com/simonwistow/decant"
)

func TestFor(t *testing.T) {
	cases := []struct {
		name   string
		w      decant.Wine
		bought int
		want   decant.YearRange
		basis  string
		ok     bool
	}{
		{"barolo by appellation", decant.Wine{Vintage: 2015, Colour: decant.ColourRed, Origin: decant.Origin{Appellation: "Barolo DOCG"}}, 0,
			decant.YearRange{From: 2021, Until: 2040}, "appellation: barolo", true},
		{"grape beats colour", decant.Wine{Vintage: 2020, Colour: decant.ColourWhite, Varietals: []decant.Varietal{{Grape: "Riesling"}}}, 0,
			decant.YearRange{From: 2022, Until: 2035}, "grape: riesling", true},
		{"NV sparkling uses purchase year", decant.Wine{Vintage: decant.NonVintage, Style: decant.StyleSparkling}, 2024,
			decant.YearRange{From: 2024, Until: 2027}, "style: non-vintage sparkling", true},
		{"NV with no purchase year", decant.Wine{Vintage: decant.NonVintage, Style: decant.StyleSparkling}, 0, decant.YearRange{}, "", false},
		{"rosé", decant.Wine{Vintage: 2025, Colour: decant.ColourRose, Varietals: []decant.Varietal{{Grape: "Pinot Noir"}}}, 0,
			decant.YearRange{From: 2025, Until: 2027}, "colour: rosé", true},
		{"vintage port", decant.Wine{Vintage: 2011, Style: decant.StyleFortified, Name: "Vintage Port"}, 0,
			decant.YearRange{From: 2021, Until: 2051}, "style: vintage port", true},
		{"unknown grape falls back to colour", decant.Wine{Vintage: 2019, Colour: decant.ColourRed, Varietals: []decant.Varietal{{Grape: "Kadarka"}}}, 0,
			decant.YearRange{From: 2020, Until: 2025}, "colour: red", true},
		{"nothing to go on", decant.Wine{Vintage: 2019}, 0, decant.YearRange{}, "", false},
	}
	for _, c := range cases {
		got, ok := For(&c.w, c.bought)
		if ok != c.ok || got.YearRange != c.want || got.Basis != c.basis {
			t.Errorf("%s: got %+v %v; want %+v %q %v", c.name, got, ok, c.want, c.basis, c.ok)
		}
	}
}

func TestReadinessPrefersOwnWindow(t *testing.T) {
	w := decant.Wine{Vintage: 2015, Colour: decant.ColourRed, DrinkWindow: &decant.YearRange{From: 2030, Until: 2040}}
	if r, est, _ := Readiness(&w, 0, 2026); r != decant.Hold || est {
		t.Errorf("own window: %s %v", r, est)
	}
	w.DrinkWindow = nil
	if r, est, basis := Readiness(&w, 0, 2026); r != decant.PastPrime || !est || basis != "colour: red" {
		t.Errorf("estimate: %s %v %s", r, est, basis)
	}
	if r, _, _ := Readiness(&decant.Wine{}, 0, 2026); r != decant.ReadinessUnknown {
		t.Errorf("no basis: %s", r)
	}
}

// Every grape an appellation points to must have a rule.
func TestAppellationGrapesHaveRules(t *testing.T) {
	for app, g := range appellations {
		if _, ok := grapes[g]; !ok {
			t.Errorf("%s -> %s has no grape rule", app, g)
		}
	}
}
