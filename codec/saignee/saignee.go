// Package saignee reads and writes Saignée's CSV import templates.
//
// Saignée (saignee.com) publishes two templates. The fuller one
// (saignee.com/wine-inventory-template.csv) is
//
//	Wine Name,Producer,Vintage,Region,Varietal,Quantity,Location,
//	Purchase Price,Drinking Window
//
// with drinking windows written "2028-2045"; the shorter one
// (saignee.com/templates/wine-cellar-inventory.csv) is
// name,producer,vintage,quantity. Only the wine name is required, and
// Saignée's importer matches common header names and lets the user remap
// the rest. Its import guide also describes a Type column ("Red, white,
// rosé, or sparkling"), and it maps CellarTracker's tasting notes to its
// notes, so Encode adds Type and Notes columns to the fuller template.
//
// Saignée's export (a paid feature) isn't documented, so Decode reads only
// the templates. Encode writes the bottles still in the cellar, one row per
// group of bottles that would give identical rows. A wine with no region
// gets its country in the region column. The templates have no bottle
// size, so sizes other than 750ml are reported as lost.
package saignee

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/build"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/codec/internal/vocab"
)

// Name is the codec's registered name.
const Name = "saignee"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindInventory = "inventory" // the fuller template (what Encode writes)
	KindSimple    = "simple"    // name, producer, vintage, quantity
)

// Header is what Encode writes: the fuller template, then Type and Notes.
var Header = []string{
	"Wine Name", "Producer", "Vintage", "Region", "Varietal", "Quantity", "Location",
	"Purchase Price", "Drinking Window", "Type", "Notes",
}

// locationSep joins a bottle's location path into the one Location column.
const locationSep = " / "

func init() { codec.Register(Codec{}) }

// Codec is the Saignée codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(header []string) (string, codec.Confidence) {
	switch {
	case tabular.HasAll(header, "Wine Name", "Producer", "Vintage", "Region", "Varietal", "Quantity", "Location", "Purchase Price", "Drinking Window"):
		return KindInventory, codec.Certain
	case len(header) == 4 && tabular.HasAll(header, "name", "producer", "vintage", "quantity"):
		// Generic enough that another format could have it; nothing else
		// decant knows does.
		return KindSimple, codec.Maybe
	}
	return "", codec.No
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if k, conf := kind(tabular.Peek(f)); conf > codec.No {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: k, Confidence: conf})
		}
	}
	return out
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("saignee: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("saignee: %w", err)
		}
		if _, conf := kind(t.Header); conf == codec.No {
			return nil, nil, fmt.Errorf("saignee: %s: not a Saignée import file", f.Name)
		}
		for r := range t.Rows() {
			if err := decodeRow(b, rep, r); err != nil {
				return nil, nil, fmt.Errorf("saignee: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("saignee: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

// decodeRow reads a row of either template. The fuller one names the
// wine "Wine Name", the shorter "name", so both are tried.
func decodeRow(b *build.Builder, rep *codec.Report, r *tabular.Row) error {
	name := r.Get("Wine Name")
	if name == "" {
		name = r.Get("name")
	}
	if name == "" {
		r.Warnf(rep, "Wine Name", "row with no wine name skipped")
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
	colour, style := parseType(r.Get("Type"))
	w := cellar.Wine{
		ProducerID:  pid,
		Name:        name,
		Vintage:     v,
		Colour:      colour,
		Style:       style,
		Origin:      cellar.Origin{Region: vocab.Clean(r.Get("Region"))},
		Varietals:   vocab.Varietals(r.Get("Varietal")),
		DrinkWindow: window(r, rep),
	}
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}
	bt := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: r.Get("Notes")}
	if loc := r.Get("Location"); loc != "" {
		for _, part := range strings.Split(loc, locationSep) {
			if part = strings.TrimSpace(part); part != "" {
				bt.Location.Path = append(bt.Location.Path, part)
			}
		}
	}
	if m := vocab.Money(r.Get("Purchase Price"), "", func(format string, args ...any) {
		r.Warnf(rep, "Purchase Price", format, args...)
	}); m != nil {
		bt.Purchase = &cellar.Purchase{Price: m}
	}
	n := 1
	if q := r.Get("Quantity"); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 0 {
			r.Warnf(rep, "Quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	bt.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = b.Bottles(bt, n)
	return err
}

// window reads "2028-2045".
func window(r *tabular.Row, rep *codec.Report) *cellar.YearRange {
	s := r.Get("Drinking Window")
	if s == "" {
		return nil
	}
	from, until, _ := strings.Cut(s, "-")
	w := vocab.Window(vocab.Year(from), vocab.Year(until))
	if w == nil || (w.From != 0 && w.Until != 0 && w.From > w.Until) {
		r.Warnf(rep, "Drinking Window", "unrecognised window %q ignored", s)
		return nil
	}
	return w
}

func parseType(s string) (cellar.Colour, cellar.Style) {
	switch k := strings.ToLower(strings.TrimSpace(s)); {
	case k == "":
		return "", ""
	case strings.Contains(k, "sparkling"):
		return "", cellar.StyleSparkling
	case strings.Contains(k, "red"):
		return cellar.ColourRed, cellar.StyleStill
	case strings.Contains(k, "white"):
		return cellar.ColourWhite, cellar.StyleStill
	case strings.Contains(k, "rosé"), strings.Contains(k, "rose"):
		return cellar.ColourRose, cellar.StyleStill
	}
	return "", ""
}

// formatType writes Saignée's four types. Sparkling wins over colour, and
// other styles and orange wine have no type.
func formatType(c cellar.Colour, s cellar.Style) (string, bool) {
	if s == cellar.StyleSparkling {
		return "Sparkling", c == "" || c == cellar.ColourWhite
	}
	ok := s == "" || s == cellar.StyleStill
	switch c {
	case cellar.ColourRed:
		return "Red", ok
	case cellar.ColourWhite:
		return "White", ok
	case cellar.ColourRose:
		return "Rosé", ok
	}
	return "", c == "" && s == ""
}

// Encode implements [codec.Codec]. It writes "saignee-import.csv".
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
		set("Wine Name", w.Name)
		if p := c.Producer(w.ProducerID); p != nil {
			set("Producer", p.Name)
		}
		set("Vintage", w.Vintage.String())
		set("Region", firstNonEmpty(w.Origin.Region, w.Origin.Country))
		set("Varietal", vocab.Grapes(w.Varietals))
		set("Location", strings.Join(b.Location.Path, locationSep))
		if w.DrinkWindow != nil {
			set("Drinking Window", vocab.IntString(w.DrinkWindow.From)+"-"+vocab.IntString(w.DrinkWindow.Until))
		}
		typ, ok := formatType(w.Colour, w.Style)
		set("Type", typ)
		if !ok {
			lost.Add("colours and styles beyond red, white, rosé and sparkling", w.ID)
		}
		set("Notes", b.Notes)
		if b.SizeML != cellar.Standard {
			lost.Add("bottle sizes other than 750ml", b.ID)
		}
		if b.Location.Grid != nil {
			lost.Add("rack positions", b.ID)
		}
		if p := b.Purchase; p != nil {
			set("Purchase Price", vocab.Amount(p.Price))
			if vocab.Currency(p.Price) != "" {
				lost.Add("price currencies (Saignée assumes its own)", b.ID)
			}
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
		if w.Origin.Country != "" && w.Origin.Region != "" {
			lost.Add("countries (used as the region when there is none)", w.ID)
		}
		if w.Origin.Subregion != "" || w.Origin.Appellation != "" || w.Origin.Vineyard != "" || w.Origin.Designation != "" || w.Origin.Classification != "" {
			lost.Add("subregions, appellations, vineyards and classifications", w.ID)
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

	wr := tabular.NewWriter(Header, false)
	for _, k := range order {
		g := groups[k]
		g.rec[col["Quantity"]] = strconv.Itoa(g.n)
		wr.Write(g.rec)
	}
	data, err := wr.Bytes()
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "saignee-import.csv", Data: data}}, rep, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
