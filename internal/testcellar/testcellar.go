// Package testcellar provides cellars for tests in other packages,
// especially lossless-storage tests.
package testcellar

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/simonwistow/decant/cellar"
)

// Awkward is text that breaks naive CSV, list, JSON and SQL handling.
const Awkward = "Quote \" comma, semi; slash \\ newline\nunicode Château Ño 日本 'single' %_ wildcard"

// Full returns a cellar in which the first producer, wine and bottle set
// every field (see [Everything]), plus the edge cases storage must survive:
//
//   - a non-vintage wine and a wine of unknown vintage
//   - a wine with no producer, and a wine with no bottles
//   - a producer with no wines
//   - a bottle removed with no details at all
//   - a magnum, a zero-decimal currency, and negative money
func Full() *cellar.Cellar {
	c := cellar.New()
	must := func(_ any, err error) {
		if err != nil {
			panic(err)
		}
	}
	date := func(y int, m time.Month, d int) *cellar.Date { v := cellar.NewDate(y, m, d); return &v }
	money := func(minor int64, cur string) *cellar.Money { return &cellar.Money{Minor: minor, Currency: cur} }

	must(c.AddProducer(cellar.Producer{
		ID: "p_all", Name: "Producer " + Awkward, SortName: "Sort, The", Aliases: []string{"Alias; one", `back\slash`, "Ch. Ñ"},
		Country: "France", Website: "https://example.com/?a=1&b=2",
		ExternalIDs: map[string]string{"wikidata": "Q1", "lwin-producer": "00042"},
		Extras:      map[string]string{"invintory:Source Address": Awkward},
	}))
	must(c.AddProducer(cellar.Producer{ID: "p_plain", Name: "Plain"}))
	must(c.AddProducer(cellar.Producer{ID: "p_lonely", Name: "No Wines Yet"}))

	must(c.AddWine(cellar.Wine{
		ID: "w_all", ProducerID: "p_all", Name: "Wine " + Awkward, Vintage: 2015,
		Colour: cellar.ColourRed, Style: cellar.StyleStill,
		Varietals: []cellar.Varietal{{Grape: "Cabernet Sauvignon", Percent: 62.5}, {Grape: "Merlot; really", Percent: 37.5}, {Grape: "Petit (Verdot)"}},
		Origin: cellar.Origin{Country: "France", Region: "Bordeaux", Subregion: "Médoc", Appellation: "Margaux",
			Vineyard: "Clos \"X\"", Designation: "Grand Vin", Classification: "Premier Grand Cru Classé"},
		ABV:         13.5,
		DrinkWindow: &cellar.YearRange{From: 2025, Until: 2060},
		PeakWindow:  &cellar.YearRange{From: 2035, Until: 2050},
		MarketValue: money(123456, "GBP"),
		Ratings: []cellar.Rating{
			{Source: "WA", Score: 98, Max: 100, Note: Awkward, Date: date(2018, time.April, 1), Label: "Outstanding"},
			{Source: "me", Label: "Loved"},
		},
		Notes:       "Wine note: " + Awkward,
		ExternalIDs: map[string]string{"lwin": "1012345", "cellartracker": "7654321", "upc": "0012345678905"},
		Extras:      map[string]string{"vinocell:Soil": "Gravel", "cellartracker:Locale": "France, Bordeaux"},
	}))
	must(c.AddWine(cellar.Wine{ID: "w_nv", ProducerID: "p_plain", Name: "Brut", Vintage: cellar.NonVintage,
		Colour: cellar.ColourRose, Style: cellar.StyleSparkling, MarketValue: money(4500, "JPY")}))
	must(c.AddWine(cellar.Wine{ID: "w_unknown", Name: "Mystery bottle, no producer",
		DrinkWindow: &cellar.YearRange{Until: 2030}}))
	must(c.AddWine(cellar.Wine{ID: "w_wishlist", ProducerID: "p_plain", Name: "No bottles", Vintage: 2020}))

	must(c.AddBottle(cellar.Bottle{
		ID: "b_all", WineID: "w_all", SizeML: cellar.Magnum,
		Location: cellar.Location{Path: []string{"Cool Room", "Rack; 2", Awkward}, Grid: &cellar.Grid{Row: 1, Column: 2, Depth: 3}},
		Purchase: &cellar.Purchase{Date: date(2019, time.March, 2), DeliveryDate: date(2019, time.March, 9),
			Price: money(9999, "USD"), Source: "Merchant, Ltd", Address: "1 High St\nTown", OrderNumber: "000123", Note: Awkward},
		AddedOn: date(2019, time.March, 10),
		Removal: &cellar.Removal{Date: date(2026, time.November, 22), Reason: cellar.RemovalSold, Recipient: "Auction",
			Revenue: money(-500, "EUR"), Note: Awkward},
		Tastings: []cellar.Tasting{
			{Date: date(2026, time.November, 22), Note: Awkward, Rating: &cellar.Rating{Source: "me", Score: 4.5, Max: 5, Label: "Liked", Note: "n", Date: date(2026, time.November, 23)}},
			{Note: "second, undated"},
		},
		Notes:       Awkward,
		Tags:        []string{"gift", "a;b", ""},
		ExternalIDs: map[string]string{"invintory": "012345", "cellartracker-barcode": "0123456789"},
		Extras:      map[string]string{"invintory:Barcode": "1234567890"},
	}))
	must(c.AddBottle(cellar.Bottle{ID: "b_gone", WineID: "w_nv", Removal: &cellar.Removal{}}))
	must(c.AddBottle(cellar.Bottle{ID: "b_nv1", WineID: "w_nv", SizeML: cellar.Half, Location: cellar.Location{Path: []string{"Fridge"}}}))
	must(c.AddBottle(cellar.Bottle{ID: "b_mystery", WineID: "w_unknown"}))
	must(c.AddBottle(cellar.Bottle{ID: "b_nv2", WineID: "w_nv"}))
	return c
}

// Everything returns the IDs of the producer, wine and bottle in [Full] that
// set every field.
func Everything() (producer, wine, bottle string) { return "p_all", "w_all", "b_all" }

// Canonical returns c as indented JSON with each entity list sorted by ID,
// for comparing cellars whose insertion order may legitimately differ.
func Canonical(c *cellar.Cellar) string {
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	var m map[string][]map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		panic(err)
	}
	for _, list := range m {
		sort.Slice(list, func(i, j int) bool { return list[i]["id"].(string) < list[j]["id"].(string) })
	}
	out, _ := json.MarshalIndent(m, "", "  ")
	return string(out)
}
