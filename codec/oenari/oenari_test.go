package oenari

import (
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

var all = []string{"import.csv", "consumed.csv", "backup.csv"}

func decode(t *testing.T, names ...string) (*cellar.Cellar, *codec.Report) {
	t.Helper()
	c, rep, err := Codec{}.Decode(codectest.Files(t, "testdata", names...))
	if err != nil {
		t.Fatal(err)
	}
	return c, rep
}

func wine(c *cellar.Cellar, name string, v cellar.Vintage) *cellar.Wine {
	for _, w := range c.Wines() {
		if w.Name == name && w.Vintage == v {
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
	want := map[string]string{"import.csv": KindImport, "consumed.csv": KindConsumed, "backup.csv": KindBackup}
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

func TestDecodeImport(t *testing.T) {
	c, rep := decode(t, "import.csv")
	b := wine(c, "Bussia Inventata", 2018)
	if b == nil || b.Colour != cellar.ColourRed || b.Origin.Appellation != "Barolo" || b.Origin.Subregion != "" || b.Origin.Region != "Piedmont" {
		t.Fatalf("wine = %+v (Rosso is red; Subregion holds the appellation)", b)
	}
	bs := c.BottlesOf(b.ID)
	sizes := map[int]int{}
	for _, x := range bs {
		sizes[x.SizeML]++
	}
	if len(bs) != 3 || sizes[1500] != 1 {
		t.Fatalf("bottles %d sizes %v; want 2 + 1 magnum (blank quantity is 1)", len(bs), sizes)
	}
	if p := bs[0].Purchase; p.Price.String() != "52.00 EUR" || p.Date.String() != "2024-03-14" || p.Source != "Enoteca Esempio" {
		t.Errorf("purchase = %+v", p)
	}
	if bs[2].Purchase.Date.String() != "2024-03-14" {
		t.Errorf("day-first dotted date = %v", bs[2].Purchase.Date)
	}
	nv := wine(c, "Brut Réserve", cellar.NonVintage)
	if nv == nil || len(nv.Varietals) != 2 || c.BottlesOf(nv.ID)[0].Purchase.Date.String() != "2025-03-04" {
		t.Errorf("NV = %+v (slashed dates are month first)", nv)
	}
	if wine(c, "Skipped", 2020) != nil {
		t.Error("a row with quantity 0 must be skipped, as OENARI does")
	}
	if o := wine(c, "Orange Exemplaire", 2021); o.Colour != cellar.ColourOrange {
		t.Errorf("amber = %v", o.Colour)
	}
	w := string(codectest.Warnings(rep))
	if !strings.Contains(w, "someday") || !strings.Contains(w, "jug") {
		t.Errorf("warnings:\n%s", w)
	}
}

func TestDecodeConsumedAndBackup(t *testing.T) {
	c, _ := decode(t, "consumed.csv", "backup.csv")
	old := wine(c, "Bussia Inventata", 2016)
	gone := c.BottlesOf(old.ID)
	if len(gone) != 1 || gone[0].Removal == nil || gone[0].Removal.Reason != cellar.RemovalDrunk || gone[0].Removal.Date.String() != "2026-11-20" {
		t.Fatalf("consumed bottle = %+v", gone)
	}
	gv := wine(c, "Grand Vin", 2015)
	if o := gv.Origin; o.Subregion != "Médoc" || o.Appellation != "Margaux" || o.Classification != "Grand Cru Classé" {
		t.Errorf("backup origin = %+v", o)
	}
	bs := c.BottlesOf(gv.ID)
	if len(bs) != 2 || bs[0].Location.Path[0] != "Cool Room" || bs[0].Purchase.Source != "Fine Wines Ltd" || bs[0].Notes != "Lot 7" {
		t.Errorf("backup bottle = %+v", bs[0])
	}
	if r := wine(c, "Riesling", 2019); r == nil || len(c.BottlesOf(r.ID)) != 0 {
		t.Error("a backup row with quantity 0 keeps its wine, with no bottles")
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, all...)
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "oenari-import.csv" || files[1].Name != "oenari-consumed.csv" {
		t.Fatalf("files = %v", files)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded-consumed.golden.csv", files[1].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, all...)
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Bottles()) != len(c.Bottles()) || len(back.InCellar()) != len(c.InCellar()) {
		t.Errorf("round trip: %d/%d bottles, %d/%d in cellar", len(back.Bottles()), len(c.Bottles()), len(back.InCellar()), len(c.InCellar()))
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			continue
		}
		bw := wine(back, w.Name, w.Vintage)
		if bw == nil || bw.Colour != w.Colour || bw.Origin.Appellation != firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion) ||
			len(back.BottlesOf(bw.ID)) != len(c.BottlesOf(w.ID)) {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
	}
}

// A cellar with nothing removed gives one file.
func TestEncodeNoConsumedFile(t *testing.T) {
	c, _ := decode(t, "import.csv")
	files, _, err := Codec{}.Encode(c)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %d, %v", len(files), err)
	}
	files, _, err = Codec{}.Encode(cellar.New())
	if err != nil || len(files) != 1 || string(files[0].Data) != "\ufeff"+strings.Join(ImportHeader, ",")+"\n" {
		t.Errorf("empty cellar = %q, %v", files, err)
	}
}

func TestEncodeLosses(t *testing.T) {
	c := cellar.New()
	w, _ := c.AddWine(cellar.Wine{Name: "Mousseux", Vintage: 2020, Colour: cellar.ColourWhite, Style: cellar.StyleSparkling})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Location: cellar.Location{Path: []string{"Rack"}}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{Reason: cellar.RemovalGifted}})
	_, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"styles", "bottle locations", "removal reasons other than drunk"} {
		if !strings.Contains(got, want) {
			t.Errorf("no loss reported for %s:\n%s", want, got)
		}
	}
}

// OENARI's own sample files, saved in data/oenari from its support site.
func TestRealSamples(t *testing.T) {
	files := codectest.RealFiles(t, "oenari/oenari-import-sample.csv", "oenari/oenari-import-sample-consumed.csv")
	if m := (Codec{}).Detect(files); len(m) != 2 || m[0].Kind != KindImport || m[1].Kind != KindConsumed {
		t.Fatalf("detected as %+v", m)
	}
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if len(c.Bottles()) == 0 || len(c.InCellar()) == len(c.Bottles()) {
		t.Errorf("%d bottles, %d in the cellar; want some consumed", len(c.Bottles()), len(c.InCellar()))
	}
	blends := 0
	for _, w := range c.Wines() {
		if len(w.Varietals) > 1 {
			blends++
		}
	}
	if blends == 0 {
		t.Error("no blends: semicolon-separated grapes not split")
	}
}
