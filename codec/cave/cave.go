// Package cave reads and writes the CSV files that Cave, a cellar app for
// iPhone and iPad (olibar.github.io/cave), imports.
//
// Cave's import guide (olibar.github.io/cave/import.html, read 2026-12-07)
// documents the columns: Vintage and Producer (or Wine) are required;
// Cuvee, Colour, Appellation, Country, Region, Designation, Varietal,
// Quantity, Size, Price, Store, BeginConsume, EndConsume, Cellar, Rack, Row
// and Slot are optional, each with aliases (Color or Type, SubRegion,
// Classification, Grapes, volume_ml, purchase_price, purchase_place,
// drink_from, drink_until, keep_until, Home, Casier, Shelf, Position, …).
// Column names ignore case, accents, spaces, "_" and "-". One line is one
// wine in one place, with a quantity of bottles.
//
// Cave also exports CSV (Settings > Data > Export CSV, one row per bottle,
// with a bottle identifier), but the export's columns aren't published.
// Decode reads any file with Cave's import columns, so it reads an export
// that uses them; columns it doesn't know are kept as extras. Nothing says
// how an export marks a bottle that was drunk, so such a bottle would read
// as still in the cellar.
//
// A place is Cellar, Rack (a rack or an area), Row and Slot. Decode puts the
// cellar and rack into a bottle's location path, a row numbered 1 to 40 and
// a slot into its grid position, and a row 0 or a named row ("Top") at the
// end of the path. Encode reverses that. A two-part path with no grid row
// becomes a rack and a named row, so a Cave line with a Cellar and a Rack
// but no Row comes back as a rack and a row.
package cave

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
const Name = "cave"

// KindImport is the one file kind, as reported in [codec.Match.Kind].
const KindImport = "import"

// Header is what Encode writes: the guide's column names, with
// Classification (which Cave accepts for Designation) because it says
// what the column holds.
var Header = []string{
	"Producer", "Cuvee", "Vintage", "Colour", "Country", "Region", "Appellation",
	"Classification", "Varietal", "Quantity", "Size", "Price", "Store",
	"BeginConsume", "EndConsume", "Cellar", "Rack", "Row", "Slot",
}

// Limits from Cave's import guide.
const (
	MaxLines       = 5000 // lines in one file, the header included
	MaxPerLine     = 1000 // bottles on one line
	MaxRowOrSlot   = 40   // highest row or slot number
	maxRackNameLen = 40   // Cave cuts rack names after this many characters
)

func init() { codec.Register(Codec{}) }

// Codec is the Cave codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

// fields maps each of Cave's columns, folded, to the field it fills.
var fields = map[string]string{
	"vintage": "vintage", "producer": "producer", "wine": "wine", "cuvee": "cuvee",
	"colour": "colour", "color": "colour", "type": "colour",
	"appellation": "appellation", "subregion": "subregion",
	"country": "country", "region": "region",
	"designation": "designation", "classification": "classification",
	"varietal": "varietal", "grapes": "varietal",
	"quantity": "quantity", "size": "size", "volumeml": "size",
	"price": "price", "purchaseprice": "price", "store": "store", "purchaseplace": "store",
	"beginconsume": "from", "drinkfrom": "from",
	"endconsume": "until", "drinkuntil": "until", "keepuntil": "until",
	"cellar": "cellar", "home": "cellar", "cave": "cellar", "maison": "cellar",
	"rack": "rack", "casier": "rack",
	"row": "row", "shelf": "row", "rangee": "row", "rang": "row", "etagere": "row",
	"slot": "slot", "position": "slot", "emplacement": "slot",
}

// fold compares column names as Cave does: without case, accents, spaces,
// "_" or "-".
func fold(s string) string { return strings.ReplaceAll(cellar.FoldName(s), " ", "") }

// columns maps each field to the header naming it, the first one when
// several aliases are present.
func columns(header []string) map[string]string {
	out := map[string]string{}
	for _, h := range header {
		if f, ok := fields[fold(h)]; ok {
			if _, dup := out[f]; !dup {
				out[f] = h
			}
		}
	}
	return out
}

// kind claims a header with Vintage, Producer (or Wine) and Cuvee, which no
// other format decant knows has together. CellarTracker's export, which
// Cave also imports, has no Cuvee column.
func kind(header []string) codec.Confidence {
	c := columns(header)
	if c["vintage"] != "" && (c["producer"] != "" || c["wine"] != "") && c["cuvee"] != "" {
		return codec.Certain
	}
	return codec.No
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if conf := kind(tabular.Peek(f)); conf > codec.No {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: KindImport, Confidence: conf})
		}
	}
	return out
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("cave: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("cave: %w", err)
		}
		if kind(t.Header) == codec.No {
			return nil, nil, fmt.Errorf("cave: %s: not a Cave file", f.Name)
		}
		cols := columns(t.Header)
		for r := range t.Rows() {
			if err := decodeRow(b, rep, cols, r); err != nil {
				return nil, nil, fmt.Errorf("cave: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("cave: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

func decodeRow(b *build.Builder, rep *codec.Report, cols map[string]string, r *tabular.Row) error {
	get := func(field string) string {
		if h := cols[field]; h != "" {
			return r.Get(h)
		}
		return ""
	}
	warn := func(field, format string, args ...any) {
		r.Warnf(rep, cols[field], format, args...)
	}
	producer := get("producer")
	if cols["producer"] == "" {
		// Cave's rule: with no Producer column, the Wine text is the
		// producer, less a leading year or NV.
		producer = stripYear(get("wine"))
	} // otherwise a Wine column is kept as an extra
	if producer == "" {
		warn("producer", "row with no producer skipped")
		return nil
	}
	v := vintage(get("vintage"), warn)
	o := cellar.Origin{
		Country:     vocab.Country(vocab.Clean(get("country"))),
		Region:      vocab.Clean(get("region")),
		Subregion:   vocab.Clean(get("subregion")),
		Appellation: vocab.Clean(get("appellation")),
	}
	// Cave's Designation is its classification ("Premier Cru"); a file
	// with both columns keeps Designation as decant's designation.
	if cols["classification"] != "" {
		o.Classification = get("classification")
		o.Designation = get("designation")
	} else {
		o.Classification = get("designation")
	}
	// Cave names a wine by producer and cuvee, and a line without a cuvee
	// is the producer's wine from its appellation.
	name := firstNonEmpty(get("cuvee"), o.Appellation, o.Subregion, producer)
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	w := cellar.Wine{
		ProducerID:  pid,
		Name:        name,
		Vintage:     v,
		Origin:      o,
		Varietals:   vocab.Varietals(get("varietal")),
		DrinkWindow: window(get("from"), get("until"), warn),
	}
	if s := get("colour"); s != "" {
		var ok bool
		if w.Colour, w.Style, ok = parseColour(s); !ok {
			warn("colour", "unrecognised colour %q kept as an extra", s)
			w.Extras = map[string]string{Name + ":" + cols["colour"]: s}
		}
	}
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}
	bt := cellar.Bottle{WineID: wid, SizeML: size(get("size"), warn)}
	bt.Location = place(get("cellar"), get("rack"), get("row"), get("slot"), warn)
	if m := price(get("price"), warn); m != nil || get("store") != "" {
		bt.Purchase = &cellar.Purchase{Price: m, Source: get("store")}
	}
	n := 1
	if q := get("quantity"); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 0 {
			warn("quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	bt.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = b.Bottles(bt, n)
	return err
}

// stripYear removes a leading year or NV from a Wine cell.
func stripYear(s string) string {
	first, rest, ok := strings.Cut(strings.TrimSpace(s), " ")
	if !ok {
		return strings.TrimSpace(s)
	}
	if _, err := cellar.ParseVintage(first); err == nil || first == "1001" {
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(s)
}

// vintage reads a year, or NV, which Cave also writes as 1001.
func vintage(s string, warn func(field, format string, args ...any)) cellar.Vintage {
	if s == "1001" {
		return cellar.NonVintage
	}
	v, err := cellar.ParseVintage(s)
	if err != nil {
		warn("vintage", "%v; treated as unknown", err)
	}
	return v
}

// window reads drinking years; Cave ignores values that aren't years.
func window(from, until string, warn func(field, format string, args ...any)) *cellar.YearRange {
	f, u := vocab.Year(from), vocab.Year(until)
	if from != "" && f == 0 {
		warn("from", "unrecognised year %q ignored", from)
	}
	if until != "" && u == 0 {
		warn("until", "unrecognised year %q ignored", until)
	}
	if f != 0 && u != 0 && f > u {
		warn("from", "drinking window %d-%d runs backwards; ignored", f, u)
		return nil
	}
	return vocab.Window(f, u)
}

// size reads Cave's sizes: a plain number of 50 or more is millilitres and a
// smaller one litres; "75cl", "1.5L" and named sizes as usual. Cave reads an
// empty or unreadable size as 750ml.
func size(s string, warn func(field, format string, args ...any)) int {
	if s == "" {
		return cellar.Standard
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64); err == nil && f > 0 {
		if f < 50 {
			return int(f*1000 + 0.5)
		}
		return int(f + 0.5)
	}
	ml, err := cellar.ParseSize(s)
	if err != nil {
		warn("size", "unrecognised size %q; using 750ml", s)
		return cellar.Standard
	}
	return ml
}

// price reads an amount per bottle. Cave ignores currency signs and reads
// a comma followed by one or two digits as a decimal comma ("12,50").
func price(s string, warn func(field, format string, args ...any)) *cellar.Money {
	clean := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' || r == '-' {
			return r
		}
		return -1
	}, s)
	if i := strings.LastIndexByte(clean, ','); i >= 0 && !strings.Contains(clean, ".") {
		if d := len(clean) - i - 1; d == 1 || d == 2 {
			clean = clean[:i] + "." + clean[i+1:]
		}
	} else if i >= 0 && i > strings.LastIndexByte(clean, '.') {
		// "1.250,50": dots group thousands, the comma is the decimal point.
		clean = strings.ReplaceAll(clean[:i], ".", "") + "." + clean[i+1:]
	}
	if s != "" && clean == "" {
		warn("price", "unrecognised price %q ignored", s)
		return nil
	}
	return vocab.Money(clean, "", func(format string, args ...any) { warn("price", format, args...) })
}

// place builds a location from Cave's columns; see the package comment.
func place(home, rack, row, slot string, warn func(field, format string, args ...any)) cellar.Location {
	var l cellar.Location
	for _, p := range []string{home, rack} {
		if p != "" {
			l.Path = append(l.Path, p)
		}
	}
	if row != "" {
		if n, ok := number(row, "row", "r"); ok && n >= 1 && n <= MaxRowOrSlot {
			l.Grid = &cellar.Grid{Row: n}
		} else if ok && n > MaxRowOrSlot {
			warn("row", "row %q is past %d; kept in the location", row, MaxRowOrSlot)
			l.Path = append(l.Path, row)
		} else {
			l.Path = append(l.Path, row)
		}
	}
	if slot != "" {
		n, ok := number(slot, "slot", "s", "#")
		if !ok || n < 1 || n > MaxRowOrSlot {
			warn("slot", "unrecognised slot %q ignored", slot)
		} else {
			if l.Grid == nil {
				l.Grid = &cellar.Grid{}
			}
			l.Grid.Column = n
		}
	}
	return l
}

// number reads "4", or "4" after one of prefixes ("Row 4", "R4", "#4").
func number(s string, prefixes ...string) (int, bool) {
	t := strings.ToLower(strings.TrimSpace(s))
	for _, p := range prefixes {
		if rest, ok := strings.CutPrefix(t, p); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil {
				return n, true
			}
		}
	}
	n, err := strconv.Atoi(t)
	return n, err == nil
}

// Words Cave's guide lists for its colours, in English and French, and
// their German, Spanish and Italian equivalents. A style word wins over a
// colour, as in Cave ("White - Sweet" is sweet), but decant keeps both.
var (
	styleWords = map[string]cellar.Style{
		"sparkling": cellar.StyleSparkling, "effervescent": cellar.StyleSparkling,
		"petillant": cellar.StyleSparkling, "mousseux": cellar.StyleSparkling,
		"schaumwein": cellar.StyleSparkling, "sekt": cellar.StyleSparkling,
		"espumoso": cellar.StyleSparkling, "spumante": cellar.StyleSparkling,
		"sweet": cellar.StyleDessert, "dessert": cellar.StyleDessert, "doux": cellar.StyleDessert,
		"liquoreux": cellar.StyleDessert, "moelleux": cellar.StyleDessert,
		"suss": cellar.StyleDessert, "suß": cellar.StyleDessert, "dulce": cellar.StyleDessert,
		"dolce":     cellar.StyleDessert,
		"fortified": cellar.StyleFortified, "mute": cellar.StyleFortified,
		"fortifie": cellar.StyleFortified, "likorwein": cellar.StyleFortified,
		"generoso": cellar.StyleFortified, "fortificado": cellar.StyleFortified,
		"liquoroso": cellar.StyleFortified, "fortificato": cellar.StyleFortified,
	}
	colourWords = map[string]cellar.Colour{
		"red": cellar.ColourRed, "rouge": cellar.ColourRed, "rot": cellar.ColourRed,
		"tinto": cellar.ColourRed, "rosso": cellar.ColourRed,
		"white": cellar.ColourWhite, "blanc": cellar.ColourWhite, "weiss": cellar.ColourWhite,
		"weiß": cellar.ColourWhite, "blanco": cellar.ColourWhite, "bianco": cellar.ColourWhite,
		"rose": cellar.ColourRose, "rosado": cellar.ColourRose, "rosato": cellar.ColourRose,
		"orange": cellar.ColourOrange,
	}
	stylePriority = []cellar.Style{cellar.StyleSparkling, cellar.StyleFortified, cellar.StyleDessert}
)

// parseColour reads a Colour cell. ok is false when it has no word Cave
// knows.
func parseColour(s string) (c cellar.Colour, st cellar.Style, ok bool) {
	found := map[cellar.Style]bool{}
	for _, w := range strings.Fields(cellar.FoldName(s)) {
		if x, hit := styleWords[w]; hit {
			found[x] = true
		}
		if x, hit := colourWords[w]; hit && c == "" {
			c = x
		}
	}
	for _, x := range stylePriority {
		if found[x] {
			return c, x, true
		}
	}
	if c != "" {
		return c, cellar.StyleStill, true
	}
	return "", "", false
}

// formatColour writes Cave's words. Cave keeps one of Red, White, Rose,
// Sparkling, Sweet and Fortified, and a style word wins over a colour in
// the same cell, so "Rose Sparkling" is sparkling to Cave and still rosé
// to decant. Cave reads a blank or unknown word as red. loss says what
// Cave doesn't keep, if anything.
func formatColour(c cellar.Colour, s cellar.Style) (word, loss string) {
	colour := map[cellar.Colour]string{
		cellar.ColourRed: "Red", cellar.ColourWhite: "White", cellar.ColourRose: "Rose",
		cellar.ColourOrange: "Orange", // Cave reads it as red, and says so
	}[c]
	style, styled := map[cellar.Style]string{
		cellar.StyleSparkling: "Sparkling", cellar.StyleDessert: "Sweet", cellar.StyleFortified: "Fortified",
	}[s]
	switch {
	case styled:
		word = strings.TrimSpace(colour + " " + style)
		if c != "" && c != cellar.ColourWhite {
			loss = "colours of sparkling, sweet and fortified wines (Cave keeps the style)"
		}
		return word, loss
	case (s == "" || s == cellar.StyleStill) && colour != "" && c != cellar.ColourOrange:
		return colour, ""
	}
	return colour, "orange wines, other styles and unknown colours (Cave reads them as red)"
}

// Encode implements [codec.Codec]. It writes "cave-import.csv", or
// "cave-import-1.csv", "-2", … when there are more than [MaxLines] lines.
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
	var lines []*group          // in order of first appearance
	open := map[string]*group{} // the line still taking bottles, by content

	for _, b := range c.Bottles() {
		if !b.InCellar() {
			lost.Add("removed bottles", b.ID)
			continue
		}
		w := c.Wine(b.WineID)
		rec := make([]string, len(Header))
		set := func(name, v string) { rec[col[name]] = v }
		producer := ""
		if p := c.Producer(w.ProducerID); p != nil {
			producer = p.Name
		}
		o := w.Origin
		appellation := firstNonEmpty(o.Appellation, o.Subregion)
		switch {
		case producer == "":
			// Cave needs a producer; the wine's name stands in.
			set("Producer", w.Name)
		case strings.EqualFold(w.Name, producer) || strings.EqualFold(w.Name, appellation):
			set("Producer", producer) // as Decode names a wine without a cuvee
		default:
			set("Producer", producer)
			set("Cuvee", w.Name)
		}
		set("Vintage", w.Vintage.String())
		if w.Vintage == cellar.UnknownVintage {
			lost.Add("bottles of unknown vintage (Cave skips lines without one)", b.ID)
		}
		colour, loss := formatColour(w.Colour, w.Style)
		set("Colour", colour)
		if loss != "" {
			lost.Add(loss, w.ID)
		}
		set("Country", o.Country)
		set("Region", o.Region)
		set("Appellation", appellation)
		set("Classification", o.Classification)
		set("Varietal", vocab.Grapes(w.Varietals))
		set("Size", strconv.Itoa(b.SizeML))
		if d := w.DrinkWindow; d != nil {
			set("BeginConsume", vocab.IntString(d.From))
			set("EndConsume", vocab.IntString(d.Until))
		}
		if p := b.Purchase; p != nil {
			set("Price", vocab.Amount(p.Price))
			set("Store", p.Source)
			if vocab.Currency(p.Price) != "" {
				lost.Add("price currencies (Cave records none)", b.ID)
			}
			if p.Date != nil || p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
				lost.Add("purchase dates and other purchase details", b.ID)
			}
		}
		home, rack, row, slot, ok := formatPlace(b.Location)
		set("Cellar", home)
		set("Rack", rack)
		set("Row", row)
		set("Slot", slot)
		if !ok {
			lost.Add("parts of locations Cave can't hold (depth, rows or slots past 40, rack names past 40 characters)", b.ID)
		}
		if b.Notes != "" || len(b.Tastings) > 0 {
			lost.Add("bottle notes, tastings and ratings (Cave imports none)", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}
		key := strings.Join(rec, "\x00")
		if g := open[key]; g != nil && g.n < MaxPerLine {
			g.n++
		} else { // a new line, or the next once one holds MaxPerLine
			g = &group{rec: rec, n: 1}
			open[key] = g
			lines = append(lines, g)
		}
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			lost.Add("wines with no bottles", w.ID)
		}
		o := w.Origin
		if o.Appellation != "" && o.Subregion != "" {
			lost.Add("subregions (Cave has one of appellation and subregion)", w.ID)
		}
		if o.Vineyard != "" || o.Designation != "" {
			lost.Add("vineyards and designations", w.ID)
		}
		if len(w.Ratings) > 0 || w.Notes != "" {
			lost.Add("wine ratings and notes", w.ID)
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

	var files []codec.File
	per := MaxLines - 1
	for start := 0; start < len(lines) || start == 0; start += per {
		end := min(start+per, len(lines))
		wr := tabular.NewWriter(Header, false)
		for _, g := range lines[start:end] {
			rec := append([]string(nil), g.rec...)
			rec[col["Quantity"]] = strconv.Itoa(g.n)
			wr.Write(rec)
		}
		data, err := wr.Bytes()
		if err != nil {
			return nil, nil, err
		}
		files = append(files, codec.File{Data: data})
		if end >= len(lines) {
			break
		}
	}
	for i := range files {
		if len(files) == 1 {
			files[i].Name = "cave-import.csv"
		} else {
			files[i].Name = fmt.Sprintf("cave-import-%d.csv", i+1)
		}
	}
	if len(files) > 1 {
		rep.Warnf("", 0, "", "split into %d files: Cave imports at most %d lines per file", len(files), MaxLines)
	}
	lost.Report(rep)
	return files, rep, nil
}

// formatPlace turns a location into Cave's Cellar, Rack, Row and Slot. ok
// is false when part of it doesn't fit.
func formatPlace(l cellar.Location) (home, rack, row, slot string, ok bool) {
	ok = true
	p := l.Path
	if g := l.Grid; g != nil {
		if g.Row > 0 {
			if g.Row <= MaxRowOrSlot {
				row = strconv.Itoa(g.Row)
			} else {
				ok = false
			}
		}
		if g.Column > 0 {
			if g.Column <= MaxRowOrSlot {
				slot = strconv.Itoa(g.Column)
			} else {
				ok = false
			}
		}
		if g.Depth > 0 {
			ok = false
		}
	}
	if row == "" && len(p) >= 2 {
		row, p = p[len(p)-1], p[:len(p)-1]
	}
	switch len(p) {
	case 0:
	case 1:
		rack = p[0]
	default:
		home, rack = p[0], strings.Join(p[1:], " / ")
	}
	if len([]rune(rack)) > maxRackNameLen {
		ok = false
	}
	if rack == "" && (row != "" || slot != "") {
		row, slot = "", "" // Cave can't place a row without a rack
		ok = false
	}
	return home, rack, row, slot, ok
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
