package cave

import (
	"fmt"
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
	c, rep := decode(t, "import.csv", "wine.csv")
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, rep := decode(t, "import.csv", "wine.csv")
	if n := len(c.Bottles()); n != 6+3+2+1+1+1+2 {
		t.Errorf("bottles %d; want 16", n)
	}

	vv := wineNamed(c, "Les Vieilles Vignes")
	if vv.Colour != cellar.ColourRed || vv.Origin.Appellation != "Gevrey-Chambertin" || vv.Origin.Subregion != "Côte de Nuits" ||
		vv.Origin.Classification != "Premier Cru" || vv.DrinkWindow == nil || vv.DrinkWindow.Until != 2032 {
		t.Errorf("wine = %+v", vv)
	}
	if bs := c.BottlesOf(vv.ID); len(bs) != 8 {
		t.Errorf("the Wine column's file didn't join its wine: %d bottles", len(bs))
	}
	b := c.BottlesOf(vv.ID)[0]
	if strings.Join(b.Location.Path, "|") != "Maison|Rack A" || b.Location.Grid == nil || b.Location.Grid.Row != 2 ||
		b.Purchase.Price.Minor != 4850 || b.Purchase.Source != "Wine shop" || b.Extras["cave:Tasting"] != "Lovely" {
		t.Errorf("bottle = %+v", b)
	}

	// No cuvee: the wine is named after its appellation.
	chablis := wineNamed(c, "Chablis")
	b = c.BottlesOf(chablis.ID)[0]
	if chablis.Colour != cellar.ColourWhite || b.Purchase.Price.Minor != 1250 || *b.Location.Grid != (cellar.Grid{Row: 3, Column: 4}) {
		t.Errorf("Chablis = %+v, %+v", chablis, b)
	}

	brut := wineNamed(c, "Brut")
	b = c.BottlesOf(brut.ID)[0]
	if brut.Vintage != cellar.NonVintage || brut.Colour != cellar.ColourRose || brut.Style != cellar.StyleSparkling ||
		b.SizeML != cellar.Magnum || strings.Join(b.Location.Path, "|") != "Rack B|0" || b.Location.Grid != nil || b.Purchase.Price.Minor != 3800 {
		t.Errorf("Brut = %+v, %+v", brut, b)
	}

	doux := wineNamed(c, "Doux")
	b = c.BottlesOf(doux.ID)[0]
	if doux.Vintage != cellar.NonVintage || doux.Colour != cellar.ColourWhite || doux.Style != cellar.StyleDessert ||
		len(doux.Varietals) != 2 || b.SizeML != cellar.Half || b.Purchase.Price.Minor != 125050 || strings.Join(b.Location.Path, "|") != "Floor" {
		t.Errorf("Doux = %+v, %+v", doux, b)
	}

	ries := wineNamed(c, "Riesling")
	b = c.BottlesOf(ries.ID)[0]
	if ries.Colour != "" || ries.Extras["cave:Color"] != "Purple" || ries.DrinkWindow != nil ||
		strings.Join(b.Location.Path, "|") != "Rack C|Top" || *b.Location.Grid != (cellar.Grid{Column: 5}) {
		t.Errorf("Riesling = %+v, %+v", ries, b)
	}

	sp := wineNamed(c, "Spätlese")
	b = c.BottlesOf(sp.ID)[0]
	if sp.Vintage != cellar.UnknownVintage || sp.Colour != cellar.ColourRed || b.SizeML != cellar.Standard ||
		strings.Join(b.Location.Path, "|") != "Rack C|41" || b.Location.Grid != nil {
		t.Errorf("Spätlese = %+v, %+v", sp, b)
	}

	if wineNamed(c, "Nobody") != nil {
		t.Error("row with no producer kept")
	}
	w := string(codectest.Warnings(rep))
	for _, want := range []string{"no producer", "unrecognised colour", "runs backwards", "Vintage", "invalid quantity", "unrecognised size", "past 40", "unrecognised slot"} {
		if !strings.Contains(w, want) {
			t.Errorf("no %q warning:\n%s", want, w)
		}
	}
}

func TestDetect(t *testing.T) {
	m := Codec{}.Detect(codectest.Files(t, "testdata", "import.csv", "wine.csv"))
	if len(m) != 2 || m[0].Kind != KindImport || m[0].Confidence != codec.Certain || m[1].Confidence != codec.Certain {
		t.Errorf("Detect = %+v", m)
	}
	// CellarTracker's export, which Cave also imports, isn't Cave's.
	ct := codec.File{Name: "ct.csv", Data: []byte("iWine,Wine,Vintage,Producer,Color,Location,Bin\n")}
	if m := (Codec{}).Detect([]codec.File{ct}); len(m) != 0 {
		t.Errorf("CellarTracker header claimed: %+v", m)
	}
	ploc := codec.File{Name: "Vins.csv", Data: []byte("Wine name;Vintage;Color;Stock;Producer;Cuvee;IdVin\n")}
	if m := (Codec{}).Detect([]codec.File{ploc}); len(m) != 0 {
		t.Errorf("Ploc's wines file claimed: %+v", m)
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, "import.csv", "wine.csv")
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "cave-import.csv" {
		t.Fatalf("files = %v", files)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, "import.csv", "wine.csv")
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(files); len(m) != 1 || m[0].Confidence != codec.Certain {
		t.Fatalf("export detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Bottles()) != len(c.Bottles()) {
		t.Errorf("round trip: %d/%d bottles", len(back.Bottles()), len(c.Bottles()))
	}
	where := func(c *cellar.Cellar) map[string]int {
		out := map[string]int{}
		for _, b := range c.Bottles() {
			out[fmt.Sprint(c.Wine(b.WineID).Name, b.Location.Path, b.Location.Grid, b.SizeML)]++
		}
		return out
	}
	if a, b := fmt.Sprint(where(c)), fmt.Sprint(where(back)); a != b {
		t.Errorf("places changed:\n%s\n%s", a, b)
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Colour != w.Colour || bw.Style != w.Style ||
			(w.DrinkWindow == nil) != (bw.DrinkWindow == nil) || bw.Origin.Classification != w.Origin.Classification {
			t.Errorf("wine %q didn't survive: %+v", w.Name, bw)
		}
	}
}

func TestFormatPlace(t *testing.T) {
	for _, tc := range []struct {
		loc                   cellar.Location
		home, rack, row, slot string
		ok                    bool
	}{
		{cellar.Location{}, "", "", "", "", true},
		{cellar.Location{Path: []string{"Floor"}}, "", "Floor", "", "", true},
		{cellar.Location{Path: []string{"Rack A"}, Grid: &cellar.Grid{Row: 2, Column: 3}}, "", "Rack A", "2", "3", true},
		{cellar.Location{Path: []string{"Maison", "Rack A"}, Grid: &cellar.Grid{Row: 2}}, "Maison", "Rack A", "2", "", true},
		{cellar.Location{Path: []string{"Cellar", "B4"}}, "", "Cellar", "B4", "", true},
		{cellar.Location{Path: []string{"House", "Cool Room", "Rack 2", "Top"}}, "House", "Cool Room / Rack 2", "Top", "", true},
		{cellar.Location{Path: []string{"Rack"}, Grid: &cellar.Grid{Row: 41, Column: 2, Depth: 1}}, "", "Rack", "", "2", false},
		{cellar.Location{Grid: &cellar.Grid{Row: 1}}, "", "", "", "", false},
		{cellar.Location{Path: []string{strings.Repeat("x", 41)}}, "", strings.Repeat("x", 41), "", "", false},
	} {
		home, rack, row, slot, ok := formatPlace(tc.loc)
		if home != tc.home || rack != tc.rack || row != tc.row || slot != tc.slot || ok != tc.ok {
			t.Errorf("formatPlace(%+v) = %q %q %q %q %v", tc.loc, home, rack, row, slot, ok)
		}
	}
}

func TestEncodeColoursAndLosses(t *testing.T) {
	c := cellar.New()
	add := func(name string, col cellar.Colour, st cellar.Style, v cellar.Vintage) {
		w, _ := c.AddWine(cellar.Wine{Name: name, Vintage: v, Colour: col, Style: st})
		c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: cellar.Standard, Notes: "note"})
	}
	add("Tinto", cellar.ColourRed, cellar.StyleStill, 2020)
	add("Espumoso", cellar.ColourRose, cellar.StyleSparkling, 2020)
	add("Ramato", cellar.ColourOrange, cellar.StyleStill, 2020)
	add("Fino", cellar.ColourWhite, cellar.StyleFortified, cellar.UnknownVintage)
	w, _ := c.AddWine(cellar.Wine{Name: "Gone", Vintage: 2020})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	out := string(files[0].Data)
	// No producer: the wine's name stands in, so Cave doesn't skip it.
	for _, want := range []string{"\nTinto,,2020,Red,", "\nEspumoso,,2020,Rose Sparkling,", "\nRamato,,2020,Orange,", "\nFino,,,White Fortified,"} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Gone") {
		t.Error("removed bottle exported")
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"removed bottles", "unknown vintage", "colours of sparkling", "orange wines", "bottle notes"} {
		if !strings.Contains(got, want) {
			t.Errorf("no loss reported for %s:\n%s", want, got)
		}
	}
}

// TestEncodeLimits checks the guide's limits: at most 1000 bottles on a
// line and 5000 lines in a file.
func TestEncodeLimits(t *testing.T) {
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
	big, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Big", Vintage: 2020})
	for range MaxPerLine + 1 {
		c.AddBottle(cellar.Bottle{WineID: big.ID, SizeML: cellar.Standard})
	}
	for i := range MaxLines - 1 {
		w, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: fmt.Sprint("Wine ", i), Vintage: 2020})
		c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: cellar.Standard})
	}
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "cave-import-1.csv" || files[1].Name != "cave-import-2.csv" {
		t.Fatalf("%d files", len(files))
	}
	first := strings.Split(strings.TrimSpace(string(files[0].Data)), "\n")
	if len(first) != MaxLines || !strings.Contains(first[1], ",Big,") || !strings.Contains(first[1], ",1000,") || !strings.Contains(first[2], ",Big,") || !strings.Contains(first[2], ",1,") {
		t.Errorf("%d lines; first lines %q", len(first), first[:3])
	}
	if !strings.Contains(string(codectest.Warnings(rep)), "split into 2 files") {
		t.Errorf("no split warning: %s", codectest.Warnings(rep))
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil || len(back.Bottles()) != len(c.Bottles()) {
		t.Errorf("decoded %v bottles of %d: %v", len(back.Bottles()), len(c.Bottles()), err)
	}
}

// Cave's example file, saved in data/cave from its website.
func TestRealExample(t *testing.T) {
	files := codectest.RealFiles(t, "cave/cave-example.csv")
	if m := (Codec{}).Detect(files); len(m) != 1 || m[0].Confidence != codec.Certain {
		t.Fatalf("Detect = %+v", m)
	}
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	// The guide: "Import 46 bottles", a magnum and a half bottle, and
	// Rack C's Riesling in slot 1.
	if n := len(c.Bottles()); n != 46 {
		t.Errorf("%d bottles; want 46", n)
	}
	sizes := map[int]int{}
	for _, b := range c.Bottles() {
		sizes[b.SizeML]++
	}
	if sizes[cellar.Magnum] != 1 || sizes[cellar.Half] != 1 {
		t.Errorf("sizes = %v", sizes)
	}
	r := c.BottlesOf(wineNamed(c, "Riesling").ID)[0]
	if strings.Join(r.Location.Path, "|") != "Rack C" || *r.Location.Grid != (cellar.Grid{Row: 1, Column: 1}) {
		t.Errorf("Riesling at %+v", r.Location)
	}
}

func TestSize(t *testing.T) {
	warn := func(field, format string, args ...any) { t.Errorf(format, args...) }
	for in, want := range map[string]int{
		"": 750, "750": 750, "50": 50, "30": 30000, // Cave: under 50 is litres "1.5": 1500, "0,375": 375, "75cl": 750, "1.5L": 1500,
		"Magnum": 1500, "Double Magnum": 3000, "Demi": 375, "Piccolo": cellar.Piccolo,
	} {
		if got := size(in, warn); got != want {
			t.Errorf("size(%q) = %d; want %d", in, got, want)
		}
	}
}
