package oeno

import (
	"errors"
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

// bottle returns the bottle with Oeno's ID id.
func bottle(t *testing.T, c *cellar.Cellar, id string) (*cellar.Bottle, *cellar.Wine) {
	t.Helper()
	for _, b := range c.Bottles() {
		if b.ExternalIDs[Name] == id {
			return b, c.Wine(b.WineID)
		}
	}
	t.Fatalf("no bottle %s", id)
	return nil, nil
}

func path(b *cellar.Bottle) string { return strings.Join(b.Location.Path, "|") }

func TestDecodeGolden(t *testing.T) {
	c, rep := decode(t, "bare.csv", "quoted.csv")
	codectest.Golden(t, "testdata/decoded.golden.json", codectest.JSON(t, c))
	codectest.Golden(t, "testdata/decoded.warnings.golden", codectest.Warnings(rep))
}

func TestDecodeBare(t *testing.T) {
	c, rep := decode(t, "bare.csv")
	if n := len(c.Bottles()); n != 6 {
		t.Errorf("%d bottles; want 6 (one has no wine or winery)", n)
	}

	b, w := bottle(t, c, "5001")
	if b.Notes != "Aged on lees.\nDecant an hour." || w.Name != "Clos Exemple" || w.Colour != cellar.ColourRed ||
		w.Origin.Country != "France" || w.Origin.Region != "Burgundy" || b.Purchase.Price.Minor != 3050 ||
		b.Purchase.Price.Currency != "EUR" || b.Purchase.Date.String() != "2024-10-30" {
		t.Errorf("5001 = %+v, %+v", b, w)
	}
	// The cabinet has two columns, so the column is part of the place.
	if path(b) != "Big Cabinet|Column 1" || *b.Location.Grid != (cellar.Grid{Row: 1, Column: 5, Depth: 1}) {
		t.Errorf("5001 at %+v", b.Location)
	}
	b2, w2 := bottle(t, c, "5002")
	if b2.Notes != `Poured a 2" taste` || w2 != w || *b2.Location.Grid != (cellar.Grid{Row: 1, Column: 4, Depth: 2}) {
		t.Errorf("5002 = %+v", b2)
	}

	b, w = bottle(t, c, "5003")
	if b.Notes != "Reserve bottle for Dad" || w.Vintage != cellar.NonVintage || w.Style != cellar.StyleSparkling ||
		b.SizeML != cellar.Magnum || b.Purchase == nil || b.Purchase.Price != nil || b.Extras["oeno:Opened On"] != "2025-01-01" ||
		path(b) != "Big Cabinet|Column 2" || b.InCellar() != true {
		t.Errorf("5003 = %+v, %+v", b, w)
	}

	b, w = bottle(t, c, "5004")
	if b.Notes != `Magnum, 2" taller` || !b.Location.IsZero() || b.InCellar() || b.Removal.Reason != cellar.RemovalDrunk ||
		b.Removal.Date.String() != "2025-12-24" || b.SizeML != cellar.Half || w.Style != cellar.StyleDessert || b.Purchase != nil {
		t.Errorf("5004 = %+v, %+v", b, w)
	}

	// A cabinet with no label is named by its ID; one column, so no column.
	b, w = bottle(t, c, "5005")
	if path(b) != "Cabinet 102" || w.Vintage != cellar.NonVintage || w.Colour != cellar.ColourRose || w.Origin.Country != "Spain" {
		t.Errorf("5005 = %+v, %+v", b, w)
	}

	b, w = bottle(t, c, "5006")
	if path(b) != "Cabinet 102" || b.Location.Grid != nil || w.Vintage != cellar.UnknownVintage || w.Extras["oeno:Wine Type"] != "Mead" ||
		w.Origin.Country != "ZZ" || w.ProducerID != "" {
		t.Errorf("5006 = %+v, %+v", b, w)
	}

	got := string(codectest.Warnings(rep))
	for _, want := range []string{"unrecognised type", "Wine Year", "isn't among the cabinets", "no wine or winery"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q warning:\n%s", want, got)
		}
	}
}

func TestDecodeQuoted(t *testing.T) {
	c, rep := decode(t, "quoted.csv")
	if len(rep.Warnings) > 0 {
		t.Errorf("warnings: %v", rep.Warnings)
	}
	if n := len(c.Bottles()); n != 3 {
		t.Fatalf("%d bottles", n)
	}
	b, w := bottle(t, c, "6001")
	if b.Notes != "Line one\n\nLine three, with a comma" || w.Origin.Country != "Germany" || path(b) != "Kitchen" ||
		*b.Location.Grid != (cellar.Grid{Row: 2, Column: 5, Depth: 1}) || b.Purchase.Price.Minor != 14330 {
		t.Errorf("6001 = %+v, %+v", b, w)
	}
	if b, _ := bottle(t, c, "6002"); b.Notes != `Magnum 2" taller` {
		t.Errorf("6002 note %q", b.Notes)
	}
	if b, w := bottle(t, c, "6003"); b.InCellar() || !b.Location.IsZero() || w.Origin.Country != "Australia" {
		t.Errorf("6003 = %+v", b)
	}
	if len(c.Wines()) != 2 {
		t.Errorf("%d wines; the two Rieslings should be one", len(c.Wines()))
	}
}

func TestDetect(t *testing.T) {
	m := Codec{}.Detect(codectest.Files(t, "testdata", "bare.csv", "quoted.csv"))
	if len(m) != 2 || m[0].Kind != KindExport || m[0].Confidence != codec.Certain || m[1].Confidence != codec.Certain {
		t.Errorf("Detect = %+v", m)
	}
	other := codec.File{Name: "x.csv", Data: []byte("Bottle ID,Wine,Vintage\n1,A,2020\n")}
	if m := (Codec{}).Detect([]codec.File{other}); len(m) != 0 {
		t.Errorf("claimed %+v", m)
	}
	if _, _, err := (Codec{}).Decode([]codec.File{other}); err == nil {
		t.Error("decoded a file with no Oeno section")
	}
}

func TestEncode(t *testing.T) {
	if _, _, err := (Codec{}).Encode(cellar.New()); !errors.Is(err, codec.ErrNoEncode) {
		t.Errorf("Encode = %v; want ErrNoEncode", err)
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string]string{
		`a,b,c`:          "a|b|c",
		`"a","b,c",""`:   "a|b,c|",
		`a 2" b,c`:       `a 2" b|c`,
		`"a 2" b",c`:     `a 2" b|c`,
		`"say ""hi""",x`: `say "hi"|x`,
		`,,`:             "||",
	} {
		if got := strings.Join(split(in), "|"); got != want {
			t.Errorf("split(%s) = %s; want %s", in, got, want)
		}
	}
	if _, open := splitOpen(`a,"b`); !open {
		t.Error("unclosed quote not reported")
	}
}

// TestRunawayQuote: a quote that closes on a later line, but leaves the
// record with the wrong number of cells, was an unescaped quote.
func TestRunawayQuote(t *testing.T) {
	var got []string
	for r := range records("Bottle ID,Wine Title,Layer ID\n1,\"x\" y,z\nq\",r,s\n") {
		got = append(got, strings.Join(r.cells, "|"))
	}
	if len(got) < 2 || got[1] != "1|x y|z" {
		t.Errorf("records = %q", got)
	}
}

func TestSize(t *testing.T) {
	warn := func(field, format string, args ...any) { t.Errorf(format, args...) }
	for in, want := range map[string]int{"": 750, "0.75": 750, "0.7": 700, "0,5": 500, "1.5": 1500, "0.375": 375, "1.005": 1005 /* 1004.99… as a float */} {
		if got := size(in, warn); got != want {
			t.Errorf("size(%q) = %d; want %d", in, got, want)
		}
	}
}
