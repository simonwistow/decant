// Package oenari reads OENARI's CSV backup and import files, and writes
// its CSV import files.
//
// OENARI (oenari.com) documents its import at
// support.oenari.com/import/csv-format/. Its sample file's header is
//
//	Wine name,Producer,Vintage,Color,Country,Region,Subregion,Grape,
//	Quantity,Price,Currency,Purchase date,Store,Bottle size,Drink from,
//	Drink to,Notes
//
// (grapes separated by semicolons), and a file with a "Consumed date" column is imported as consumed bottles
// instead. Only the wine name is required; a blank quantity means one
// bottle and 0 skips the row. Colour takes red, white, rosé, orange or
// amber, and sparkling, dessert and fortified are ignored. Sizes may be
// millilitres ("750"), dates are safest as YYYY-MM-DD, and the currency is
// an ISO code per row.
//
// Its "basic backup" export is a CSV (UTF-8 with a BOM, every field
// quoted) with the columns wine, producer, vintage, colour, country,
// region, subregion, appellation, classification, grapes, quantity, bottle
// size, purchase price, currency, purchase date, vendor, location, drink
// from, drink to and note. OENARI documents them in lower case; decant
// matches headers without regard to case. Its Excel "full backup" isn't
// read.
//
// Encode writes "oenari-import.csv" for the bottles in the cellar and,
// when any have left it, "oenari-consumed.csv" for those.
package oenari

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
const Name = "oenari"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindImport   = "import"   // OENARI's import layout (what Encode writes)
	KindConsumed = "consumed" // the import layout with a Consumed date: drunk bottles
	KindBackup   = "backup"   // OENARI's CSV "basic backup" export
)

// ImportHeader is the header of OENARI's sample import file.
var ImportHeader = []string{
	"Wine name", "Producer", "Vintage", "Color", "Country", "Region", "Subregion", "Grape",
	"Quantity", "Price", "Currency", "Purchase date", "Store", "Bottle size", "Drink from", "Drink to", "Notes",
}

// ConsumedHeader is ImportHeader with a Consumed date, which makes OENARI
// import every row as consumed.
var ConsumedHeader = append(append([]string(nil), ImportHeader...), "Consumed date")

func init() { codec.Register(Codec{}) }

// Codec is the OENARI codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(header []string) string {
	has := func(cols ...string) bool { return tabular.HasAll(header, cols...) }
	switch {
	case has("wine", "producer", "colour", "grapes", "bottle size", "vendor", "location", "drink from", "note"):
		return KindBackup
	case has("Wine name", "Producer", "Color", "Consumed date"): // the consumed sample has fewer columns
		return KindConsumed
	case has("Wine name", "Producer", "Color", "Grape", "Bottle size", "Store", "Drink from"):
		return KindImport
	}
	return ""
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if k := kind(tabular.Peek(f)); k != "" {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: k, Confidence: codec.Certain})
		}
	}
	return out
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("oenari: no files")
	}
	d := &decoder{b: build.New(), rep: &codec.Report{}}
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("oenari: %w", err)
		}
		k := kind(t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("oenari: %s: not an OENARI file", f.Name)
		}
		for r := range t.Rows() {
			if err := d.row(r, k); err != nil {
				return nil, nil, fmt.Errorf("oenari: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("oenari: %w", err)
		}
	}
	return d.b.Cellar(), d.rep, nil
}

type decoder struct {
	b   *build.Builder
	rep *codec.Report
}

// get returns the first non-empty of cols: the import and backup layouts
// name the same things differently ("Wine name" and "wine", "Store" and
// "vendor").
func get(r *tabular.Row, cols ...string) string {
	for _, c := range cols {
		if v := r.Get(c); v != "" {
			return v
		}
	}
	return ""
}

func (d *decoder) row(r *tabular.Row, k string) error {
	warn := func(col string) func(string, ...any) {
		return func(format string, args ...any) { r.Warnf(d.rep, col, format, args...) }
	}
	producer := get(r, "Producer")
	name := get(r, "Wine name", "wine")
	if name == "" {
		r.Warnf(d.rep, "Wine name", "row with no wine name skipped")
		return nil
	}
	v, err := cellar.ParseVintage(get(r, "Vintage"))
	if err != nil {
		r.Warnf(d.rep, "Vintage", "%v; treated as unknown", err)
	}
	n := 1
	if q := get(r, "Quantity"); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 0 {
			r.Warnf(d.rep, "Quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	if n == 0 && k != KindBackup {
		return nil // OENARI's importer skips these rows too
	}
	pid, err := d.b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	w := cellar.Wine{
		ProducerID: pid,
		Name:       name,
		Vintage:    v,
		Colour:     parseColour(get(r, "Color", "colour")),
		Origin: cellar.Origin{
			Country:        vocab.Country(vocab.Clean(get(r, "Country"))),
			Region:         vocab.Clean(get(r, "Region")),
			Subregion:      vocab.Clean(get(r, "Subregion")),
			Appellation:    vocab.Clean(get(r, "appellation")),
			Classification: vocab.Clean(get(r, "classification")),
		},
		Varietals:   grapes(get(r, "Grape", "grapes")),
		DrinkWindow: vocab.Window(vocab.Year(get(r, "Drink from")), vocab.Year(get(r, "Drink to"))),
	}
	if k != KindBackup {
		// The import layout has no appellation column, and its sample's
		// Subregion holds one (Barolo): see "Appellation, not subregion" in
		// docs/design.md. The backup has both.
		w.Origin.Appellation, w.Origin.Subregion = w.Origin.Subregion, ""
	}
	wid, err := d.b.Wine(d.b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}

	bt := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: get(r, "Notes", "note")}
	if s := get(r, "Bottle size"); s != "" {
		if ml, err := cellar.ParseSize(s); err == nil {
			bt.SizeML = ml
		} else {
			r.Warnf(d.rep, "Bottle size", "%v; assumed 750ml", err)
		}
	}
	if loc := vocab.Clean(get(r, "location")); loc != "" {
		bt.Location.Path = []string{loc}
	}
	p := cellar.Purchase{
		Date:   vocab.DatePtr(get(r, "Purchase date"), warn("Purchase date"), dateLayouts...),
		Price:  vocab.Money(get(r, "Price", "purchase price"), get(r, "Currency"), warn("Price")),
		Source: vocab.Clean(get(r, "Store", "vendor")),
	}
	if p != (cellar.Purchase{}) {
		bt.Purchase = &p
	}
	if k == KindConsumed {
		bt.Removal = &cellar.Removal{
			Date:   vocab.DatePtr(get(r, "Consumed date"), warn("Consumed date"), dateLayouts...),
			Reason: cellar.RemovalDrunk,
		}
	}
	bt.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = d.b.Bottles(bt, n)
	return err
}

// grapes splits a grape list. OENARI's sample separates grapes with
// semicolons; commas are accepted too.
func grapes(s string) []cellar.Varietal {
	return vocab.Varietals(strings.ReplaceAll(s, ";", ","))
}

// dateLayouts are the formats OENARI documents: ISO, and day-first with
// dots or dashes. Slashed dates it reads month first, as decant does.
var dateLayouts = []string{"2006-01-02", "02.01.2006", "2.1.2006", "02-01-2006", "1/2/2006"}

func parseColour(s string) cellar.Colour {
	switch k := strings.ToLower(strings.TrimSpace(s)); {
	case k == "":
		return ""
	case strings.Contains(k, "red"), strings.Contains(k, "rouge"), strings.Contains(k, "rosso"), strings.Contains(k, "tinto"):
		return cellar.ColourRed
	case strings.Contains(k, "rosé"), strings.Contains(k, "rose"), strings.Contains(k, "rosado"), strings.Contains(k, "rosato"):
		return cellar.ColourRose
	case strings.Contains(k, "white"), strings.Contains(k, "blanc"), strings.Contains(k, "bianco"), strings.Contains(k, "blanco"):
		return cellar.ColourWhite
	case strings.Contains(k, "orange"), strings.Contains(k, "amber"):
		return cellar.ColourOrange
	}
	return ""
}

var colourNames = map[cellar.Colour]string{
	cellar.ColourRed: "Red", cellar.ColourWhite: "White", cellar.ColourRose: "Rosé", cellar.ColourOrange: "Orange",
}

// Encode implements [codec.Codec].
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	col := map[string]int{}
	for i, h := range ConsumedHeader {
		col[h] = i
	}
	type group struct {
		rec []string
		n   int
	}
	type file struct {
		order  []string
		groups map[string]*group
	}
	held := &file{groups: map[string]*group{}}
	gone := &file{groups: map[string]*group{}}

	for _, b := range c.Bottles() {
		w := c.Wine(b.WineID)
		rec := make([]string, len(ConsumedHeader))
		set := func(name, v string) { rec[col[name]] = v }

		set("Wine name", w.Name)
		if p := c.Producer(w.ProducerID); p != nil {
			set("Producer", p.Name)
		}
		set("Vintage", w.Vintage.String())
		set("Color", colourNames[w.Colour])
		set("Country", w.Origin.Country)
		set("Region", w.Origin.Region)
		set("Subregion", firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion))
		set("Grape", strings.ReplaceAll(vocab.Grapes(w.Varietals), ", ", "; "))
		set("Bottle size", strconv.Itoa(b.SizeML))
		if w.DrinkWindow != nil {
			set("Drink from", vocab.IntString(w.DrinkWindow.From))
			set("Drink to", vocab.IntString(w.DrinkWindow.Until))
		}
		set("Notes", b.Notes)
		if p := b.Purchase; p != nil {
			set("Price", vocab.Amount(p.Price))
			set("Currency", vocab.Currency(p.Price))
			set("Purchase date", vocab.ISODate(p.Date))
			set("Store", p.Source)
			if p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
				lost.Add("purchase addresses, notes, order numbers and delivery dates", b.ID)
			}
		}
		if !b.Location.IsZero() {
			lost.Add("bottle locations", b.ID)
		}
		if len(b.Tastings) > 0 {
			lost.Add("tasting notes and ratings", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}
		f := held
		if r := b.Removal; r != nil {
			f = gone
			set("Consumed date", vocab.ISODate(r.Date))
			if r.Reason != "" && r.Reason != cellar.RemovalDrunk {
				lost.Add("removal reasons other than drunk (OENARI imports them as consumed)", b.ID)
			}
			if r.Note != "" || r.Recipient != "" || r.Revenue != nil {
				lost.Add("removal notes, recipients and revenue", b.ID)
			}
		}
		key := strings.Join(rec, "\x00")
		if g, ok := f.groups[key]; ok {
			g.n++
		} else {
			f.groups[key] = &group{rec: rec, n: 1}
			f.order = append(f.order, key)
		}
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			lost.Add("wines with no bottles", w.ID)
		}
		if w.Style != "" && w.Style != cellar.StyleStill {
			lost.Add("styles such as sparkling and fortified (OENARI ignores them)", w.ID)
		}
		if w.Origin.Subregion != "" && w.Origin.Appellation != "" {
			lost.Add("subregions of wines that also have an appellation", w.ID)
		}
		if w.Origin.Vineyard != "" || w.Origin.Designation != "" || w.Origin.Classification != "" {
			lost.Add("vineyards, designations and classifications", w.ID)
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
		if w.ABV != 0 {
			lost.Add("alcohol levels", w.ID)
		}
	}

	write := func(name string, header []string, f *file) (codec.File, error) {
		wr := tabular.NewWriter(header, true)
		for _, k := range f.order {
			g := f.groups[k]
			g.rec[col["Quantity"]] = strconv.Itoa(g.n)
			wr.Write(g.rec[:len(header)])
		}
		data, err := wr.Bytes()
		return codec.File{Name: name, Data: data}, err
	}
	out := []codec.File{}
	for _, x := range []struct {
		name   string
		header []string
		f      *file
	}{{"oenari-import.csv", ImportHeader, held}, {"oenari-consumed.csv", ConsumedHeader, gone}} {
		if len(x.f.order) == 0 && len(out) > 0 {
			continue // always write the main file, even empty; the consumed one only when needed
		}
		f, err := write(x.name, x.header, x.f)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, f)
	}
	lost.Report(rep)
	return out, rep, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
