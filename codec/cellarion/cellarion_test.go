package cellarion

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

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

func first(t *testing.T, c *cellar.Cellar, name string) (*cellar.Wine, *cellar.Bottle) {
	t.Helper()
	w := wineNamed(c, name)
	if w == nil || len(c.BottlesOf(w.ID)) == 0 {
		t.Fatalf("no %s", name)
	}
	return w, c.BottlesOf(w.ID)[0]
}

func path(b *cellar.Bottle) string { return strings.Join(b.Location.Path, "|") }

func TestDecodeGolden(t *testing.T) {
	c, rep := decode(t, "export.json", "bottles.csv", "array.json")
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeExport(t *testing.T) {
	c, rep := decode(t, "export.json")
	if n := len(c.Bottles()); n != 6 {
		t.Errorf("%d bottles; want 6 (one has no name)", n)
	}

	w, b := first(t, c, "Clos Exemple")
	if w.Colour != cellar.ColourRed || w.Style != cellar.StyleStill || w.Origin.Appellation != "Gevrey-Chambertin" ||
		len(w.Varietals) != 1 || *w.DrinkWindow != (cellar.YearRange{From: 2026, Until: 2035}) ||
		*w.PeakWindow != (cellar.YearRange{From: 2028, Until: 2032}) ||
		len(w.Ratings) != 1 || w.Ratings[0] != (cellar.Rating{Source: "me", Score: 4.5, Max: 5}) {
		t.Errorf("Clos = %+v", w)
	}
	// Two cellars, so each bottle's place starts with its cellar.
	if path(b) != "Home|Rack A" || *b.Location.Grid != (cellar.Grid{Row: 2, Column: 2}) || b.Purchase.Price.Minor != 4850 ||
		b.Purchase.Price.Currency != "EUR" || b.Purchase.Source != "Wine shop" || b.AddedOn.String() != "2025-01-05" ||
		b.Extras["cellarion:maturity"] != `{"lateUntil":2038}` || !strings.Contains(b.Extras["cellarion:images"], "abc.webp") {
		t.Errorf("Clos bottle = %+v", b)
	}
	if _, ok := b.Extras["cellarion:rackPosition"]; ok {
		t.Error("rackPosition kept beside a grid position")
	}

	w, b = first(t, c, "Brut Exemple")
	if w.Vintage != cellar.NonVintage || w.Colour != cellar.ColourRose || w.Style != cellar.StyleSparkling || b.SizeML != cellar.Magnum ||
		path(b) != "Home|Shelf" || b.Location.Grid != nil || b.Extras["cellarion:rackPosition"] != "4" ||
		b.Extras["cellarion:location"] != "Fridge" || b.ExternalIDs["barcode"] != "3000000000017" || b.Notes != "For a birthday" {
		t.Errorf("Brut = %+v, %+v", w, b)
	}

	w, b = first(t, c, "Sauternes")
	if w.Vintage != 2009 || w.Style != cellar.StyleDessert || w.Colour != cellar.ColourWhite || b.InCellar() ||
		b.Removal.Reason != cellar.RemovalDrunk || b.Removal.Date.String() != "2025-12-24" || b.Removal.Note != "Christmas" ||
		len(b.Tastings) != 2 || *b.Tastings[0].Rating != (cellar.Rating{Source: "me", Score: 18, Max: 20}) ||
		b.Tastings[1].Note != "Honeyed." || b.Tastings[1].Date.String() != "2025-12-25" {
		t.Errorf("Sauternes = %+v, %+v", w, b)
	}

	if _, b := first(t, c, "Rioja Reserva"); b.Removal == nil || b.Removal.Reason != cellar.RemovalGifted || path(b) != "Cottage" {
		t.Errorf("Rioja = %+v", b)
	}
	if w, _ := first(t, c, "Cider"); w.Style != cellar.StyleOther {
		t.Errorf("Cider = %+v", w)
	}
	if w, b := first(t, c, "Odd"); w.Vintage != cellar.UnknownVintage || w.Extras != nil || b.Extras["cellarion:type"] != "purple" || b.SizeML != cellar.Standard {
		t.Errorf("Odd = %+v, %+v", w, b)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"no wine name", "unrecognised type", "unrecognised size", "vintage"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q warning:\n%s", want, got)
		}
	}
}

func TestDecodeCSVAndArray(t *testing.T) {
	c, rep := decode(t, "bottles.csv", "array.json")
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	w, b := first(t, c, "Clos Exemple")
	if len(c.BottlesOf(w.ID)) != 3 || path(b) != "Rack A" || *b.Location.Grid != (cellar.Grid{Row: 1, Column: 1}) ||
		b.Purchase.Price.Minor != 4850 || b.Extras["cellarion:mood"] != "happy" {
		t.Errorf("Clos = %+v", b)
	}
	// The CSV's and the array's Rieslings are one wine with four bottles.
	w, b = first(t, c, "Riesling Kabinett")
	if len(c.BottlesOf(w.ID)) != 4 || w.Ratings[0].Max != 100 || path(b) != "Cellar door" || b.Notes != "A gift" {
		t.Errorf("Riesling = %+v, %+v (%d bottles)", w, b, len(c.BottlesOf(w.ID)))
	}
}

func TestDetect(t *testing.T) {
	m := Codec{}.Detect(codectest.Files(t, "testdata", "export.json", "bottles.csv", "array.json"))
	if len(m) != 3 || m[0].Kind != KindExport || m[1].Kind != KindCSV || m[2].Kind != KindExport {
		t.Errorf("Detect = %+v", m)
	}
	for _, data := range []string{`{"producers": []}`, "WineName,Producer,Vintage\n", "wine,producer,vintage\n", "wineName,notes\n"} {
		if m := (Codec{}).Detect([]codec.File{{Name: "x", Data: []byte(data)}}); len(m) != 0 {
			t.Errorf("%q claimed: %+v", data, m)
		}
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, "export.json", "bottles.csv", "array.json")
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "cellarion-import.json" {
		t.Fatalf("files = %v", files)
	}
	codectest.Golden(t, "testdata/encoded.golden.json", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, "export.json", "bottles.csv", "array.json")
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(files); len(m) != 1 || m[0].Kind != KindExport {
		t.Fatalf("detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Bottles()) != len(c.Bottles()) {
		t.Errorf("round trip: %d/%d bottles", len(back.Bottles()), len(c.Bottles()))
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Colour != w.Colour || bw.Style != w.Style ||
			(w.DrinkWindow == nil) != (bw.DrinkWindow == nil) || len(bw.Ratings) != len(w.Ratings) || len(bw.Varietals) != len(w.Varietals) {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
	}
	key := func(c *cellar.Cellar) map[string]int {
		m := map[string]int{}
		for _, b := range c.Bottles() {
			g := ""
			if b.Location.Grid != nil {
				g = strings.Join([]string{"r", string(rune('0' + b.Location.Grid.Row)), "c", string(rune('0' + b.Location.Grid.Column))}, "")
			}
			removed := ""
			if b.Removal != nil {
				removed = string(b.Removal.Reason) + b.Removal.Date.String()
			}
			m[c.Wine(b.WineID).Name+"@"+strings.Join(b.Location.Path, " / ")+g+removed+b.Extras["cellarion:rackPosition"]]++
		}
		return m
	}
	a, z := key(c), key(back)
	for k, n := range a {
		if z[k] != n {
			t.Errorf("%s: %d before, %d after", k, n, z[k])
		}
	}
}

func TestEncodeLosses(t *testing.T) {
	c := cellar.New()
	w, _ := c.AddWine(cellar.Wine{Name: "Ramato", Vintage: 2020, Colour: cellar.ColourOrange, Style: cellar.StyleStill,
		Ratings: []cellar.Rating{{Source: "WA", Score: 93, Max: 100}}, Origin: cellar.Origin{Classification: "DOC"}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: cellar.Standard, Tags: []string{"x"},
		Location: cellar.Location{Path: []string{"Rack"}, Grid: &cellar.Grid{Row: 1, Column: 2, Depth: 2}}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal(files[0].Data, &items); err != nil || len(items) != 1 || items[0]["rackName"] != "Rack" || items[0]["type"] != nil {
		t.Errorf("items = %v, %v", items, err)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"orange wines", "ratings other than your own", "classifications", "rack depths", "tags"} {
		if !strings.Contains(got, want) {
			t.Errorf("no loss reported for %s:\n%s", want, got)
		}
	}
}

// TestEncodeWritesBack checks the consumed rating, and that fields kept
// from a Cellarion export go back as Cellarion wrote them.
func TestEncodeWritesBack(t *testing.T) {
	c, _ := decode(t, "export.json")
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal(files[0].Data, &items); err != nil {
		t.Fatal(err)
	}
	byName := map[string]map[string]any{}
	for _, it := range items {
		byName[it["wineName"].(string)] = it
	}
	if s := byName["Sauternes"]; s["consumedRating"] != 18.0 || s["consumedRatingScale"] != "20" || s["consumedReason"] != "drank" {
		t.Errorf("Sauternes = %v", s)
	}
	b := byName["Brut Exemple"]
	if b["location"] != "Fridge" || b["openedAt"] != "2026-11-30T19:00:00.000Z" || b["rackPosition"] != 4.0 || b["rackName"] != "Home / Shelf" {
		t.Errorf("Brut = %v", b)
	}
	if imgs, ok := byName["Clos Exemple"]["images"].([]any); !ok || len(imgs) != 1 {
		t.Errorf("images = %v", byName["Clos Exemple"]["images"])
	}
	if _, ok := byName["Clos Exemple"]["maturity"]; ok {
		t.Error("the sommelier's maturity window written back")
	}
}
