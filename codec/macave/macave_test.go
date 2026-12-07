package macave

import (
	"fmt"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

var all = []string{"export-de.csv", "export-en.csv", "export-fr.csv"}

func decode(t *testing.T, names ...string) (*cellar.Cellar, *codec.Report) {
	t.Helper()
	c, rep, err := Codec{}.Decode(codectest.Files(t, "testdata", names...))
	if err != nil {
		t.Fatal(err)
	}
	return c, rep
}

func wineNamed(c *cellar.Cellar, name string) *cellar.Wine {
	for _, w := range c.Wines() {
		if w.Name == name {
			return w
		}
	}
	return nil
}

func TestDecodeGolden(t *testing.T) {
	c, rep := decode(t, all...)
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, rep := decode(t, all...)
	r := wineNamed(c, "Riesling Kabinett")
	if r == nil || r.Colour != cellar.ColourWhite || r.Style != cellar.StyleStill || r.Origin.Country != "Germany" ||
		r.Origin.Appellation != "" || r.ABV != 8.5 || r.Ratings[0] != (cellar.Rating{Source: "me", Score: 4.5, Max: 5}) ||
		r.Notes != "Schön\nfrisch" || r.MarketValue.Minor != 1500 || r.Extras[Name+":Cellaring"] != "5 Jahre" ||
		r.Extras[Name+":Photo"] == "" || len(r.Varietals) != 1 || r.Varietals[0] != (cellar.Varietal{Grape: "Riesling", Percent: 100}) {
		t.Errorf("Riesling = %+v", r)
	}
	held, drunk := 0, 0
	for _, b := range c.BottlesOf(r.ID) {
		if b.InCellar() {
			held++
			if b.Location.Path[0] != "Keller Regal 2" || b.Purchase.Price.Minor != 1250 || b.Purchase.Price.Currency != "EUR" ||
				b.AddedOn.String() != "2026-09-24" {
				t.Errorf("held = %+v", b)
			}
		} else if b.Removal.Reason == cellar.RemovalDrunk && b.Removal.Date == nil && b.Location.IsZero() {
			drunk++
		}
	}
	if held != 6 || drunk != 2 {
		t.Errorf("Riesling: %d held, %d drunk", held, drunk)
	}

	// No quantity, and some consumed: all drunk.
	s := wineNamed(c, "Sekt Brut")
	bs := c.BottlesOf(s.ID)
	if s.Style != cellar.StyleSparkling || s.Vintage != cellar.UnknownVintage || len(bs) != 3 || bs[0].InCellar() || bs[0].SizeML != cellar.Magnum {
		t.Errorf("Sekt = %+v, %+v", s, bs)
	}
	if k := wineNamed(c, "Kräuterlikör"); k.Style != cellar.StyleSpirit || k.Origin.Country != "Austria" || c.BottlesOf(k.ID)[0].SizeML != 700 {
		t.Errorf("Likör = %+v", k)
	}

	x := wineNamed(c, "Grand Vin")
	if x.Origin.Appellation != "Pauillac" || x.Origin.Subregion != "Médoc" || len(x.Varietals) != 2 ||
		x.Varietals[1] != (cellar.Varietal{Grape: "Merlot", Percent: 40}) {
		t.Errorf("Grand Vin = %+v", x)
	}
	sizes := map[int]int{}
	for _, b := range c.BottlesOf(x.ID) {
		sizes[b.SizeML]++
		if b.SizeML == cellar.Half && (b.AddedOn.String() != "2025-12-31" || b.Purchase.Price.Currency != "EUR" || b.Extras != nil) {
			t.Errorf("half = %+v", b)
		}
		if b.SizeML == cellar.Standard && b.ExternalIDs == nil && b.Extras[Name+":Barcode"] != "3000000000017" {
			t.Errorf("standard = %+v", b)
		}
	}
	if sizes[cellar.Standard] != 4 || sizes[cellar.Half] != 2 {
		t.Errorf("Grand Vin sizes %v", sizes)
	}

	b := wineNamed(c, "Brut Rosé")
	if b.Vintage != cellar.NonVintage || b.Colour != cellar.ColourRose || b.Style != cellar.StyleSparkling ||
		strings.Join([]string{b.Varietals[0].Grape, b.Varietals[1].Grape}, "|") != "Pinot Noir|Chardonnay" ||
		c.BottlesOf(b.ID)[0].Purchase.Price.Currency != "GBP" {
		t.Errorf("Brut = %+v", b)
	}

	// French, with a decomposed header and curly apostrophes.
	r = wineNamed(c, "Côtes du Rhône")
	if r == nil || r.Colour != cellar.ColourRed || r.ABV != 14 || len(c.BottlesOf(r.ID)) != 12 ||
		c.BottlesOf(r.ID)[0].Purchase.Price.Minor != 850 || c.BottlesOf(r.ID)[0].AddedOn.String() != "2023-02-01" {
		t.Errorf("Rhône = %+v", r)
	}
	m := wineNamed(c, "Moelleux Exemple")
	if m.Style != cellar.StyleDessert || m.Colour != cellar.ColourWhite || len(c.BottlesOf(m.ID)) != 2 || c.BottlesOf(m.ID)[0].InCellar() {
		t.Errorf("Moelleux = %+v", m)
	}

	odd := wineNamed(c, "Lila Wein")
	if odd.Extras[Name+":Category"] != "Lila" || c.BottlesOf(odd.ID)[0].Purchase.Price.Currency != "GBP" || len(odd.Ratings) != 0 || c.BottlesOf(odd.ID)[0].SizeML != cellar.Standard {
		t.Errorf("Lila = %+v", odd)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"unrecognised category", "unrecognised score", "unrecognised date"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q warning:\n%s", want, got)
		}
	}
}

func TestDetect(t *testing.T) {
	m := Codec{}.Detect(codectest.Files(t, "testdata", all...))
	if len(m) != 3 || m[0].Kind != KindExport {
		t.Errorf("Detect = %+v", m)
	}
	for _, h := range []string{
		"Name;Vintage;Winery;Quantity;Capacity;Consumed\n", // no Added on
		"Wine;Vintage;Winery;Region;Country\n",
	} {
		if m := (Codec{}).Detect([]codec.File{{Name: "x.csv", Data: []byte(h)}}); len(m) != 0 {
			t.Errorf("%q claimed: %+v", h, m)
		}
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, all...)
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "macave-import.csv" {
		t.Fatalf("files = %v", files)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, all...)
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(files); len(m) != 1 {
		t.Fatalf("detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	sum := func(c *cellar.Cellar) map[string]int {
		m := map[string]int{}
		for _, b := range c.Bottles() {
			k := fmt.Sprint(c.Wine(b.WineID).Name, b.SizeML, b.Location.Path, b.Removal != nil, b.AddedOn, b.Extras)
			if b.Purchase != nil {
				k += fmt.Sprint(b.Purchase.Price)
			}
			m[k]++
		}
		return m
	}
	if a, z := sum(c), sum(back); fmt.Sprint(a) != fmt.Sprint(z) {
		t.Errorf("bottles changed:\n%v\n%v", a, z)
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Colour != w.Colour || bw.Style != w.Style || fmt.Sprint(bw.Varietals) != fmt.Sprint(w.Varietals) ||
			fmt.Sprint(bw.Ratings) != fmt.Sprint(w.Ratings) || bw.Origin != w.Origin || bw.ABV != w.ABV || bw.Notes != w.Notes ||
			fmt.Sprint(bw.Extras) != fmt.Sprint(w.Extras) || fmt.Sprint(bw.MarketValue) != fmt.Sprint(w.MarketValue) {
			t.Errorf("wine %q didn't survive:\n%+v\n%+v", w.Name, w, bw)
		}
	}
}

func TestEncodeLosses(t *testing.T) {
	c := cellar.New()
	w, _ := c.AddWine(cellar.Wine{Name: "Ramato", Vintage: 2020, Colour: cellar.ColourOrange, Style: cellar.StyleStill,
		Ratings:     []cellar.Rating{{Source: "me", Score: 90, Max: 100}, {Source: "WA", Score: 93, Max: 100}},
		DrinkWindow: &cellar.YearRange{From: 2024}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: 1500, Location: cellar.Location{Path: []string{"Rack", "Top"}, Grid: &cellar.Grid{Row: 1}}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: 1500, Removal: &cellar.Removal{Reason: cellar.RemovalGifted}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(files[0].Data); !strings.Contains(got, "Ramato;-;2020;") || !strings.Contains(got, ";Rack / Top;") ||
		!strings.Contains(got, ";1;-;-;1,5;1;4,5;") {
		t.Errorf("file:\n%s", got)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"orange wines", "rack positions", "how and when", "drinking windows", "ratings other than"} {
		if !strings.Contains(got, want) {
			t.Errorf("no loss reported for %s:\n%s", want, got)
		}
	}
}

func TestValues(t *testing.T) {
	for ml, want := range map[int]string{750: "0,75", 1500: "1,5", 375: "0,375", 3000: "3", 620: "0,62"} {
		if got := litres(ml); got != want {
			t.Errorf("litres(%d) = %q; want %q", ml, got, want)
		}
	}
	for in, want := range map[string]string{
		"Weingut X Riesling": "Riesling", "Weingut X: Riesling": "Riesling", "Weingut X - Riesling": "Riesling",
		"Weingut Xander": "Weingut Xander", "Weingut X": "Weingut X", "weingut x, Spätlese": "Spätlese",
	} {
		if got := stripProducer(in, "Weingut X"); got != want {
			t.Errorf("stripProducer(%q) = %q; want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Rot": "red still", "Effervescent rosé": "rose sparkling", "Süßwein": " dessert", "Weißherbst": "rose still",
		"Portwein": " fortified", "Champagner-Likör": " spirit", "Rosé rouge": "rose still", "Bier": " other", "Grappa": " spirit",
	} {
		c, s, _ := parseCategory(in)
		if got := string(c) + " " + string(s); got != want {
			t.Errorf("parseCategory(%q) = %q; want %q", in, got, want)
		}
	}
	for _, s := range []string{"-", "–", " — ", ""} {
		if !empty(s) {
			t.Errorf("empty(%q) is false", s)
		}
	}
	if empty("-5") {
		t.Error(`empty("-5")`)
	}
}
