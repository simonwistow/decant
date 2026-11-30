package cellartracker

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

func wineByCT(c *cellar.Cellar, id string) *cellar.Wine {
	for _, w := range c.Wines() {
		if w.ExternalIDs["cellartracker"] == id {
			return w
		}
	}
	return nil
}

func TestDecodeGolden(t *testing.T) {
	c, rep := decode(t, "bottle-level.csv", "list.csv")
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeDetails(t *testing.T) {
	c, rep := decode(t, "bottle-level.csv", "list.csv")
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 5 || in != 3 {
		t.Fatalf("bottles %d, in cellar %d; want 5, 3 (the list must not add bottles)", n, in)
	}
	w := wineByCT(c, "900001")
	if w.Name != "Grand Vin" || w.Origin.Appellation != "Margaux" || w.Origin.Subregion != "Médoc" || w.Origin.Vineyard != "" {
		t.Errorf("wine = %q %+v (Windows-1252 accents, Unknown placeholder)", w.Name, w.Origin)
	}
	if c.Producer(w.ProducerID).SortName != "Exemple, Château" {
		t.Error("SortProducer lost")
	}
	if w.MarketValue == nil || w.MarketValue.String() != "120.00 USD" {
		t.Errorf("valuation from the list = %v", w.MarketValue)
	}
	scores := map[string]cellar.Rating{}
	for _, r := range w.Ratings {
		scores[r.Source] = r
	}
	if scores["WA"].Score != 96 || scores["JR"].Score != 17.5 || scores["JR"].Max != 20 || scores["CT"].Score != 92.4 || scores["me"].Score != 93 || scores["WS"].Label != "94-96" {
		t.Errorf("ratings = %+v", w.Ratings)
	}
	nv := wineByCT(c, "900002")
	if nv.Vintage != cellar.NonVintage || nv.Colour != cellar.ColourWhite || nv.Style != cellar.StyleSparkling || nv.Origin.Subregion != "" {
		t.Errorf("NV wine = %v %v %v %+v", nv.Vintage, nv.Colour, nv.Style, nv.Origin)
	}
	rosato := wineByCT(c, "900003")
	if rosato.Origin.Region != "" || rosato.DrinkWindow != nil {
		t.Errorf("region repeating country, or 9999 window, kept: %+v %v", rosato.Origin, rosato.DrinkWindow)
	}
	if ov := wineByCT(c, "900004"); ov.Origin.Country != "United States" || ov.Origin.Vineyard != "Hollow Oak Vineyard" {
		t.Errorf("USA not normalised: %+v", ov.Origin)
	}
	for _, b := range c.Bottles() {
		switch b.ExternalIDs["cellartracker-barcode"] {
		case "0100000001":
			p := b.Purchase
			if p == nil || p.Date.String() != "2019-03-02" || p.DeliveryDate.String() != "2019-03-09" || p.Price.String() != "95.50 USD" || p.Source != "Fine Wines Ltd" || p.Note != "Futures" {
				t.Errorf("purchase = %+v", p)
			}
			if strings.Join(b.Location.Path, "/") != "Cellar/Rack 3" || b.Notes != "Lot 7" {
				t.Errorf("location %v notes %q", b.Location.Path, b.Notes)
			}
		case "0100000002":
			if b.SizeML != 1500 || b.Purchase != nil {
				t.Errorf("magnum: %d %+v (Unknown store and 0 cost are placeholders)", b.SizeML, b.Purchase)
			}
		case "0100000003":
			r := b.Removal
			if r == nil || r.Reason != cellar.RemovalDrunk || r.Date.String() != "2026-11-28" || r.Note != "Birthday" {
				t.Errorf("removal = %+v", r)
			}
			if b.Extras["cellartracker:ConsumptionType"] != "Drank from my cellar" {
				t.Errorf("raw consumption type not kept: %v", b.Extras)
			}
		case "0100000004":
			if b.Removal.Reason != cellar.RemovalSold || b.Removal.Revenue.String() != "40.00 USD" {
				t.Errorf("sale = %+v", b.Removal)
			}
		case "0100000005":
			if !b.InCellar() || len(b.Tags) != 1 || b.Tags[0] != "pending" {
				t.Errorf("pending bottle = %+v", b)
			}
		}
	}
	if got := string(codectest.Warnings(rep)); !strings.Contains(got, "pending") {
		t.Errorf("no warning about the pending bottle: %s", got)
	}
}

func TestListAlone(t *testing.T) {
	c, _ := decode(t, "list.csv")
	if n := len(c.Bottles()); n != 4 {
		t.Errorf("bottles %d; want 4 (2 + 1 + 1 pending)", n)
	}
	w := wineByCT(c, "900005")
	if w.Name != "Fetească Albă" || c.Producer(w.ProducerID).Name != "Crama Fictivă" {
		t.Errorf("HTML entities not decoded: %q / %q", w.Name, c.Producer(w.ProducerID).Name)
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, "bottle-level.csv", "list.csv")
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	codectest.Golden(t, "testdata/encoded.golden.csv", files[0].Data)
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, "bottle-level.csv", "list.csv")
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
	if len(back.Bottles()) != len(c.Bottles()) || len(back.InCellar()) != len(c.InCellar()) {
		t.Errorf("round trip: %d/%d bottles, %d/%d in cellar", len(back.Bottles()), len(c.Bottles()), len(back.InCellar()), len(c.InCellar()))
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			continue
		}
		bw := wineByCT(back, w.ExternalIDs["cellartracker"])
		if bw == nil || bw.Name != w.Name || bw.Vintage != w.Vintage || bw.Colour != w.Colour || bw.Style != w.Style {
			t.Errorf("wine %s didn't survive: %+v", w.ExternalIDs["cellartracker"], bw)
		}
	}
	for _, b := range back.Bottles() {
		if b.Removal != nil && b.Removal.Reason == cellar.RemovalSold && b.Removal.Revenue.String() != "40.00 USD" {
			t.Errorf("sale revenue lost: %+v", b.Removal)
		}
	}
}

func TestTypes(t *testing.T) {
	cases := map[string][2]string{
		"Red": {"red", "still"}, "White - Sparkling": {"white", "sparkling"}, "Rosé - Sparkling": {"rose", "sparkling"},
		"White - Sweet/Dessert": {"white", "dessert"}, "Red - Fortified": {"red", "fortified"},
	}
	for in, want := range cases {
		c, s := parseType(in, "", "")
		if string(c) != want[0] || string(s) != want[1] {
			t.Errorf("%s = %s %s", in, c, s)
		}
		if back := formatType(c, s); back != in && !(in == "Red" && back == "Red") {
			t.Errorf("%s -> %s", in, back)
		}
	}
	if c, s := parseType("", "White", "Sparkling"); c != cellar.ColourWhite || s != cellar.StyleSparkling {
		t.Errorf("Color/Category fallback = %s %s", c, s)
	}
}

func TestRealExports(t *testing.T) {
	files := codectest.RealFiles(t, "cellartracker/bottle-level.csv", "cellartracker/bottles.csv")
	c, rep, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if n, in := len(c.Bottles()), len(c.InCellar()); n != 8 || in != 7 {
		t.Errorf("bottles %d, in cellar %d; want 8, 7", n, in)
	}
	if len(c.Wines()) != 6 {
		t.Errorf("wines %d; want 6", len(c.Wines()))
	}
}

func TestHundredPointScale(t *testing.T) {
	cases := []struct {
		r    cellar.Rating
		want string
		ok   bool
	}{
		{cellar.Rating{Score: 4.5, Max: 5}, "90", true},
		{cellar.Rating{Score: 17, Max: 20}, "85", true},
		{cellar.Rating{Score: 93}, "93", true},
		{cellar.Rating{Label: "Loved"}, "", false},
	}
	for _, c := range cases {
		got, ok := hundred(c.r)
		if got != c.want || ok != c.ok {
			t.Errorf("hundred(%+v) = %q, %v; want %q, %v", c.r, got, ok, c.want, c.ok)
		}
	}
}

// A consumption type CellarTracker wrote is written back unchanged while
// the reason still matches it, and replaced once the reason has changed.
func TestConsumptionTypeRoundTrip(t *testing.T) {
	c := cellar.New()
	w, _ := c.AddWine(cellar.Wine{Name: "W", Vintage: 2020})
	raw := map[string]string{"cellartracker:ConsumptionType": "Drank away from home"}
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{Reason: cellar.RemovalDrunk}, Extras: raw})
	c.AddBottle(cellar.Bottle{WineID: w.ID, Removal: &cellar.Removal{Reason: cellar.RemovalGifted}, Extras: raw})
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	out := string(files[0].Data)
	if !strings.Contains(out, "Drank away from home") || !strings.Contains(out, "Gave away") || strings.Count(out, "Drank away from home") != 1 {
		t.Errorf("export:\n%s", out)
	}
}
