// Package estimate guesses a drinking window for a wine that has none.
//
// The rules are decant's own: broad, conservative ranges by style, colour,
// grape and a few well-known appellations, consistent with widely
// published ageing guidance but not copied from any one chart. They are
// for "is this probably ready?", not for fine wine that deserves a critic's
// window. Every result says it is an estimate and which rule produced it.
package estimate

import (
	"sort"
	"strings"

	"github.com/simonwistow/decant/cellar"
)

// Window is an estimated drinking window.
type Window struct {
	cellar.YearRange
	// Basis names the rule used, e.g. "grape: nebbiolo" or "style: rosé".
	Basis string
}

// rule gives a window as years after the base year (the vintage, or for
// non-vintage wines the year the bottle was bought or added).
type rule struct {
	from, until int
}

var (
	grapes = map[string]rule{
		"nebbiolo": {6, 25}, "cabernet sauvignon": {4, 15}, "syrah": {3, 12}, "shiraz": {3, 12},
		"syrah/shiraz": {3, 12}, "sangiovese": {3, 12}, "tempranillo": {3, 12}, "merlot": {3, 10},
		"pinot noir": {2, 10}, "malbec": {2, 8}, "grenache": {2, 8}, "garnacha": {2, 8}, "mourvèdre": {3, 12},
		"aglianico": {5, 20}, "touriga nacional": {3, 12}, "zinfandel": {1, 6}, "primitivo": {1, 6},
		"gamay": {0, 4}, "barbera": {1, 6}, "dolcetto": {0, 3}, "carignan": {2, 8}, "cabernet franc": {2, 10},
		"riesling": {2, 15}, "chenin blanc": {2, 12}, "chardonnay": {1, 6}, "sémillon": {2, 10},
		"sauvignon blanc": {0, 3}, "pinot grigio": {0, 2}, "pinot gris": {0, 4}, "albariño": {0, 3},
		"grüner veltliner": {0, 5}, "viognier": {0, 3}, "gewürztraminer": {0, 5}, "muscadet": {0, 3},
		"melon de bourgogne": {0, 3}, "vermentino": {0, 3}, "glera": {0, 2},
	}
	// appellations imply a grape or a style where the grape is often omitted.
	appellations = map[string]string{
		"barolo": "nebbiolo", "barbaresco": "nebbiolo", "chianti": "sangiovese", "brunello di montalcino": "sangiovese",
		"rioja": "tempranillo", "ribera del duero": "tempranillo", "chablis": "chardonnay", "sancerre": "sauvignon blanc",
		"vouvray": "chenin blanc", "beaujolais": "gamay", "prosecco": "glera",
	}
)

// appellationOrder fixes the order appellations are tried in, so results
// don't depend on map iteration.
var appellationOrder = func() []string {
	keys := make([]string, 0, len(appellations))
	for k := range appellations {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}()

// For returns an estimated window for w. bought is the year a non-vintage
// bottle was acquired (0 if unknown, which gives no estimate for NV wines).
// ok is false when no rule applies.
func For(w *cellar.Wine, bought int) (Window, bool) {
	base, vintage := w.Vintage.Year()
	if !vintage {
		if bought == 0 {
			return Window{}, false
		}
		base = bought
	}
	r, basis, found := pick(w, vintage)
	if !found {
		return Window{}, false
	}
	return Window{YearRange: cellar.YearRange{From: base + r.from, Until: base + r.until}, Basis: basis}, true
}

func pick(w *cellar.Wine, vintage bool) (rule, string, bool) {
	// Styles first: they dominate ageing more than grape does.
	switch w.Style {
	case cellar.StyleSparkling:
		if vintage {
			return rule{3, 15}, "style: vintage sparkling", true
		}
		return rule{0, 3}, "style: non-vintage sparkling", true
	case cellar.StyleFortified:
		if vintage && strings.Contains(strings.ToLower(w.Name), "vintage port") {
			return rule{10, 40}, "style: vintage port", true
		}
		return rule{0, 10}, "style: fortified", true
	case cellar.StyleDessert:
		return rule{3, 25}, "style: dessert", true
	}
	if w.Colour == cellar.ColourRose {
		return rule{0, 2}, "colour: rosé", true
	}
	if len(w.Varietals) > 0 {
		g := strings.ToLower(strings.TrimSpace(w.Varietals[0].Grape))
		if r, ok := grapes[g]; ok {
			return r, "grape: " + g, true
		}
	}
	for _, place := range []string{w.Origin.Appellation, w.Origin.Subregion, w.Origin.Region, w.Name} {
		lower := strings.ToLower(place)
		for _, app := range appellationOrder {
			if strings.Contains(lower, app) {
				return grapes[appellations[app]], "appellation: " + app, true
			}
		}
	}
	switch w.Colour {
	case cellar.ColourRed:
		return rule{1, 6}, "colour: red", true
	case cellar.ColourWhite:
		return rule{0, 4}, "colour: white", true
	case cellar.ColourOrange:
		return rule{0, 5}, "colour: orange", true
	}
	return rule{}, "", false
}

// Readiness reports a wine's readiness in year from its own windows when it
// has them, or from an estimate. estimated says which was used.
func Readiness(w *cellar.Wine, bought, year int) (r cellar.Readiness, estimated bool, basis string) {
	if r := w.Readiness(year); r != cellar.ReadinessUnknown {
		return r, false, ""
	}
	est, ok := For(w, bought)
	if !ok {
		return cellar.ReadinessUnknown, false, ""
	}
	return cellar.ReadinessIn(&est.YearRange, nil, year), true, est.Basis
}
