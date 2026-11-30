package invintory

import (
	"strings"
	"testing"
	"time"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

var all = []string{"by-bottle.csv", "by-label.csv", "past-by-bottle.csv", "past-by-label.csv"}

func decode(t *testing.T, names ...string) (*cellar.Cellar, *codec.Report) {
	t.Helper()
	c, rep, err := Codec{}.Decode(codectest.Files(t, "testdata", names...))
	if err != nil {
		t.Fatal(err)
	}
	return c, rep
}

func TestDecodeGolden(t *testing.T) {
	c, rep := decode(t, all...)
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, _ := decode(t, all...)
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 7 || in != 4 {
		t.Fatalf("bottles %d, in cellar %d; want 7, 4", n, in)
	}
	var riesling, cremant *cellar.Wine
	for _, w := range c.Wines() {
		switch w.Name {
		case "Riesling Grand Cru":
			riesling = w
		case "Crémant Rosé":
			cremant = w
		}
	}
	if riesling == nil || cremant == nil {
		t.Fatal("producer prefix not stripped from wine names")
	}
	if riesling.Origin.Appellation != "Grand Cru Schlossberg" {
		t.Errorf("subregion not merged from by-label: %+v", riesling.Origin)
	}
	if riesling.MarketValue == nil || riesling.MarketValue.String() != "55.00 USD" {
		t.Errorf("market value %v", riesling.MarketValue)
	}
	if cremant.Vintage != cellar.NonVintage || cremant.Colour != cellar.ColourRose || cremant.Style != cellar.StyleSparkling {
		t.Errorf("crémant = %v %v %v", cremant.Vintage, cremant.Colour, cremant.Style)
	}
	if cremant.MarketValue != nil {
		t.Error("magnum price became the wine's standard-bottle price")
	}
	for _, b := range c.Bottles() {
		switch b.ExternalIDs["invintory"] {
		case "012345":
			if b.Purchase == nil || b.Purchase.Date.String() != "2026-11-22" || b.Purchase.Source != "Corner Shop" {
				t.Errorf("purchase = %+v", b.Purchase)
			}
		case "100002":
			if b.Purchase != nil || b.Notes != "" {
				t.Errorf("0.00 price or whitespace note kept: %+v %q", b.Purchase, b.Notes)
			}
			if strings.Join(b.Location.Path, "/") != "Tall Fridge/Top" {
				t.Errorf("path %v", b.Location.Path)
			}
		case "100003":
			if b.SizeML != 1500 || strings.Join(b.Location.Path, "/") != "Tall Fridge/Rack A" || *b.Location.Grid != (cellar.Grid{Row: 2, Column: 3, Depth: 1}) {
				t.Errorf("magnum bottle = %d %v %+v", b.SizeML, b.Location.Path, b.Location.Grid)
			}
			if b.Notes != "Bought for\na party" || strings.Join(b.Tags, "|") != "party|fizz" {
				t.Errorf("notes %q tags %v", b.Notes, b.Tags)
			}
			if b.Extras["invintory:Market Price (USD)"] != "40.00" {
				t.Errorf("magnum market price not kept: %v", b.Extras)
			}
		case "000111":
			r := b.Removal
			if r == nil || r.Reason != cellar.RemovalDrunk || r.Date.String() != "2026-11-22" || !strings.HasPrefix(r.Note, "With friends") {
				t.Errorf("removal = %+v", r)
			}
			if len(b.Tastings) != 1 || b.Tastings[0].Rating.Label != "Loved" || b.Tastings[0].Rating.Note != "Would buy again" || b.Tastings[0].Note != "Lime, petrol" {
				t.Errorf("tasting = %+v", b.Tastings)
			}
		case "000112":
			if b.Removal.Reason != cellar.RemovalGifted {
				t.Errorf("reason %q", b.Removal.Reason)
			}
		case "000113":
			if b.Removal.Reason != cellar.RemovalOther || !strings.Contains(b.Removal.Note, "Poured down the sink") {
				t.Errorf("unknown reason not kept: %+v", b.Removal)
			}
		}
	}
}

func TestLabelsAlone(t *testing.T) {
	c, _ := decode(t, "by-label.csv", "past-by-label.csv")
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 7 || in != 4 {
		t.Errorf("bottles %d, in cellar %d; want 7, 4", n, in)
	}
}

func TestDetect(t *testing.T) {
	files := codectest.Files(t, "testdata", all...)
	files[3].Name = "something.csv" // without "past" in the name, a by-label file reads as current
	var kinds []string
	for _, m := range (Codec{}).Detect(files) {
		kinds = append(kinds, m.Kind)
	}
	if strings.Join(kinds, ",") != "bottles,labels,past-bottles,labels" {
		t.Errorf("kinds = %v", kinds)
	}
	if _, _, err := (Codec{}).Decode([]codec.File{{Name: "x.csv", Data: []byte("a,b\n1,2\n")}}); err == nil {
		t.Error("decoded a non-InVintory file")
	}
}

func TestEncodeGolden(t *testing.T) {
	Now = func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }
	defer func() { Now = time.Now }()
	c, _ := decode(t, all...)
	c.AddBottle(cellar.Bottle{WineID: c.Bottles()[0].WineID, Removal: &cellar.Removal{}}) // removed, no date
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
	if !strings.Contains(string(files[0].Data), "2026-11-28") {
		t.Error("undated removal not given today's date")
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
	back, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if len(back.Bottles()) != len(c.Bottles()) || len(back.InCellar()) != len(c.InCellar()) || len(back.Wines()) != len(c.Wines()) {
		t.Errorf("round trip: %d/%d bottles, %d/%d in cellar, %d/%d wines",
			len(back.Bottles()), len(c.Bottles()), len(back.InCellar()), len(c.InCellar()), len(back.Wines()), len(c.Wines()))
	}
	grids := 0
	for _, b := range back.Bottles() {
		if b.Location.Grid != nil {
			grids++
			if *b.Location.Grid != (cellar.Grid{Row: 2, Column: 3, Depth: 1}) || strings.Join(b.Location.Path, "/") != "Tall Fridge/Rack A" {
				t.Errorf("grid round trip: %v %+v", b.Location.Path, b.Location.Grid)
			}
		}
	}
	if grids != 1 {
		t.Errorf("%d bottles with a grid after the round trip; want 1", grids)
	}
}

func TestTypeMapping(t *testing.T) {
	for _, s := range []string{"red", "white", "rose", "orange", "rose_sparkling", "red_sparkling", "fortified", "dessert", "sake", "distillate"} {
		c, st := parseType(s)
		back := formatType(c, st)
		c2, st2 := parseType(back)
		if c != c2 || st != st2 {
			t.Errorf("%s -> %v/%v -> %q -> %v/%v", s, c, st, back, c2, st2)
		}
	}
	if c, s := parseType("sparkling"); c != cellar.ColourWhite || s != cellar.StyleSparkling {
		t.Errorf("sparkling = %v %v", c, s)
	}
}

// TestRealExports runs against the real exports in data/invintory when
// present. Expected counts come from profiling those files.
func TestRealExports(t *testing.T) {
	files := codectest.RealFiles(t, "invintory/by-bottle.csv", "invintory/by-label.csv",
		"invintory/past-bottles-by-bottle.csv", "invintory/past-bottles-by-label.csv")
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("%d warnings, first: %v", len(rep.Warnings), rep.Warnings[0])
	}
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 651 || in != 550 {
		t.Errorf("bottles %d, in cellar %d; want 651, 550", n, in)
	}
	nv := 0
	for _, b := range c.InCellar() {
		if c.Wine(b.WineID).Vintage == cellar.NonVintage {
			nv++
		}
	}
	if nv != 61 {
		t.Errorf("NV bottles in cellar = %d; want 61", nv)
	}
	labelsOnly, _, err := Codec{}.Decode(codectest.RealFiles(t, "invintory/by-label.csv"))
	if err != nil || len(labelsOnly.Bottles()) != 550 {
		t.Errorf("by-label alone: %v bottles, %v", len(labelsOnly.Bottles()), err)
	}
}
