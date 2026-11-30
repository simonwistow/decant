package cellar

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

// sample builds a small cellar with fixed IDs. It covers a non-vintage wine,
// a magnum, a blend, a removed bottle with and without a reason, and two
// bottles of one wine in different places.
func sample(t *testing.T) *Cellar {
	t.Helper()
	c := New()
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	d := func(y int, m time.Month, day int) *Date { v := NewDate(y, m, day); return &v }
	usd := func(minor int64) *Money { return &Money{Minor: minor, Currency: "USD"} }

	must(c.AddProducer(Producer{ID: "p_exemple", Name: "Domaine Exemple", Country: "France"}))
	must(c.AddProducer(Producer{ID: "p_veuve", Name: "Maison Fictive", SortName: "Fictive, Maison"}))
	must(c.AddWine(Wine{
		ID: "w_riesling18", ProducerID: "p_exemple", Name: "Riesling", Vintage: 2018,
		Colour: ColourWhite, Style: StyleStill, ABV: 13,
		Varietals:   []Varietal{{Grape: "Riesling"}},
		Origin:      Origin{Country: "France", Region: "Alsace"},
		DrinkWindow: &YearRange{From: 2021, Until: 2027},
		MarketValue: usd(5500),
	}))
	must(c.AddWine(Wine{
		ID: "w_brut", ProducerID: "p_veuve", Name: "Brut Réserve Spéciale", Vintage: NonVintage,
		Colour: ColourWhite, Style: StyleSparkling,
		Varietals:   []Varietal{{Grape: "Pinot Noir", Percent: 50}, {Grape: "Chardonnay", Percent: 30}, {Grape: "Pinot Meunier", Percent: 20}},
		Origin:      Origin{Country: "France", Region: "Champagne", Appellation: "Champagne"},
		Ratings:     []Rating{{Source: "CT", Score: 89.5, Max: 100}},
		ExternalIDs: map[string]string{"cellartracker": "7654321"},
	}))
	must(c.AddBottle(Bottle{
		ID: "b_1", WineID: "w_riesling18",
		Location:    Location{Path: []string{"Cool Room", "Top"}},
		Purchase:    &Purchase{Date: d(2024, time.July, 13), Price: usd(4800), Source: "Total Wine"},
		ExternalIDs: map[string]string{"invintory": "012345"},
	}))
	must(c.AddBottle(Bottle{ID: "b_2", WineID: "w_riesling18", Location: Location{Path: []string{"Tall Fridge"}}}))
	must(c.AddBottle(Bottle{ID: "b_3", WineID: "w_brut", SizeML: Magnum, Location: Location{Path: []string{"Cellar"}, Grid: &Grid{Row: 1, Column: 3}}}))
	must(c.AddBottle(Bottle{
		ID: "b_4", WineID: "w_brut",
		Removal:  &Removal{Date: d(2026, time.November, 22), Reason: RemovalDrunk, Note: "With pasta"},
		Tastings: []Tasting{{Date: d(2026, time.November, 22), Note: "Brioche", Rating: &Rating{Source: "me", Label: "Loved"}}},
	}))
	must(c.AddBottle(Bottle{ID: "b_5", WineID: "w_brut", Removal: &Removal{}}))
	return c
}

func TestJSONGolden(t *testing.T) {
	got, err := json.MarshalIndent(sample(t), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "cellar.json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("JSON differs from %s; run go test -update and review the diff.\n%s", path, got)
	}

	// Decoding the golden file and encoding it again must reproduce it exactly.
	var back Cellar
	if err := json.Unmarshal(want, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.MarshalIndent(&back, "", "  ")
	if !bytes.Equal(append(again, '\n'), want) {
		t.Errorf("round trip changed the JSON:\n%s", again)
	}
}

func TestUnmarshalRejectsBadReferences(t *testing.T) {
	cases := map[string]string{
		"unknown wine":     `{"producers":[],"wines":[],"bottles":[{"id":"b","wineId":"w","sizeMl":750}]}`,
		"unknown producer": `{"producers":[],"wines":[{"id":"w","producerId":"p","name":"X","vintage":null}],"bottles":[]}`,
		"duplicate id":     `{"producers":[{"id":"x","name":"A"}],"wines":[{"id":"x","name":"B","vintage":null}],"bottles":[]}`,
		"missing id":       `{"producers":[{"name":"A"}],"wines":[],"bottles":[]}`,
		"missing size":     `{"producers":[],"wines":[{"id":"w","name":"B","vintage":null}],"bottles":[{"id":"b","wineId":"w"}]}`,
		"unknown field":    `{"producers":[{"id":"x","name":"A","colour":"red"}],"wines":[],"bottles":[]}`,
		"bad reason":       `{"producers":[],"wines":[{"id":"w","name":"B","vintage":null}],"bottles":[{"id":"b","wineId":"w","sizeMl":750,"removal":{"reason":"smashed"}}]}`,
	}
	for name, in := range cases {
		c := sample(t)
		before, _ := json.Marshal(c)
		if err := json.Unmarshal([]byte(in), c); err == nil {
			t.Errorf("%s: accepted", name)
		}
		after, _ := json.Marshal(c)
		if !bytes.Equal(before, after) {
			t.Errorf("%s: failed unmarshal modified the cellar", name)
		}
	}
}

func TestAddAssignsIDsAndDefaults(t *testing.T) {
	c := New()
	p, err := c.AddProducer(Producer{Name: "Hillside"})
	if err != nil || !strings.HasPrefix(p.ID, "p_") {
		t.Fatalf("AddProducer = %+v, %v", p, err)
	}
	w, err := c.AddWine(Wine{ProducerID: p.ID, Name: "Syrah", Vintage: 2018})
	if err != nil || !strings.HasPrefix(w.ID, "w_") {
		t.Fatalf("AddWine = %+v, %v", w, err)
	}
	b, err := c.AddBottle(Bottle{WineID: w.ID})
	if err != nil || !strings.HasPrefix(b.ID, "b_") || b.SizeML != Standard {
		t.Fatalf("AddBottle = %+v, %v", b, err)
	}
	if c.Bottle(b.ID) != b || c.Wine(w.ID) != w || c.Producer(p.ID) != p {
		t.Error("getters don't return the stored entities")
	}
}

func TestAddValidation(t *testing.T) {
	c := sample(t)
	cases := []struct {
		name string
		err  error
		add  func() error
	}{
		{"producer without name", ErrInvalid, func() error { _, e := c.AddProducer(Producer{Name: "  "}); return e }},
		{"duplicate producer ID", ErrDuplicateID, func() error { _, e := c.AddProducer(Producer{ID: "p_exemple", Name: "X"}); return e }},
		{"ID used by another kind", ErrDuplicateID, func() error { _, e := c.AddProducer(Producer{ID: "b_1", Name: "X"}); return e }},
		{"wine without name", ErrInvalid, func() error { _, e := c.AddWine(Wine{}); return e }},
		{"wine with unknown producer", ErrNotFound, func() error { _, e := c.AddWine(Wine{Name: "X", ProducerID: "nope"}); return e }},
		{"bad vintage", ErrInvalid, func() error { _, e := c.AddWine(Wine{Name: "X", Vintage: 1001}); return e }},
		{"bad colour", ErrInvalid, func() error { _, e := c.AddWine(Wine{Name: "X", Colour: "blue"}); return e }},
		{"bad style", ErrInvalid, func() error { _, e := c.AddWine(Wine{Name: "X", Style: "fizzy"}); return e }},
		{"bad ABV", ErrInvalid, func() error { _, e := c.AddWine(Wine{Name: "X", ABV: 140}); return e }},
		{"bad varietal", ErrInvalid, func() error { _, e := c.AddWine(Wine{Name: "X", Varietals: []Varietal{{Grape: ""}}}); return e }},
		{"backwards window", ErrInvalid, func() error {
			_, e := c.AddWine(Wine{Name: "X", DrinkWindow: &YearRange{From: 2030, Until: 2020}})
			return e
		}},
		{"bottle with unknown wine", ErrNotFound, func() error { _, e := c.AddBottle(Bottle{WineID: "nope"}); return e }},
		{"negative size", ErrInvalid, func() error { _, e := c.AddBottle(Bottle{WineID: "w_brut", SizeML: -1}); return e }},
		{"bad removal reason", ErrInvalid, func() error {
			_, e := c.AddBottle(Bottle{WineID: "w_brut", Removal: &Removal{Reason: "smashed"}})
			return e
		}},
	}
	for _, tc := range cases {
		before := len(c.Producers()) + len(c.Wines()) + len(c.Bottles())
		err := tc.add()
		if !errors.Is(err, tc.err) {
			t.Errorf("%s: err = %v; want %v", tc.name, err, tc.err)
		}
		if after := len(c.Producers()) + len(c.Wines()) + len(c.Bottles()); after != before {
			t.Errorf("%s: failed add changed the cellar", tc.name)
		}
	}
}

func TestAddBottles(t *testing.T) {
	c := sample(t)
	tmpl := Bottle{WineID: "w_riesling18", Location: Location{Path: []string{"Cool Room"}}, Tags: []string{"gift"}}
	bs, err := c.AddBottles(tmpl, 3)
	if err != nil || len(bs) != 3 {
		t.Fatalf("AddBottles = %d, %v", len(bs), err)
	}
	ids := map[string]bool{}
	for _, b := range bs {
		ids[b.ID] = true
	}
	if len(ids) != 3 {
		t.Error("copies share an ID")
	}
	// Copies must not share slices with each other or with the template.
	bs[0].Location.Path[0] = "Garage"
	bs[0].Tags[0] = "mine"
	if bs[1].Location.Path[0] != "Cool Room" || tmpl.Location.Path[0] != "Cool Room" || bs[1].Tags[0] != "gift" {
		t.Error("copies share storage")
	}
	if got := len(c.BottlesOf("w_riesling18")); got != 5 {
		t.Errorf("BottlesOf = %d; want 5", got)
	}

	before := len(c.Bottles())
	if _, err := c.AddBottles(Bottle{WineID: "nope"}, 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown wine: %v", err)
	}
	if _, err := c.AddBottles(tmpl, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("zero quantity: %v", err)
	}
	if _, err := c.AddBottles(Bottle{ID: "x", WineID: "w_brut"}, 2); !errors.Is(err, ErrInvalid) {
		t.Errorf("preset ID: %v", err)
	}
	if len(c.Bottles()) != before {
		t.Error("failed AddBottles left bottles behind")
	}
}

func TestAddCopiesInput(t *testing.T) {
	c := New()
	w, _ := c.AddWine(Wine{Name: "X", ExternalIDs: map[string]string{"lwin": "1"}})
	in := Bottle{WineID: w.ID, Removal: &Removal{Note: "a"}}
	b, _ := c.AddBottle(in)
	in.Removal.Note = "changed"
	if b.Removal.Note != "a" {
		t.Error("stored bottle shares its Removal with the caller")
	}
}

func TestRemoveAndRestore(t *testing.T) {
	c := sample(t)
	if got := len(c.InCellar()); got != 3 {
		t.Fatalf("InCellar = %d; want 3", got)
	}
	// No reason, no details: allowed.
	if err := c.RemoveBottle("b_2", nil); err != nil {
		t.Fatal(err)
	}
	if c.Bottle("b_2").InCellar() || len(c.InCellar()) != 2 {
		t.Error("bottle still in cellar after removal")
	}
	if len(c.Bottles()) != 5 {
		t.Error("removal erased the bottle")
	}
	if err := c.RemoveBottle("b_2", nil); !errors.Is(err, ErrAlreadyRemoved) {
		t.Errorf("second removal: %v", err)
	}
	gift := &Removal{Reason: RemovalGifted, Recipient: "Dad"}
	if err := c.RemoveBottle("b_1", gift); err != nil {
		t.Fatal(err)
	}
	gift.Recipient = "changed"
	if c.Bottle("b_1").Removal.Recipient != "Dad" {
		t.Error("removal shares storage with the caller")
	}
	if err := c.RemoveBottle("b_3", &Removal{Reason: "smashed"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad reason: %v", err)
	}
	if !c.Bottle("b_3").InCellar() {
		t.Error("failed removal removed the bottle")
	}
	if err := c.RemoveBottle("nope", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown bottle: %v", err)
	}

	if err := c.RestoreBottle("b_2"); err != nil || !c.Bottle("b_2").InCellar() {
		t.Errorf("restore: %v", err)
	}
	if err := c.RestoreBottle("b_2"); !errors.Is(err, ErrNotRemoved) {
		t.Errorf("restore in-cellar bottle: %v", err)
	}
	if err := c.RestoreBottle("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("restore unknown: %v", err)
	}
}

func TestDelete(t *testing.T) {
	c := sample(t)
	if err := c.DeleteWine("w_brut"); !errors.Is(err, ErrInUse) {
		t.Errorf("delete wine with bottles: %v", err)
	}
	if err := c.DeleteProducer("p_veuve"); !errors.Is(err, ErrInUse) {
		t.Errorf("delete producer with wines: %v", err)
	}
	for _, id := range []string{"b_3", "b_4", "b_5"} {
		if err := c.DeleteBottle(id); err != nil {
			t.Fatal(err)
		}
	}
	if c.Bottle("b_3") != nil || len(c.Bottles()) != 2 {
		t.Error("bottle not deleted")
	}
	if err := c.DeleteWine("w_brut"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteProducer("p_veuve"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"bottle":   c.DeleteBottle("b_3"),
		"wine":     c.DeleteWine("w_brut"),
		"producer": c.DeleteProducer("p_veuve"),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("delete missing %s: %v", name, err)
		}
	}
	// Deleted IDs can be reused, and order is preserved for the rest.
	if _, err := c.AddProducer(Producer{ID: "p_veuve", Name: "Maison Fictive"}); err != nil {
		t.Error(err)
	}
	var ids []string
	for _, b := range c.Bottles() {
		ids = append(ids, b.ID)
	}
	if strings.Join(ids, ",") != "b_1,b_2" {
		t.Errorf("order = %v", ids)
	}
}

func TestQueries(t *testing.T) {
	c := sample(t)
	if got := len(c.WinesBy("p_veuve")); got != 1 {
		t.Errorf("WinesBy = %d", got)
	}
	if got := len(c.BottlesOf("w_brut")); got != 3 {
		t.Errorf("BottlesOf = %d", got)
	}
	if c.Wine("nope") != nil || c.Bottle("nope") != nil || c.Producer("nope") != nil {
		t.Error("getter found a missing ID")
	}
}

func TestValidateCatchesInPlaceEdits(t *testing.T) {
	c := sample(t)
	if err := c.Validate(); err != nil {
		t.Fatalf("sample invalid: %v", err)
	}
	c.Bottle("b_1").WineID = "nope"
	c.Wine("w_brut").Colour = "blue"
	c.Producer("p_exemple").ID = "p_renamed"
	err := c.Validate()
	if !errors.Is(err, ErrNotFound) || !errors.Is(err, ErrInvalid) {
		t.Fatalf("Validate = %v", err)
	}
	for _, want := range []string{`wine "nope"`, `colour "blue"`, `changed its ID`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Validate error lacks %q: %v", want, err)
		}
	}
}

func TestZeroCellarUsable(t *testing.T) {
	var c Cellar
	if _, err := c.AddWine(Wine{Name: "X"}); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(&Cellar{})
	if err != nil || string(b) != `{"producers":[],"wines":[],"bottles":[]}` {
		t.Errorf("empty cellar JSON = %s, %v", b, err)
	}
}

// TestAddDeepCopiesEverything fills every reference-typed field, adds the
// entity, then scribbles over the caller's copy. The stored entity must not
// change. It guards clone.go against fields added later and forgotten.
func TestAddDeepCopiesEverything(t *testing.T) {
	d := func() *Date { v := NewDate(2020, 1, 2); return &v }
	m := func() *Money { return &Money{Minor: 100, Currency: "USD"} }
	r := func() Rating { return Rating{Source: "me", Score: 90, Max: 100, Date: d()} }

	c := New()
	p := Producer{Name: "P", Aliases: []string{"a"}, ExternalIDs: map[string]string{"k": "v"}, Extras: map[string]string{"k": "v"}}
	sp, _ := c.AddProducer(p)
	w := Wine{Name: "W", ProducerID: sp.ID, Varietals: []Varietal{{Grape: "g"}},
		DrinkWindow: &YearRange{From: 1, Until: 2}, PeakWindow: &YearRange{From: 1, Until: 2},
		MarketValue: m(), Ratings: []Rating{r()},
		ExternalIDs: map[string]string{"k": "v"}, Extras: map[string]string{"k": "v"}}
	sw, _ := c.AddWine(w)
	rr := r()
	b := Bottle{WineID: sw.ID,
		Location: Location{Path: []string{"a"}, Grid: &Grid{Row: 1}},
		Purchase: &Purchase{Date: d(), DeliveryDate: d(), Price: m()},
		AddedOn:  d(),
		Removal:  &Removal{Date: d(), Revenue: m()},
		Tastings: []Tasting{{Date: d(), Rating: &rr}},
		Tags:     []string{"t"}, ExternalIDs: map[string]string{"k": "v"}, Extras: map[string]string{"k": "v"}}
	if _, err := c.AddBottle(b); err != nil {
		t.Fatal(err)
	}

	before, _ := json.Marshal(c)

	p.Aliases[0] = "x"
	p.ExternalIDs["k"] = "x"
	p.Extras["k"] = "x"
	w.Varietals[0].Grape = "x"
	w.DrinkWindow.From = 9
	w.PeakWindow.From = 9
	w.MarketValue.Minor = 9
	w.Ratings[0].Score = 9
	w.Ratings[0].Date.Day = 9
	w.ExternalIDs["k"] = "x"
	w.Extras["k"] = "x"
	b.Location.Path[0] = "x"
	b.Location.Grid.Row = 9
	b.Purchase.Date.Day = 9
	b.Purchase.DeliveryDate.Day = 9
	b.Purchase.Price.Minor = 9
	b.AddedOn.Day = 9
	b.Removal.Date.Day = 9
	b.Removal.Revenue.Minor = 9
	b.Tastings[0].Date.Day = 9
	b.Tastings[0].Rating.Score = 9
	b.Tastings[0].Rating.Date.Day = 9
	b.Tags[0] = "x"
	b.ExternalIDs["k"] = "x"
	b.Extras["k"] = "x"

	after, _ := json.Marshal(c)
	if !bytes.Equal(before, after) {
		t.Errorf("stored entities changed with the caller's copy:\nbefore %s\nafter  %s", before, after)
	}
}
