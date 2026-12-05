// Package sommo reads and writes Sommo's cellar inventory template.
//
// Sommo (sommo.app) imports CSV or .xlsx files of any layout: its importer
// proposes what each column means, asks about sizes, currencies and date
// order, and lets the user confirm before saving. It has a preset only for
// CellarTracker's export. The one layout it publishes is its cellar
// inventory template (sommo.app/resources/wine-cellar-inventory-template/),
//
//	Rack,Position,Wine,Producer,Vintage,Qty,Drink from,Drink by,Cost,Note
//
// which it says to import "into Sommo on the web". Which fields its column
// mapping offers isn't public, nor are its export's columns, so Decode
// reads only this template. Encode writes it with more columns, named
// plainly for Sommo's column mapping: Size and Currency, which its importer
// asks about, then Colour, Style, Country, Region, Appellation and Grapes.
// Whether Sommo maps those last six is untested.
//
// A bottle's location becomes Rack (its first part) and Position (the rest,
// or a rack position such as "R1C1"). Encode writes the bottles still in
// the cellar, one row per group of bottles that would give identical rows.
package sommo

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/build"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/codec/internal/vocab"
)

// Name is the codec's registered name.
const Name = "sommo"

// KindInventory is the only file kind: Sommo's inventory template.
const KindInventory = "inventory"

// Header is what Encode writes: the template's columns, then the extra
// ones.
var Header = []string{"Rack", "Position", "Wine", "Producer", "Vintage", "Qty", "Drink from", "Drink by", "Cost", "Note",
	"Size", "Currency", "Colour", "Style", "Country", "Region", "Appellation", "Grapes"}

var colourNames = map[cellar.Colour]string{
	cellar.ColourRed: "Red", cellar.ColourWhite: "White", cellar.ColourRose: "Rosé", cellar.ColourOrange: "Orange",
}

func parseColour(s string) cellar.Colour {
	for c, name := range colourNames {
		if strings.EqualFold(s, name) || strings.EqualFold(s, string(c)) {
			return c
		}
	}
	return ""
}

// parseStyle accepts decant's own style names, in any case.
func parseStyle(s string) cellar.Style {
	st := cellar.Style(strings.ToLower(strings.TrimSpace(s)))
	switch st {
	case cellar.StyleStill, cellar.StyleSparkling, cellar.StyleFortified, cellar.StyleDessert, cellar.StyleSake, cellar.StyleSpirit, cellar.StyleOther:
		return st
	}
	return ""
}

// pathSep joins the parts of a location after the rack into Position.
const pathSep = " / "

func init() { codec.Register(Codec{}) }

// Codec is the Sommo codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func recognised(header []string) bool {
	return tabular.HasAll(header, "Rack", "Position", "Wine", "Producer", "Vintage", "Qty", "Drink from", "Drink by", "Cost", "Note")
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if recognised(tabular.Peek(f)) {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: KindInventory, Confidence: codec.Certain})
		}
	}
	return out
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("sommo: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("sommo: %w", err)
		}
		if !recognised(t.Header) {
			return nil, nil, fmt.Errorf("sommo: %s: not a Sommo inventory file", f.Name)
		}
		for r := range t.Rows() {
			if err := decodeRow(b, rep, r); err != nil {
				return nil, nil, fmt.Errorf("sommo: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("sommo: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

// grid matches a rack position such as "R1C1" or "R2 C3 D1".
var grid = regexp.MustCompile(`^R(\d+)\s*C(\d+)(?:\s*D(\d+))?$`)

func decodeRow(b *build.Builder, rep *codec.Report, r *tabular.Row) error {
	name := r.Get("Wine")
	if name == "" {
		r.Warnf(rep, "Wine", "row with no wine skipped")
		return nil
	}
	producer := r.Get("Producer")
	v, err := cellar.ParseVintage(r.Get("Vintage"))
	if err != nil {
		r.Warnf(rep, "Vintage", "%v; treated as unknown", err)
	}
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	w := cellar.Wine{
		ProducerID: pid, Name: name, Vintage: v,
		Colour: parseColour(r.Get("Colour")),
		Style:  parseStyle(r.Get("Style")),
		Origin: cellar.Origin{
			Country:     vocab.Country(vocab.Clean(r.Get("Country"))),
			Region:      vocab.Clean(r.Get("Region")),
			Appellation: vocab.Clean(r.Get("Appellation")),
		},
		Varietals:   vocab.Varietals(r.Get("Grapes")),
		DrinkWindow: vocab.Window(vocab.Year(r.Get("Drink from")), vocab.Year(r.Get("Drink by"))),
	}
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}
	bt := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: r.Get("Note")}
	if s := r.Get("Size"); s != "" {
		if ml, err := cellar.ParseSize(s); err == nil {
			bt.SizeML = ml
		} else {
			r.Warnf(rep, "Size", "%v; assumed 750ml", err)
		}
	}
	if rack := r.Get("Rack"); rack != "" {
		bt.Location.Path = []string{rack}
	}
	if pos := r.Get("Position"); pos != "" {
		parts := strings.Split(pos, pathSep)
		// The last part may be a rack position, as Sommo's own example has.
		if m := grid.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))); m != nil {
			g := &cellar.Grid{}
			g.Row, _ = strconv.Atoi(m[1])
			g.Column, _ = strconv.Atoi(m[2])
			g.Depth, _ = strconv.Atoi(m[3])
			bt.Location.Grid = g
			parts = parts[:len(parts)-1]
		}
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				bt.Location.Path = append(bt.Location.Path, part)
			}
		}
	}
	if m := vocab.Money(r.Get("Cost"), r.Get("Currency"), func(format string, args ...any) {
		r.Warnf(rep, "Cost", format, args...)
	}); m != nil {
		bt.Purchase = &cellar.Purchase{Price: m}
	}
	n := 1
	if q := r.Get("Qty"); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 0 {
			r.Warnf(rep, "Qty", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	bt.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = b.Bottles(bt, n)
	return err
}

// position writes the part of a location after the rack.
func position(l cellar.Location) string {
	var rest []string
	if len(l.Path) > 1 {
		rest = l.Path[1:]
	}
	if g := l.Grid; g != nil {
		p := fmt.Sprintf("R%dC%d", g.Row, g.Column)
		if g.Depth != 0 {
			p += fmt.Sprintf("D%d", g.Depth)
		}
		rest = append(append([]string(nil), rest...), p)
	}
	return strings.Join(rest, pathSep)
}

// Encode implements [codec.Codec]. It writes "sommo-inventory.csv".
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	col := map[string]int{}
	for i, h := range Header {
		col[h] = i
	}
	type group struct {
		rec []string
		n   int
	}
	var order []string
	groups := map[string]*group{}
	for _, b := range c.Bottles() {
		if !b.InCellar() {
			lost.Add("removed bottles", b.ID)
			continue
		}
		w := c.Wine(b.WineID)
		rec := make([]string, len(Header))
		set := func(name, v string) { rec[col[name]] = v }
		if len(b.Location.Path) > 0 {
			set("Rack", b.Location.Path[0])
		}
		set("Position", position(b.Location))
		set("Wine", w.Name)
		if p := c.Producer(w.ProducerID); p != nil {
			set("Producer", p.Name)
		}
		set("Vintage", w.Vintage.String())
		if w.DrinkWindow != nil {
			set("Drink from", vocab.IntString(w.DrinkWindow.From))
			set("Drink by", vocab.IntString(w.DrinkWindow.Until))
		}
		set("Note", b.Notes)
		set("Colour", colourNames[w.Colour])
		if w.Style != "" {
			set("Style", strings.ToUpper(string(w.Style[:1]))+string(w.Style[1:]))
		}
		set("Country", w.Origin.Country)
		set("Region", w.Origin.Region)
		set("Appellation", firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion))
		set("Grapes", vocab.Grapes(w.Varietals))
		set("Size", vocab.FormatSize(b.SizeML))
		if p := b.Purchase; p != nil {
			set("Cost", vocab.Amount(p.Price))
			set("Currency", vocab.Currency(p.Price))
			if p.Date != nil || p.Source != "" || p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
				lost.Add("purchase dates, sources and other purchase details", b.ID)
			}
		}
		if len(b.Tastings) > 0 {
			lost.Add("tasting notes and ratings", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}
		key := strings.Join(rec, "\x00")
		if g, ok := groups[key]; ok {
			g.n++
		} else {
			groups[key] = &group{rec: rec, n: 1}
			order = append(order, key)
		}
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			lost.Add("wines with no bottles", w.ID)
		}
		o := w.Origin
		if (o.Subregion != "" && o.Appellation != "") || o.Vineyard != "" || o.Designation != "" || o.Classification != "" {
			lost.Add("subregions, vineyards, designations and classifications", w.ID)
		}
		if len(w.Ratings) > 0 {
			lost.Add("wine ratings", w.ID)
		}
		if w.Notes != "" {
			lost.Add("wine notes", w.ID)
		}
		if w.MarketValue != nil {
			lost.Add("market values", w.ID)
		}
		if w.PeakWindow != nil {
			lost.Add("peak windows", w.ID)
		}
	}
	wr := tabular.NewWriter(Header, true)
	for _, k := range order {
		g := groups[k]
		g.rec[col["Qty"]] = strconv.Itoa(g.n)
		wr.Write(g.rec)
	}
	data, err := wr.Bytes()
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "sommo-inventory.csv", Data: data}}, rep, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
