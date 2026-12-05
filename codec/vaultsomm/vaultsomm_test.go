package vaultsomm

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
	c, rep := decode(t, "import.csv")
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, rep := decode(t, "import.csv")
	if n := len(c.Bottles()); n != 10 {
		t.Errorf("bottles %d; want 10 (6 + 1 + 1 with no quantity + 2 + 0)", n)
	}
	clos := wineNamed(c, "Clos des Exemples 1er Cru")
	if clos == nil || clos.Vintage != 2018 || clos.Origin.Region != "Burgundy" || clos.Origin.Appellation != "Exemple-Village" ||
		clos.DrinkWindow == nil || clos.DrinkWindow.From != 2025 || clos.DrinkWindow.Until != 2042 {
		t.Fatalf("wine = %+v", clos)
	}
	sizes := map[int]int{}
	for _, b := range c.BottlesOf(clos.ID) {
		sizes[b.SizeML]++
		if strings.Join(b.Location.Path, "|") != "Cool Room|Rack 2" || b.Purchase == nil || b.Purchase.Date.String() != "2021-03-15" {
			t.Errorf("bottle = %+v", b)
		}
	}
	if sizes[750] != 6 || sizes[1500] != 1 {
		t.Errorf("sizes = %v; the magnum row must join the same wine", sizes)
	}
	brut := wineNamed(c, "Brut Réserve")
	if brut.Vintage != cellar.NonVintage || len(brut.Varietals) != 3 {
		t.Errorf("NV blend = %v %+v", brut.Vintage, brut.Varietals)
	}
	if bs := c.BottlesOf(brut.ID); len(bs) != 1 || bs[0].Purchase.Price.String() != "45.50" {
		t.Errorf("empty quantity must mean one bottle with its price: %+v", bs)
	}
	gv := wineNamed(c, "Grand Vin")
	bs := c.BottlesOf(gv.ID)
	if len(bs) != 2 || bs[0].Purchase.Price.Minor != 125000 || bs[0].Purchase.Date.String() != "2019-03-04" || bs[0].Notes != "Gift, keep" {
		t.Errorf("Grand Vin bottles = %+v", bs[0])
	}
	zin := wineNamed(c, "Old Vine Zin")
	if zin == nil || zin.Vintage != cellar.UnknownVintage || len(c.BottlesOf(zin.ID)) != 0 || zin.DrinkWindow.Until != 2030 {
		t.Errorf("quantity 0 must keep the wine without bottles: %+v", zin)
	}
	for _, b := range c.BottlesOf(clos.ID)[:1] {
		if b.Extras["vaultsomm:cellar_id"] != "A-17" {
			t.Errorf("unknown column not kept: %v", b.Extras)
		}
	}
	warnings := string(codectest.Warnings(rep))
	for _, want := range []string{"vintage", "format", "purchase_date", "drink_from"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("no warning about %s:\n%s", want, warnings)
		}
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, "import.csv")
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

// Encoding and decoding again gives the same wines and bottles, apart from
// the extras that only the hand-written fixture carries.
func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, "import.csv")
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(files); len(m) != 1 || m[0].Kind != KindImport {
		t.Fatalf("export detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range c.Bottles() {
		b.Extras = nil
	}
	got, want := codectest.JSON(t, back), codectest.JSON(t, c)
	// The wine with no bottles has no row to come back from.
	if strings.Count(string(want), `"name": "Old Vine Zin"`) != 1 || strings.Contains(string(got), "Old Vine Zin") {
		t.Fatalf("expected the bottle-less wine to drop out")
	}
	if len(back.Bottles()) != len(c.Bottles()) || len(back.Wines()) != len(c.Wines())-1 {
		t.Errorf("round trip: %d/%d bottles, %d/%d wines", len(back.Bottles()), len(c.Bottles()), len(back.Wines()), len(c.Wines()))
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if len(c.BottlesOf(w.ID)) == 0 {
			continue
		}
		if bw == nil || bw.Vintage != w.Vintage || bw.Origin != w.Origin || len(bw.Varietals) != len(w.Varietals) ||
			len(back.BottlesOf(bw.ID)) != len(c.BottlesOf(w.ID)) {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
	}
}

// Removed bottles are left out; a country stands in for a missing region;
// what VaultSomm can't hold is reported.
func TestEncodeHoldingsOnly(t *testing.T) {
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "Quinta Inventada"})
	w, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Tinto", Vintage: 2019, Colour: cellar.ColourRed,
		Origin: cellar.Origin{Country: "Portugal"}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Purchase: &cellar.Purchase{Price: &cellar.Money{Minor: 1500, Currency: "EUR"}}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{Reason: cellar.RemovalDrunk}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	out := string(files[0].Data)
	if strings.Count(out, "\n") != 2 {
		t.Errorf("want the header and one row, for the bottle still held:\n%s", out)
	}
	if want := "Tinto,Quinta Inventada,2019,Portugal,,,750ml,1,15.00,"; !strings.Contains(out, want) {
		t.Errorf("export lacks %q:\n%s", want, out)
	}
	warnings := string(codectest.Warnings(rep))
	for _, want := range []string{"removed bottles", "price currencies", "colours and styles"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("no loss reported for %s:\n%s", want, warnings)
		}
	}
	if strings.Contains(warnings, "countries") {
		t.Errorf("country used as the region was reported lost:\n%s", warnings)
	}
}

func TestDecodeExport(t *testing.T) {
	c, rep := decode(t, "export.csv")
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	rg := wineNamed(c, "Riesling Grand Cru")
	if rg == nil || rg.MarketValue.String() != "61.00 USD" || rg.Origin.Appellation != "Alsace Grand Cru" {
		t.Fatalf("wine = %+v", rg)
	}
	bs := c.BottlesOf(rg.ID)
	if len(bs) != 3 || bs[0].Purchase.Price.String() != "48.50 USD" || bs[0].Notes != `Lean, "electric"` ||
		strings.Join(bs[0].Location.Path, "|") != "Cool Room|Top" {
		t.Errorf("bottles = %d, %+v", len(bs), bs[0])
	}
	rouge := wineNamed(c, "Rouge")
	if rouge.Vintage != cellar.UnknownVintage || c.BottlesOf(rouge.ID)[0].SizeML != 3000 || c.BottlesOf(rouge.ID)[0].Purchase != nil {
		t.Errorf("Unknown vintage, 3L, no price: %+v %+v", rouge, c.BottlesOf(rouge.ID)[0])
	}
	if m := (Codec{}).Detect(codectest.Files(t, "testdata", "export.csv")); len(m) != 1 || m[0].Kind != KindExport {
		t.Errorf("export detected as %+v", m)
	}
}

// What VaultSomm's importer would misread is written so it reads right, or
// reported: sizes as it lists them, line breaks flattened, vintages it
// rejects left out.
func TestEncodeForVaultSommsImporter(t *testing.T) {
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
	w, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Vieux", Vintage: 2001})
	c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: 3000, Notes: "line one\nline two"})
	old, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Ancien", Vintage: 1870})
	c.AddBottle(cellar.Bottle{WineID: old.ID})
	unk, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Sans Date"})
	c.AddBottle(cellar.Bottle{WineID: unk.ID, SizeML: 1500})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	out := string(files[0].Data)
	for _, want := range []string{",3L,1,", "line one line two", "Sans Date,Domaine Exemple,,", ",1.5L,"} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Ancien") {
		t.Errorf("a vintage VaultSomm rejects was written:\n%s", out)
	}
	warnings := string(codectest.Warnings(rep))
	for _, want := range []string{"before 1900", "line breaks", "reads a blank vintage as NV"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("no loss reported for %s:\n%s", want, warnings)
		}
	}
}

func TestDetect(t *testing.T) {
	cases := map[string]bool{
		strings.Join(Header, ","): true,
		// Column order and case don't matter, nor do the optional columns.
		"Producer,Name,Vintage,Varietal,Format,Purchase_Price,Drink_From,Drink_To,Storage_Location": true,
		"name,producer,vintage,varietal,format,quantity":                                            false,
	}
	for header, want := range cases {
		got := len(Codec{}.Detect([]codec.File{{Name: "f.csv", Data: []byte(header + "\n")}})) == 1
		if got != want {
			t.Errorf("Detect(%q) = %v; want %v", header, got, want)
		}
	}
}

func TestRealTemplate(t *testing.T) {
	files := codectest.RealFiles(t, "vaultsomm/import.csv")
	if m := (Codec{}).Detect(files); len(m) != 1 {
		t.Fatalf("template not detected: %+v", m)
	}
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if len(c.Wines()) != 1 || len(c.Bottles()) != 6 {
		t.Errorf("wines %d, bottles %d; want 1, 6", len(c.Wines()), len(c.Bottles()))
	}
}
