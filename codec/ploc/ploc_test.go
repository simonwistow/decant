package ploc

import (
	"fmt"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

var all = []string{"Vins.csv", "Caves.csv", "Achats-Consos.csv"}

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
	ex := wineNamed(c, "Château Exemple")
	if ex == nil || ex.Colour != cellar.ColourRed || ex.Origin.Appellation != "Pauillac" || ex.Origin.Classification != "5ème Cru Classé" ||
		len(ex.Varietals) != 2 || ex.Varietals[0] != (cellar.Varietal{Grape: "Cabernet Sauvignon", Percent: 80}) ||
		*ex.DrinkWindow != (cellar.YearRange{From: 2025, Until: 2035}) || ex.ABV != 13.5 || ex.MarketValue.Minor != 9000 ||
		len(ex.Ratings) != 1 || ex.Ratings[0] != (cellar.Rating{Source: "me", Score: 17, Max: 20}) || ex.Notes != "Lovely" ||
		ex.ExternalIDs[Name] != "AAAAAAAA-1111-4111-8111-000000000001" || ex.Extras["ploc:Reference"] != "REF-1" {
		t.Errorf("Exemple = %+v", ex)
	}
	// Two sizes of one wine are one decant wine: 3 bottles, a half and the
	// one drunk.
	bs := c.BottlesOf(ex.ID)
	if len(bs) != 5 {
		t.Fatalf("%d bottles of Exemple; want 5", len(bs))
	}
	drunk, placed, bought, halves := 0, 0, 0, 0
	for _, b := range bs {
		if b.Removal != nil {
			drunk++
			if b.Removal.Reason != cellar.RemovalDrunk || b.Removal.Date.String() != "2025-06-28" || b.Removal.Note != "Anniversary dinner" ||
				len(b.Tastings) != 1 || b.Tastings[0].Note != "Still fresh" || b.Purchase == nil {
				t.Errorf("drunk bottle = %+v", b)
			}
		}
		if b.Location.Grid != nil {
			placed++
			if b.Location.Path[0] != "Column A - Bordeaux" || b.Removal != nil {
				t.Errorf("placed bottle = %+v", b)
			}
		}
		if p := b.Purchase; p != nil {
			bought++
			if p.Price.Minor != 4500 || p.Price.Currency != "GBP" || p.Source != "Wine Merchant" || p.Date.String() != "2024-03-12" {
				t.Errorf("purchase = %+v", p)
			}
		}
		if b.SizeML == cellar.Half {
			halves++
		}
		if strings.Join(b.Tags, "|") != "Dinner|Keep" && b.SizeML == cellar.Standard {
			t.Errorf("tags = %v", b.Tags)
		}
	}
	if drunk != 1 || placed != 2 || bought != 4 || halves != 1 {
		t.Errorf("drunk %d, placed %d, bought %d, halves %d", drunk, placed, bought, halves)
	}

	brut := wineNamed(c, "Brut Exemple")
	if brut.Vintage != cellar.UnknownVintage || brut.Style != cellar.StyleSparkling || brut.Origin.Designation != "Réserve" {
		t.Errorf("Brut = %+v", brut)
	}
	if bs := c.BottlesOf(brut.ID); len(bs) != 2 || bs[0].SizeML != cellar.Magnum || bs[1].Location.Grid.Column != 3 {
		t.Errorf("Brut bottles = %+v", bs)
	}

	doux := wineNamed(c, "Clos Doux")
	bs = c.BottlesOf(doux.ID)
	if len(bs) != 2 || bs[0].Removal.Reason != cellar.RemovalSold || bs[0].Removal.Revenue.Minor != 12000 ||
		bs[0].Removal.Revenue.Currency != "EUR" || doux.Ratings[0].Score != 14.5 || doux.DrinkWindow.From != 2030 || doux.DrinkWindow.Until != 0 {
		t.Errorf("Doux = %+v, %+v", doux, bs)
	}

	// More purchases than bottles: the latest go to the bottles held.
	prices := []string{}
	for _, b := range c.BottlesOf(brut.ID) {
		prices = append(prices, b.Purchase.Source+" "+b.Purchase.Price.Amount())
	}
	if strings.Join(prices, ",") != "Early shop 50.00,Late shop 80.00" {
		t.Errorf("Brut purchases = %v", prices)
	}
	// A wine with no IdVin takes none of the empty slots.
	if b := c.BottlesOf(wineNamed(c, "No Id Wine").ID)[0]; !b.Location.IsZero() {
		t.Errorf("No Id Wine placed at %+v", b.Location)
	}

	odd := wineNamed(c, "Purple Thing")
	if odd.Extras["ploc:Color"] != "Purple" || c.BottlesOf(odd.ID)[0].SizeML != cellar.Standard {
		t.Errorf("odd = %+v", odd)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"unrecognised colour", "unrecognised format", "3 slots for 2 bottles", "aren't in the wines file"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q warning:\n%s", want, got)
		}
	}
}

func TestDetect(t *testing.T) {
	m := Codec{}.Detect(codectest.Files(t, "testdata", all...))
	kinds := []string{}
	for _, x := range m {
		kinds = append(kinds, x.Kind)
	}
	if strings.Join(kinds, ",") != "wines,cellars,history" {
		t.Errorf("Detect = %+v", m)
	}
	for _, h := range []string{"Wine;Vintage;Stock\n", "Wine name;Producer;Quantity\n", "Nom du vin;Millésime;Stock;IdVin\n", "Wine name;Vintage;IdVin\n"} {
		m := (Codec{}).Detect([]codec.File{{Name: "x.csv", Data: []byte(h)}})
		if (len(m) == 1) != strings.Contains(h, "Stock;IdVin") {
			t.Errorf("%q: %+v", h, m)
		}
	}
	if _, _, err := (Codec{}).Decode(codectest.Files(t, "testdata", "Caves.csv")); err == nil || !strings.Contains(err.Error(), "Vins.csv") {
		t.Errorf("slots alone: %v", err)
	}
}

func TestDates(t *testing.T) {
	day := dateReader([]string{"03/04/2025", "28/06/2025"})
	month := dateReader([]string{"03/04/2025", "06/28/2025"})
	for _, tc := range []struct {
		read func(string) (*cellar.Date, bool)
		in   string
		want string
	}{
		{day, "03/04/2025", "2025-04-03"}, {month, "03/04/2025", "2025-03-04"}, {month, "06/28/2025", "2025-06-28"},
		{day, "2025-04-03", "2025-04-03"}, {day, "1700000000", "2023-11-14"}, {day, "3.4.25", "2025-04-03"},
	} {
		d, ok := tc.read(tc.in)
		if !ok || d.String() != tc.want {
			t.Errorf("%s = %v, %v; want %s", tc.in, d, ok, tc.want)
		}
	}
	if _, ok := day("45/45/2025"); ok {
		t.Error("45/45 read")
	}
}

func TestEncodeGolden(t *testing.T) {
	c, _ := decode(t, all...)
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("%d files", len(files))
	}
	for _, f := range files {
		codectest.Golden(t, "testdata/encoded."+f.Name, f.Data)
	}
	codectest.Golden(t, "testdata/encoded.warnings.golden", codectest.Warnings(rep))
}

func TestEncodeThenDecode(t *testing.T) {
	c, _ := decode(t, all...)
	files, _, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if m := (Codec{}).Detect(files); len(m) != 3 {
		t.Fatalf("detected as %+v", m)
	}
	back, _, err := Codec{}.Decode(files)
	if err != nil {
		t.Fatal(err)
	}
	sum := func(c *cellar.Cellar) map[string]int {
		m := map[string]int{}
		for _, b := range c.Bottles() {
			k := fmt.Sprint(c.Wine(b.WineID).Name, b.SizeML, b.Location.Path, b.Location.Grid != nil, b.Removal != nil)
			if b.Removal != nil {
				k += fmt.Sprint(b.Removal.Reason, b.Removal.Date, b.Removal.Note, b.Removal.Revenue)
			}
			if b.Purchase != nil {
				k += fmt.Sprint(b.Purchase.Price, b.Purchase.Date, b.Purchase.Source)
			}
			m[k]++
		}
		return m
	}
	a, z := sum(c), sum(back)
	if fmt.Sprint(a) != fmt.Sprint(z) {
		t.Errorf("bottles changed:\n%v\n%v", a, z)
	}
	for _, w := range c.Wines() {
		bw := wineNamed(back, w.Name)
		if bw == nil || bw.Vintage != w.Vintage || bw.Colour != w.Colour || bw.Style != w.Style || len(bw.Varietals) != len(w.Varietals) ||
			fmt.Sprint(bw.Ratings) != fmt.Sprint(w.Ratings) || fmt.Sprint(bw.DrinkWindow) != fmt.Sprint(w.DrinkWindow) ||
			bw.Origin != w.Origin || bw.ABV != w.ABV {
			t.Errorf("wine %q didn't survive:\n%+v\n%+v", w.Name, w, bw)
		}
	}
}

func TestEncodeLosses(t *testing.T) {
	c := cellar.New()
	w, _ := c.AddWine(cellar.Wine{Name: "Ramato", Vintage: 2020, Colour: cellar.ColourOrange, Style: cellar.StyleStill,
		Ratings: []cellar.Rating{{Source: "me", Score: 4, Max: 5}}})
	w2, _ := c.AddWine(cellar.Wine{Name: "Other", Vintage: 2020, Ratings: []cellar.Rating{{Source: "me", Score: 90, Max: 100}}})
	c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: 620, Location: cellar.Location{Path: []string{"Shelf"}}})
	c.AddBottle(cellar.Bottle{WineID: w2.ID, SizeML: cellar.Standard, Removal: &cellar.Removal{Reason: cellar.RemovalGifted}})
	files, rep, err := Codec{}.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files[0].Data), "Ramato;2020;;1;1;") || !strings.Contains(string(files[0].Data), ";80;") {
		t.Errorf("wines:\n%s", files[0].Data)
	}
	got := string(codectest.Warnings(rep))
	for _, want := range []string{"colours and styles", "bottle sizes", "locations without a row", "removals other than", "rescaled to 100"} {
		if !strings.Contains(got, want) {
			t.Errorf("no loss reported for %s:\n%s", want, got)
		}
	}
}

func TestApogeeAndScale(t *testing.T) {
	for in, want := range map[string]string{"2025/2029": "2025-2029", "2030": "2030-0", "2035/2025": "2035-0", "2025-2029": "2025-2029", "": "nil"} {
		got := "nil"
		if r := apogee(in); r != nil {
			got = fmt.Sprintf("%d-%d", r.From, r.Until)
		}
		if got != want {
			t.Errorf("apogee(%q) = %s; want %s", in, got, want)
		}
	}
	for notes, want := range map[string]float64{"4;3,5": 5, "17;4": 20, "92;17": 100, ";": 0} {
		a, b, _ := strings.Cut(notes, ";")
		data := "Wine name;Stock;Note;IdVin\nA;1;" + a + ";1\nB;1;" + b + ";2\n"
		c, _, err := Codec{}.Decode([]codec.File{{Name: "Vins.csv", Data: []byte(data)}})
		if err != nil {
			t.Fatal(err)
		}
		got := 0.0
		if w := wineNamed(c, "A"); len(w.Ratings) > 0 {
			got = w.Ratings[0].Max
		}
		if got != want {
			t.Errorf("notes %s: scale %v; want %v", notes, got, want)
		}
	}
}
