package vivino

import (
	"errors"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

var all = []string{"full_wine_list.csv", "cellar.csv", "Vivino cellar export.csv", "user_prices.csv"}

func decode(t *testing.T, names ...string) (*cellar.Cellar, *codec.Report) {
	t.Helper()
	c, rep, err := Codec{}.Decode(codectest.Files(t, "testdata", names...))
	if err != nil {
		t.Fatal(err)
	}
	return c, rep
}

func wineByID(c *cellar.Cellar, id string) *cellar.Wine {
	for _, w := range c.Wines() {
		if w.ExternalIDs["vivino-vintage"] == id {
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

func TestDetect(t *testing.T) {
	want := map[string]string{"full_wine_list.csv": KindWineList, "cellar.csv": KindCellar,
		"Vivino cellar export.csv": KindCellarExport, "user_prices.csv": KindPrices}
	for _, m := range (Codec{}).Detect(codectest.Files(t, "testdata", all...)) {
		if want[m.File] != m.Kind {
			t.Errorf("%s detected as %s; want %s", m.File, m.Kind, want[m.File])
		}
		delete(want, m.File)
	}
	if len(want) > 0 {
		t.Errorf("not detected: %v", want)
	}
}

// With the cellar export, bottles come from it alone; cellar.csv adds only
// wine details.
func TestBottlesFromCellarExport(t *testing.T) {
	c, _ := decode(t, all...)
	if n := len(c.Bottles()); n != 3 {
		t.Fatalf("bottles %d; want the export's 3, not cellar.csv's counts as well", n)
	}
	r := wineByID(c, "900001")
	bs := c.BottlesOf(r.ID)
	if len(bs) != 2 || bs[1].SizeML != 1500 || bs[1].Notes != "Magnum!" {
		t.Fatalf("bottles = %+v", bs)
	}
	for k := range r.Extras {
		if strings.Contains(k, "Bin number") || strings.Contains(k, "Purchase") || strings.Contains(k, "cellar count") {
			t.Errorf("bottle or count column kept on the wine: %v", r.Extras)
		}
	}
	b := bs[0]
	if strings.Join(b.Location.Path, "|") != "Cool Room|B2" || strings.Join(b.Tags, "|") != "gift|party" ||
		b.Purchase.Price.String() != "48.50 EUR" || b.Purchase.Source != "Corner Shop" || b.AddedOn.String() != "2024-05-03" {
		t.Errorf("bottle = %+v %+v", b, b.Purchase)
	}
}

func TestBottlesFromCellarCSV(t *testing.T) {
	c, _ := decode(t, "cellar.csv", "full_wine_list.csv")
	if n := len(c.Bottles()); n != 5 {
		t.Errorf("bottles %d; want 3 + 0 + 2 from the counts", n)
	}
	if nv := wineByID(c, "900002"); nv.Vintage != cellar.NonVintage || nv.Style != cellar.StyleSparkling || len(c.BottlesOf(nv.ID)) != 0 {
		t.Errorf("8888 should be NV, Sparkling a style, a count of 0 no bottles: %+v", nv)
	}
}

func TestWineList(t *testing.T) {
	c, rep := decode(t, "full_wine_list.csv")
	if len(c.Bottles()) != 0 || len(c.Wines()) != 3 {
		t.Fatalf("%d wines, %d bottles; a wine list adds wines only", len(c.Wines()), len(c.Bottles()))
	}
	r := wineByID(c, "900001")
	if r.Colour != cellar.ColourWhite || r.Style != cellar.StyleStill || r.DrinkWindow.From != 2022 || r.DrinkWindow.Until != 2030 ||
		r.Notes != "Buy again" || r.Origin.Region != "Alsace" || r.Extras["vivino:Regional wine style"] != "Alsace Riesling" {
		t.Errorf("wine = %+v", r)
	}
	var mine []cellar.Rating
	for _, x := range r.Ratings {
		switch x.Source {
		case "me":
			mine = append(mine, x)
		case "Vivino":
			if x.Score != 4.1 || x.Max != 5 {
				t.Errorf("average = %+v", x)
			}
		}
	}
	if len(mine) != 2 || mine[0].Score != 4.5 || mine[0].Note != "Petrol and lime, shared with @Sam" || mine[0].Date.String() != "2025-06-16" {
		t.Errorf("your ratings = %+v (one per scan; mention markup removed)", mine)
	}
	if z := wineByID(c, "900003"); c.Producer(z.ProducerID).Name != "Hollow Oak Cellars" || z.Colour != cellar.ColourRed {
		t.Errorf("zin = %+v", z)
	}
	if len(rep.Warnings) != 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
}

func TestUserPrices(t *testing.T) {
	c, rep := decode(t, all...)
	if got := wineByID(c, "900004").Extras["vivino:user price"]; got != "112.96 USD" {
		t.Errorf("user price = %q", got)
	}
	if w := string(codectest.Warnings(rep)); !strings.Contains(w, "no other file") || !strings.Contains(w, "someday") {
		t.Errorf("warnings:\n%s", w)
	}
}

func TestEncodeRefuses(t *testing.T) {
	if _, _, err := (Codec{}).Encode(cellar.New()); !errors.Is(err, codec.ErrNoEncode) {
		t.Errorf("Encode = %v; want ErrNoEncode", err)
	}
}
