package estimate

import (
	"testing"

	"github.com/simonwistow/decant/cellar"
)

func TestFor(t *testing.T) {
	cases := []struct {
		name   string
		w      cellar.Wine
		bought int
		want   cellar.YearRange
		basis  string
		ok     bool
	}{
		{"barolo by appellation", cellar.Wine{Vintage: 2015, Colour: cellar.ColourRed, Origin: cellar.Origin{Appellation: "Barolo DOCG"}}, 0,
			cellar.YearRange{From: 2021, Until: 2040}, "appellation: barolo", true},
		{"grape beats colour", cellar.Wine{Vintage: 2020, Colour: cellar.ColourWhite, Varietals: []cellar.Varietal{{Grape: "Riesling"}}}, 0,
			cellar.YearRange{From: 2022, Until: 2035}, "grape: riesling", true},
		{"NV sparkling uses purchase year", cellar.Wine{Vintage: cellar.NonVintage, Style: cellar.StyleSparkling}, 2024,
			cellar.YearRange{From: 2024, Until: 2027}, "style: non-vintage sparkling", true},
		{"NV with no purchase year", cellar.Wine{Vintage: cellar.NonVintage, Style: cellar.StyleSparkling}, 0, cellar.YearRange{}, "", false},
		{"rosé", cellar.Wine{Vintage: 2025, Colour: cellar.ColourRose, Varietals: []cellar.Varietal{{Grape: "Pinot Noir"}}}, 0,
			cellar.YearRange{From: 2025, Until: 2027}, "colour: rosé", true},
		{"vintage port", cellar.Wine{Vintage: 2011, Style: cellar.StyleFortified, Name: "Vintage Port"}, 0,
			cellar.YearRange{From: 2021, Until: 2051}, "style: vintage port", true},
		{"unknown grape falls back to colour", cellar.Wine{Vintage: 2019, Colour: cellar.ColourRed, Varietals: []cellar.Varietal{{Grape: "Kadarka"}}}, 0,
			cellar.YearRange{From: 2020, Until: 2025}, "colour: red", true},
		{"nothing to go on", cellar.Wine{Vintage: 2019}, 0, cellar.YearRange{}, "", false},
	}
	for _, c := range cases {
		got, ok := For(&c.w, c.bought)
		if ok != c.ok || got.YearRange != c.want || got.Basis != c.basis {
			t.Errorf("%s: got %+v %v; want %+v %q %v", c.name, got, ok, c.want, c.basis, c.ok)
		}
	}
}

func TestReadinessPrefersOwnWindow(t *testing.T) {
	w := cellar.Wine{Vintage: 2015, Colour: cellar.ColourRed, DrinkWindow: &cellar.YearRange{From: 2030, Until: 2040}}
	if r, est, _ := Readiness(&w, 0, 2026); r != cellar.Hold || est {
		t.Errorf("own window: %s %v", r, est)
	}
	w.DrinkWindow = nil
	if r, est, basis := Readiness(&w, 0, 2026); r != cellar.PastPrime || !est || basis != "colour: red" {
		t.Errorf("estimate: %s %v %s", r, est, basis)
	}
	if r, _, _ := Readiness(&cellar.Wine{}, 0, 2026); r != cellar.ReadinessUnknown {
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
