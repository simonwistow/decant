package sommo

import (
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
	"github.com/simonwistow/decant/internal/testcellar"
)

func decode(t *testing.T) (*cellar.Cellar, *codec.Report) {
	t.Helper()
	c, rep, err := Codec{}.Decode(codectest.Files(t, "testdata", "inventory.csv"))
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
	c, rep := decode(t)
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, rep := decode(t)
	if n := len(c.Bottles()); n != 5 {
		t.Errorf("bottles %d; want 3 + 1 + 1", n)
	}
	clos := wineNamed(c, "Clos des Exemples")
	b := c.BottlesOf(clos.ID)[0]
	if g := b.Location.Grid; strings.Join(b.Location.Path, "|") != "Main" || g == nil || g.Row != 1 || g.Column != 1 || b.Purchase.Price.Minor != 1850 {
		t.Errorf("bottle = %+v", b)
	}
	if clos.DrinkWindow.From != 2026 || clos.DrinkWindow.Until != 2040 {
		t.Errorf("window = %+v", clos.DrinkWindow)
	}
	brut := c.BottlesOf(wineNamed(c, "Brut Réserve").ID)[0]
	if g := brut.Location.Grid; strings.Join(brut.Location.Path, "|") != "Main|Top" || g == nil || g.Row != 2 || g.Column != 3 || brut.Notes != "in stock" {
		t.Errorf("Main / Top / R2C3 = %+v", brut.Location)
	}
	gv := c.BottlesOf(wineNamed(c, "Grand Vin").ID)[0]
	if strings.Join(gv.Location.Path, "|") != "Cool Room|Bin 4" || gv.Location.Grid != nil {
		t.Errorf("text position = %+v", gv.Location)
	}
	w := string(codectest.Warnings(rep))
	if !strings.Contains(w, "Qty") || !strings.Contains(w, "Cost") {
		t.Errorf("warnings:\n%s", w)
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t)
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

// The bottles still held in a cellar that sets every field survive a round
// trip, with their wine's details and their places.
func TestEncodeThenDecode(t *testing.T) {
	c := testcellar.Full()
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(files); len(m) != 1 || m[0].Kind != KindInventory {
		t.Fatalf("export detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Bottles()) != len(c.InCellar()) {
		t.Fatalf("round trip: %d bottles; want %d", len(back.Bottles()), len(c.InCellar()))
	}
	type sig struct {
		name, place  string
		size         int
		colour       cellar.Colour
		style        cellar.Style
		country, app string
		grapes       int
	}
	count := func(c *cellar.Cellar, bs []*cellar.Bottle) map[sig]int {
		out := map[sig]int{}
		for _, b := range bs {
			w := c.Wine(b.WineID)
			place := strings.Join(b.Location.Path, "/")
			if g := b.Location.Grid; g != nil {
				place += "@" + position(cellar.Location{Grid: g})
			}
			out[sig{w.Name, place, b.SizeML, w.Colour, w.Style, w.Origin.Country, firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion), len(w.Varietals)}]++
		}
		return out
	}
	want, got := count(c, c.InCellar()), count(back, back.Bottles())
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%+v: %d after the round trip; want %d", k, got[k], n)
		}
	}
}

func TestEncodeLeavesOutRemoved(t *testing.T) {
	c := cellar.New()
	w, _ := c.AddWine(cellar.Wine{Name: "W", Vintage: 2020})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(files[0].Data), "\n") != 1 || !strings.Contains(string(codectest.Warnings(rep)), "removed bottles") {
		t.Errorf("export:\n%s\nwarnings: %v", files[0].Data, rep.Warnings)
	}
}
