// Package testcellar provides cellars for tests in other packages,
// especially lossless-storage tests.
package testcellar

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/simonwistow/decant"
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
func Full() *decant.Cellar {
	c := decant.New()
	must := func(_ any, err error) {
		if err != nil {
			panic(err)
		}
	}
	date := func(y int, m time.Month, d int) *decant.Date { v := decant.NewDate(y, m, d); return &v }
	money := func(minor int64, cur string) *decant.Money { return &decant.Money{Minor: minor, Currency: cur} }

	must(c.AddProducer(decant.Producer{
		ID: "p_all", Name: "Producer " + Awkward, SortName: "Sort, The", Aliases: []string{"Alias; one", `back\slash`, "Ch. Ñ"},
		Country: "France", Website: "https://example.com/?a=1&b=2",
		ExternalIDs: map[string]string{"wikidata": "Q1", "lwin-producer": "00042"},
		Extras:      map[string]string{"invintory:Source Address": Awkward},
	}))
	must(c.AddProducer(decant.Producer{ID: "p_plain", Name: "Plain"}))
	must(c.AddProducer(decant.Producer{ID: "p_lonely", Name: "No Wines Yet"}))

	must(c.AddWine(decant.Wine{
		ID: "w_all", ProducerID: "p_all", Name: "Wine " + Awkward, Vintage: 2015,
		Colour: decant.ColourRed, Style: decant.StyleStill,
		Varietals: []decant.Varietal{{Grape: "Cabernet Sauvignon", Percent: 62.5}, {Grape: "Merlot; really", Percent: 37.5}, {Grape: "Petit (Verdot)"}},
		Origin: decant.Origin{Country: "France", Region: "Bordeaux", Subregion: "Médoc", Appellation: "Margaux",
			Vineyard: "Clos \"X\"", Designation: "Grand Vin", Classification: "Premier Grand Cru Classé"},
		ABV:         13.5,
		DrinkWindow: &decant.YearRange{From: 2025, Until: 2060},
		PeakWindow:  &decant.YearRange{From: 2035, Until: 2050},
		MarketValue: money(123456, "GBP"),
		Ratings: []decant.Rating{
			{Source: "WA", Score: 98, Max: 100, Note: Awkward, Date: date(2018, time.April, 1), Label: "Outstanding"},
			{Source: "me", Label: "Loved"},
		},
		Notes:       "Wine note: " + Awkward,
		ExternalIDs: map[string]string{"lwin": "1012345", "cellartracker": "7654321", "upc": "0012345678905"},
		Extras:      map[string]string{"vinocell:Soil": "Gravel", "cellartracker:Locale": "France, Bordeaux"},
	}))
	must(c.AddWine(decant.Wine{ID: "w_nv", ProducerID: "p_plain", Name: "Brut", Vintage: decant.NonVintage,
		Colour: decant.ColourRose, Style: decant.StyleSparkling, MarketValue: money(4500, "JPY")}))
	must(c.AddWine(decant.Wine{ID: "w_unknown", Name: "Mystery bottle, no producer",
		DrinkWindow: &decant.YearRange{Until: 2030}}))
	must(c.AddWine(decant.Wine{ID: "w_wishlist", ProducerID: "p_plain", Name: "No bottles", Vintage: 2020}))

	must(c.AddBottle(decant.Bottle{
		ID: "b_all", WineID: "w_all", SizeML: decant.Magnum,
		Location: decant.Location{Path: []string{"Cool Room", "Rack; 2", Awkward}, Grid: &decant.Grid{Row: 1, Column: 2, Depth: 3}},
		Purchase: &decant.Purchase{Date: date(2019, time.March, 2), DeliveryDate: date(2019, time.March, 9),
			Price: money(9999, "USD"), Source: "Merchant, Ltd", Address: "1 High St\nTown", OrderNumber: "000123", Note: Awkward},
		AddedOn: date(2019, time.March, 10),
		Removal: &decant.Removal{Date: date(2026, time.November, 22), Reason: decant.RemovalSold, Recipient: "Auction",
			Revenue: money(-500, "EUR"), Note: Awkward},
		Tastings: []decant.Tasting{
			{Date: date(2026, time.November, 22), Note: Awkward, Rating: &decant.Rating{Source: "me", Score: 4.5, Max: 5, Label: "Liked", Note: "n", Date: date(2026, time.November, 23)}},
			{Note: "second, undated"},
		},
		Notes:       Awkward,
		Tags:        []string{"gift", "a;b", ""},
		ExternalIDs: map[string]string{"invintory": "012345", "cellartracker-barcode": "0123456789"},
		Extras:      map[string]string{"invintory:Barcode": "1234567890"},
	}))
	must(c.AddBottle(decant.Bottle{ID: "b_gone", WineID: "w_nv", Removal: &decant.Removal{}}))
	must(c.AddBottle(decant.Bottle{ID: "b_nv1", WineID: "w_nv", SizeML: decant.Half, Location: decant.Location{Path: []string{"Fridge"}}}))
	must(c.AddBottle(decant.Bottle{ID: "b_mystery", WineID: "w_unknown"}))
	must(c.AddBottle(decant.Bottle{ID: "b_nv2", WineID: "w_nv"}))
	return c
}

// Everything returns the IDs of the producer, wine and bottle in [Full] that
// set every field.
func Everything() (producer, wine, bottle string) { return "p_all", "w_all", "b_all" }

// Canonical returns c as indented JSON with each entity list sorted by ID,
// for comparing cellars whose insertion order may legitimately differ.
func Canonical(c *decant.Cellar) string {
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
