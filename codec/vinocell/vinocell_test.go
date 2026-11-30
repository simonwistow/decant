package vinocell

import (
	"fmt"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/internal/codectest"
)

var all = []string{"export-wines.csv", "export-bottles-stored.csv", "export-bottles-gone.csv", "export-ratings.csv"}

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
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 8 || in != 5 {
		t.Fatalf("bottles %d, in cellar %d; want 8, 5", n, in)
	}
	if len(c.Wines()) != 4 {
		t.Errorf("wines %d; want 4 (champagne, sauternes, pinot, rosato with no bottles)", len(c.Wines()))
	}
	if !strings.Contains(string(codectest.Warnings(rep)), "New wine") {
		t.Error("New wine placeholder not reported")
	}
	champ := wineNamed(c, "Maison Fictive")
	if champ == nil || champ.Vintage != cellar.NonVintage || champ.Style != cellar.StyleSparkling || champ.Colour != cellar.ColourWhite {
		t.Fatalf("champagne = %+v", champ)
	}
	if champ.Extras["vinocell:Sweetness"] != "Brut" || champ.Extras["vinocell:Subcategory"] != "Champagne" {
		t.Errorf("extras = %v", champ.Extras)
	}
	s := wineNamed(c, "Grand Vin, Sauternes")
	if s.Style != cellar.StyleDessert || s.ABV != 13.5 || s.Origin.Appellation != "Sauternes" || s.Notes != "A treat" || s.ExternalIDs["upc"] != "3760000000001" {
		t.Errorf("sauternes = %+v", s)
	}
	if *s.DrinkWindow != (cellar.YearRange{From: 2020, Until: 2050}) || *s.PeakWindow != (cellar.YearRange{From: 2030, Until: 2045}) {
		t.Errorf("windows %v %v", s.DrinkWindow, s.PeakWindow)
	}
	if s.Extras["vinocell:Favorite"] != "Yes" || s.Extras["vinocell:Opening time"] != "1h30min" {
		t.Errorf("sauternes extras %v", s.Extras)
	}
	if len(s.Ratings) != 2 || s.Ratings[0].Source != "Wine Spectator" || s.Ratings[0].Score != 95 || s.Ratings[1].Score != 17 || s.Ratings[1].Max != 20 {
		t.Errorf("ratings = %+v", s.Ratings)
	}
	if p := wineNamed(c, "Reserve"); p.Origin.Country != "United States" || p.MarketValue.String() != "32.50 USD" {
		t.Errorf("pinot = %+v", p)
	}
	reasons := map[cellar.RemovalReason]int{}
	for _, b := range c.Bottles() {
		if b.Removal != nil {
			reasons[b.Removal.Reason]++
			if b.Removal.Reason == cellar.RemovalGifted && b.Removal.Recipient != "Sam" {
				t.Errorf("recipient %q", b.Removal.Recipient)
			}
			if b.Removal.Reason == cellar.RemovalDrunk && (b.Removal.Date.String() != "2026-11-20" || b.Removal.Note != "New Year") {
				t.Errorf("drunk = %+v", b.Removal)
			}
		}
		if b.SizeML == cellar.Magnum {
			if strings.Join(b.Location.Path, "/") != "Cellar/Top" || b.Purchase.Source != "Wine Shop" || b.Purchase.Price.String() != "90.00 USD" || b.AddedOn.String() != "2025-03-02" {
				t.Errorf("magnum = %+v %+v", b.Location, b.Purchase)
			}
		}
	}
	if reasons[cellar.RemovalDrunk] != 1 || reasons[cellar.RemovalGifted] != 1 || reasons[""] != 1 {
		t.Errorf("reasons = %v (Removed is an unspecified reason)", reasons)
	}
}

func TestWinesFileAlone(t *testing.T) {
	c, rep := decode(t, "export-wines.csv")
	if n := len(c.Bottles()); n != 5 {
		t.Errorf("bottles %d; want 5", n)
	}
	if !strings.Contains(string(codectest.Warnings(rep)), "several places") {
		t.Error("no warning for a wine in two locations")
	}
	for _, b := range c.Bottles() {
		if c.Wine(b.WineID).Name == "Grand Vin, Sauternes" && strings.Join(b.Location.Path, "/") != "Cellar/Bottom" {
			t.Errorf("single location not used: %v", b.Location.Path)
		}
	}
}

func TestDayFirstDates(t *testing.T) {
	c, _ := decode(t, "dayfirst-bottles-stored.csv")
	var got []string
	for _, b := range c.Bottles() {
		got = append(got, b.AddedOn.String())
	}
	if strings.Join(got, ",") != "2026-11-28,2026-04-03" {
		t.Errorf("dates = %v; 28/11/26 should make the file day-first", got)
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, all...)
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "vinocell-import.csv" {
		t.Fatalf("files = %v", files)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

// TestEncodeVocabulary checks every closed column holds only the values
// VinoCell's import instructions allow, for every colour and style.
func TestEncodeVocabulary(t *testing.T) {
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "P"})
	colours := []cellar.Colour{"", cellar.ColourRed, cellar.ColourWhite, cellar.ColourRose, cellar.ColourOrange}
	styles := []cellar.Style{"", cellar.StyleStill, cellar.StyleSparkling, cellar.StyleFortified, cellar.StyleDessert, cellar.StyleSake, cellar.StyleSpirit, cellar.StyleOther}
	for _, col := range colours {
		for _, st := range styles {
			c.AddWine(cellar.Wine{ProducerID: p.ID, Name: fmt.Sprintf("%s %s", col, st) + " x", Colour: col, Style: st,
				Origin: cellar.Origin{Country: "United States", Appellation: "Porto"}})
		}
	}
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	tab, err := tabular.Read(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(tab.Header, ",") != strings.Join(ImportHeader, ",") {
		t.Fatal("header changed")
	}
	closed := map[string][]string{
		"Category":      {"Red wine", "Rose wine", "White wine", "Spirit", "Fermented (others)", "Beer"},
		"Subcategory":   subcategories,
		"Specialty":     specialties,
		"Sweetness":     sweetnesses,
		"Effervescence": effervescences,
	}
	for r := range tab.Rows() {
		for col, list := range closed {
			if v := r.Get(col); v != "" && allowed(list, v) != v {
				t.Errorf("line %d: %s = %q is not allowed", r.Line, col, v)
			}
		}
		if r.Get("Country") != "United States of America" {
			t.Errorf("country %q", r.Get("Country"))
		}
	}
}

func TestEncodeSplitsLargeCellars(t *testing.T) {
	c := cellar.New()
	for i := range MaxRows + 1 {
		c.AddWine(cellar.Wine{Name: fmt.Sprintf("Wine %d", i)})
	}
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "vinocell-import-1.csv" || files[1].Name != "vinocell-import-2.csv" {
		t.Fatalf("files = %d", len(files))
	}
	for i, want := range []int{MaxRows, 1} {
		tab, _ := tabular.Read(files[i])
		n := 0
		for range tab.Rows() {
			n++
		}
		if n != want {
			t.Errorf("file %d has %d rows; want %d", i+1, n, want)
		}
	}
	if !strings.Contains(string(codectest.Warnings(rep)), "split into 2 files") {
		t.Error("split not reported")
	}
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, all...)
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
	if len(back.Bottles()) != len(c.Bottles()) || len(back.InCellar()) != len(c.InCellar()) || len(back.Wines()) != len(c.Wines()) {
		t.Errorf("round trip: %d/%d bottles, %d/%d in cellar, %d/%d wines",
			len(back.Bottles()), len(c.Bottles()), len(back.InCellar()), len(c.InCellar()), len(back.Wines()), len(c.Wines()))
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Colour != w.Colour || bw.Style != w.Style || bw.ABV != w.ABV {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
	}
}

func TestRealExports(t *testing.T) {
	files := codectest.RealFiles(t, "vinocell/export-wines.csv", "vinocell/export-bottles-stored.csv",
		"vinocell/export-bottles-gone.csv", "vinocell/export-ratings.csv")
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0].Message, "New wine") {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 8 || in != 7 {
		t.Errorf("bottles %d, in cellar %d; want 8, 7", n, in)
	}
}
