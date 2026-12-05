package oeni

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
	"github.com/simonwistow/decant/internal/xlsx"
	"github.com/simonwistow/decant/internal/xlsx/xlsxtest"
)

// fixture is a workbook laid out like Oeni's template: asterisked headers,
// numbers written as floats, sizes and types from its lists, and empty
// rows below.
var fixture = [][]string{
	{"Wine name*", "Bottle size*", "Type*", "Cellar*", "Quantity*", "Appellation/Region*", "Winery*", "Vintage", "Purchase price", "Personal notes"},
	{"Clos des Exemples", "Standard (75 cl)", "Red", "Cool Room", "3.0", "Exemple-Village", "Domaine Exemple", "2018.0", "33.5", "Lovely"},
	{"Clos des Exemples", "Magnum (1.5 L)", "Red", "Cool Room", "1.0", "Exemple-Village", "Domaine Exemple", "2018.0", "", ""},
	{"Brut Réserve", "Fillette (37.5 cl)", "White Sparkling", "Tall Fridge", "2.0", "Champagne", "Maison Fictive", "", "", ""},
	{"Vin Doux", "Split 37,5cl", "Sweet", "Tall Fridge", "", "Exemple-Doux", "Domaine Exemple", "2010.0", "", ""},
	{"Mystère", "Jug", "Purple", "Cool Room", "lots", "", "", "20x5", "", ""},
	{"", "", "", "", "", "", "", "", "", ""},
}

func files(t *testing.T) []codec.File {
	t.Helper()
	codectest.Golden(t, "testdata/import.xlsx", xlsxtest.Build(fixture))
	return codectest.Files(t, "testdata", "import.xlsx")
}

func decode(t *testing.T) (*cellar.Cellar, *codec.Report) {
	t.Helper()
	c, rep, err := Codec{}.Decode(files(t))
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
	clos := wineNamed(c, "Clos des Exemples")
	if clos.Vintage != 2018 || clos.Colour != cellar.ColourRed || clos.Origin.Appellation != "Exemple-Village" {
		t.Errorf("wine = %+v", clos)
	}
	sizes := map[int]int{}
	for _, b := range c.BottlesOf(clos.ID) {
		sizes[b.SizeML]++
	}
	if sizes[750] != 3 || sizes[1500] != 1 {
		t.Errorf("sizes = %v (quantities written as 3.0)", sizes)
	}
	b := c.BottlesOf(clos.ID)[0]
	if b.Location.Path[0] != "Cool Room" || b.Purchase.Price.Minor != 3350 || b.Notes != "Lovely" {
		t.Errorf("bottle = %+v", b)
	}
	if nv := wineNamed(c, "Brut Réserve"); nv.Style != cellar.StyleSparkling || nv.Colour != cellar.ColourWhite || c.BottlesOf(nv.ID)[0].SizeML != 375 {
		t.Errorf("sparkling half = %+v", nv)
	}
	if vd := wineNamed(c, "Vin Doux"); vd.Style != cellar.StyleDessert || len(c.BottlesOf(vd.ID)) != 1 || c.BottlesOf(vd.ID)[0].SizeML != 375 {
		t.Errorf("sweet, Oeni's help's own size spelling = %+v", vd)
	}
	w := string(codectest.Warnings(rep))
	for _, want := range []string{"Jug", "lots", "20x5", "Purple"} {
		if !strings.Contains(w, want) {
			t.Errorf("no warning about %s:\n%s", want, w)
		}
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t)
	out, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Name != "oeni-import.xlsx" {
		t.Fatalf("files = %v", out)
	}
	codectest.Golden(t, "testdata/encoded.golden.xlsx", out[0].Data)
	codectest.Golden(t, "testdata/encoded.golden.csv", sheetCSV(t, out[0].Data))
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

// sheetCSV renders a workbook's first sheet as text, for a readable golden.
func sheetCSV(t *testing.T, data []byte) []byte {
	t.Helper()
	var b strings.Builder
	err := xlsx.Rows(bytes.NewReader(data), int64(len(data)), func(r []string) error {
		b.WriteString(strings.Join(r, " | ") + "\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return []byte(b.String())
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t)
	out, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(out); len(m) != 1 {
		t.Fatalf("export detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Bottles()) != len(c.Bottles()) {
		t.Errorf("round trip: %d/%d bottles", len(back.Bottles()), len(c.Bottles()))
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Origin != w.Origin || len(back.BottlesOf(bw.ID)) != len(c.BottlesOf(w.ID)) {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
		if w.Colour != "" && (bw.Colour != w.Colour || bw.Style != w.Style) {
			t.Errorf("wine %q type: %s %s; want %s %s", w.Name, bw.Colour, bw.Style, w.Colour, w.Style)
		}
	}
}

func TestEncodeForOeni(t *testing.T) {
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "Maison Fictive"})
	w, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Brut", Vintage: cellar.NonVintage, Colour: cellar.ColourWhite, Style: cellar.StyleSparkling,
		Origin: cellar.Origin{Country: "France", Region: "Champagne", Appellation: "Champagne"}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: cellar.Piccolo})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Location: cellar.Location{Path: []string{"Cool Room", "Rack 2"}}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{}})
	out, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	got := string(sheetCSV(t, out[0].Data))
	for _, want := range []string{
		"Brut | Piccolo (20 cl) | White Sparkling | Cellar | 1 | Champagne | Maison Fictive",
		"Brut | Standard (75 cl) | White Sparkling | Cool Room | 1 | Champagne | Maison Fictive",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("sheet lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "\n") != 3 {
		t.Errorf("want a header and two rows (the removed bottle left out):\n%s", got)
	}
	w2 := string(codectest.Warnings(rep))
	for _, want := range []string{"removed bottles", "sizes Oeni doesn't list", "places within a cellar", "non-vintage", "all but the most specific"} {
		if !strings.Contains(w2, want) {
			t.Errorf("no loss reported for %s:\n%s", want, w2)
		}
	}
}

// With Decompress off, as on a server, workbooks are neither claimed nor
// opened.
func TestDecompressOff(t *testing.T) {
	f := files(t)
	codec.Decompress = false
	defer func() { codec.Decompress = true }()
	if m := (Codec{}).Detect(f); len(m) != 0 {
		t.Errorf("claimed %+v", m)
	}
	if _, _, err := (Codec{}).Decode(f); err == nil || !strings.Contains(err.Error(), "aren't accepted") {
		t.Errorf("Decode = %v", err)
	}
}

func TestMaxInflated(t *testing.T) {
	f := files(t)
	old := codec.MaxInflated
	codec.MaxInflated = 100
	defer func() { codec.MaxInflated = old }()
	if _, _, err := (Codec{}).Decode(f); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("Decode = %v", err)
	}
}

func TestTooManyRows(t *testing.T) {
	f := files(t)
	old := codec.MaxBottles
	codec.MaxBottles = 3
	defer func() { codec.MaxBottles = old }()
	if _, _, err := (Codec{}).Decode(f); !errors.Is(err, codec.ErrTooManyBottles) {
		t.Errorf("Decode = %v", err)
	}
}

// Oeni's own template, saved in data/oeni.
func TestRealTemplate(t *testing.T) {
	f := codectest.RealFiles(t, "oeni/import.xlsx")
	if m := (Codec{}).Detect(f); len(m) != 1 {
		t.Fatalf("template not detected: %+v", m)
	}
	c, rep, err := Codec{}.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if len(c.Wines()) != 1 || len(c.Bottles()) != 1 {
		t.Fatalf("%d wines, %d bottles; want 1, 1", len(c.Wines()), len(c.Bottles()))
	}
	w := c.Wines()[0]
	if w.Vintage == cellar.UnknownVintage || w.Colour != cellar.ColourRed || c.Bottles()[0].Purchase == nil {
		t.Errorf("wine = %+v, bottle = %+v", w, c.Bottles()[0])
	}
}
