package saignee

import (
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

func TestDecodeGolden(t *testing.T) {
	c, rep := decode(t, "inventory.csv", "simple.csv")
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, rep := decode(t, "inventory.csv", "simple.csv")
	if n := len(c.Bottles()); n != 3+2+1+1+1+6 {
		t.Errorf("bottles %d; want 14", n)
	}
	clos := wineNamed(c, "Clos des Exemples")
	if clos.DrinkWindow.From != 2026 || clos.DrinkWindow.Until != 2040 || clos.Origin.Region != "Burgundy" {
		t.Errorf("wine = %+v", clos)
	}
	b := c.BottlesOf(clos.ID)[0]
	if strings.Join(b.Location.Path, "|") != "Cool Room|Rack 2" || b.Purchase.Price.Minor != 12000 {
		t.Errorf("bottle = %+v", b)
	}
	if gv := wineNamed(c, "Grand Vin"); gv.DrinkWindow != nil || len(c.BottlesOf(gv.ID)) != 2 {
		t.Errorf("backwards window kept, or the two files' rows not joined: %+v", gv)
	}
	if nv := wineNamed(c, "Brut Réserve"); nv.Vintage != cellar.NonVintage || len(nv.Varietals) != 2 {
		t.Errorf("NV = %+v", nv)
	}
	w := string(codectest.Warnings(rep))
	for _, want := range []string{"Drinking Window", "Vintage", "Quantity"} {
		if !strings.Contains(w, want) {
			t.Errorf("no %s warning:\n%s", want, w)
		}
	}
}

func TestDetect(t *testing.T) {
	m := Codec{}.Detect(codectest.Files(t, "testdata", "inventory.csv", "simple.csv"))
	if len(m) != 2 || m[0].Kind != KindInventory || m[0].Confidence != codec.Certain || m[1].Kind != KindSimple || m[1].Confidence != codec.Maybe {
		t.Errorf("Detect = %+v", m)
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, "inventory.csv", "simple.csv")
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, "inventory.csv", "simple.csv")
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
	if len(back.Bottles()) != len(c.Bottles()) {
		t.Errorf("round trip: %d/%d bottles", len(back.Bottles()), len(c.Bottles()))
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Origin != w.Origin || (w.DrinkWindow == nil) != (bw.DrinkWindow == nil) {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
	}
}

func TestEncodeTypesAndLosses(t *testing.T) {
	c := cellar.New()
	add := func(name string, col cellar.Colour, st cellar.Style, size int) {
		w, _ := c.AddWine(cellar.Wine{Name: name, Vintage: 2020, Colour: col, Style: st, Origin: cellar.Origin{Country: "Spain"}})
		c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: size})
	}
	add("Tinto", cellar.ColourRed, cellar.StyleStill, cellar.Standard)
	add("Espumoso", cellar.ColourWhite, cellar.StyleSparkling, cellar.Magnum)
	add("Oloroso", cellar.ColourWhite, cellar.StyleFortified, cellar.Standard)
	w, _ := c.AddWine(cellar.Wine{Name: "Gone", Vintage: 2020})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	out := string(files[0].Data)
	for _, want := range []string{"Tinto,,2020,Spain,,1,,,,Red,", "Espumoso,,2020,Spain,,1,,,,Sparkling,", "Oloroso,,2020,Spain,,1,,,,White,"} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Gone") {
		t.Error("removed bottle exported")
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"removed bottles", "bottle sizes", "colours and styles"} {
		if !strings.Contains(got, want) {
			t.Errorf("no loss reported for %s:\n%s", want, got)
		}
	}
}

// Saignée's own templates, saved in data/saignee from its website.
func TestRealTemplates(t *testing.T) {
	files := codectest.RealFiles(t, "saignee/wine-inventory-template.csv", "saignee/wine-cellar-inventory.csv")
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if len(c.Wines()) == 0 || len(c.Bottles()) == 0 {
		t.Errorf("%d wines, %d bottles", len(c.Wines()), len(c.Bottles()))
	}
	windows := 0
	for _, w := range c.Wines() {
		if w.DrinkWindow != nil && w.DrinkWindow.From > 0 && w.DrinkWindow.Until > 0 {
			windows++
		}
	}
	if windows == 0 {
		t.Error("no drinking windows read from the fuller template")
	}
}
