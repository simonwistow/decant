// Package oeni reads and writes Oeni's Excel import template.
//
// Oeni (oeni.app) imports an .xlsx file built from its template, whose
// first sheet has the columns
//
//	Wine name*, Bottle size*, Type*, Cellar*, Quantity*,
//	Appellation/Region*, Winery*, Vintage, Purchase price, Personal notes
//
// (an asterisk marks a required column). Bottle size and Type are chosen
// from lists, which the template enforces with drop-downs: sizes such as
// "Standard (75 cl)" and "Magnum (1.5 L)", and the types Red, Rosé, White,
// Red Sparkling, Rosé Sparkling, White Sparkling, Sweet and Fortified (its
// help also lists Orange). Cellar names one of the user's cellars. Oeni has
// no export of its own beyond an insurance PDF, as far as is known.
//
// Encode writes "oeni-import.xlsx" with the bottles still in the cellar,
// one row per group of bottles that would give identical rows. Decode
// reads the template, so it inflates a zip, and fails with
// [codec.ErrTooLarge] past [codec.MaxInflated].
package oeni

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/build"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/codec/internal/vocab"
	"github.com/simonwistow/decant/internal/xlsx"
)

// Name is the codec's registered name.
const Name = "oeni"

// KindImport is the only file kind: Oeni's import template.
const KindImport = "import"

// Header is the template's header row, asterisks and all.
var Header = []string{
	"Wine name*", "Bottle size*", "Type*", "Cellar*", "Quantity*", "Appellation/Region*", "Winery*",
	"Vintage", "Purchase price", "Personal notes",
}

// sizes are the template's bottle sizes, smallest first.
var sizes = []struct {
	label string
	ml    int
}{
	{"Piccolo (20 cl)", 200}, {"Fillette (37.5 cl)", 375}, {"Désirée (50 cl)", 500}, {"Clavelin (62 cl)", 620},
	{"Standard (75 cl)", 750}, {"Litron (1 L)", 1000}, {"Magnum (1.5 L)", 1500}, {"Jéroboam (3 L)", 3000},
	{"Réhoboam (4.5 L)", 4500}, {"Impériale (5 L)", 5000}, {"Mathusalem (6 L)", 6000}, {"Salmanazar (9 L)", 9000},
	{"Balthazar (12 L)", 12000}, {"Nabuchodonosor (15 L)", 15000}, {"Melchior (18 L)", 18000}, {"Melchisédech (30 L)", 30000},
}

// defaultCellar fills the required Cellar column for bottles with no
// location.
const defaultCellar = "Cellar"

func init() { codec.Register(Codec{}) }

// Codec is the Oeni codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func isZip(b []byte) bool { return bytes.HasPrefix(b, []byte("PK\x03\x04")) }

func recognised(header []string) bool {
	return tabular.HasAll(clean(header), "Wine name", "Bottle size", "Type", "Cellar", "Appellation/Region", "Winery")
}

// clean drops the asterisks that mark required columns.
func clean(header []string) []string {
	out := make([]string, len(header))
	for i, h := range header {
		out[i] = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(h), "*"))
	}
	return out
}

var errStop = errors.New("stop")

// Detect implements [codec.Codec]. It reads a workbook's first row only.
// A workbook that expands past [codec.MaxInflated] before its first row is
// claimed, as Maybe, so that Decode can say it is too large rather than
// leave it unrecognised.
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if !isZip(f.Data) {
			continue
		}
		var header []string
		err := xlsx.RowsLimited(bytes.NewReader(f.Data), int64(len(f.Data)), codec.MaxInflated, func(r []string) error {
			header = r
			return errStop
		})
		switch {
		case errors.Is(err, errStop) && recognised(header):
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: KindImport, Confidence: codec.Certain})
		case errors.Is(err, xlsx.ErrTooLarge):
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: KindImport, Confidence: codec.Maybe})
		}
	}
	return out
}

// table turns a workbook's first sheet into a [tabular.Table], so that rows
// are read the way every other codec reads them.
func table(f codec.File) (*tabular.Table, error) {
	if !isZip(f.Data) {
		return nil, fmt.Errorf("%s: not an .xlsx workbook", f.Name)
	}
	var w *tabular.Writer
	rows := 0
	err := xlsx.RowsLimited(bytes.NewReader(f.Data), int64(len(f.Data)), codec.MaxInflated, func(r []string) error {
		if w == nil {
			w = tabular.NewWriter(clean(r), false)
			return nil
		}
		if strings.Join(r, "") == "" {
			return nil // templates carry hundreds of formatted, empty rows
		}
		// Every row is at least one bottle, so a file with more rows than
		// bottles allowed can stop here.
		if rows++; rows > codec.MaxBottles {
			return fmt.Errorf("%w: more than %d rows", codec.ErrTooManyBottles, codec.MaxBottles)
		}
		w.Write(r)
		return nil
	})
	if errors.Is(err, xlsx.ErrTooLarge) {
		return nil, fmt.Errorf("%s: %w (more than %s)", f.Name, codec.ErrTooLarge, megabytes(codec.MaxInflated))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	if w == nil {
		return nil, fmt.Errorf("%s: %w", f.Name, tabular.ErrNoHeader)
	}
	data, err := w.Bytes()
	if err != nil {
		return nil, err
	}
	return tabular.Read(codec.File{Name: f.Name, Data: data})
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("oeni: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		t, err := table(f)
		if err != nil {
			return nil, nil, fmt.Errorf("oeni: %w", err)
		}
		if !recognised(t.Header) {
			return nil, nil, fmt.Errorf("oeni: %s: not an Oeni import file", f.Name)
		}
		for r := range t.Rows() {
			if err := decodeRow(b, rep, r); err != nil {
				return nil, nil, fmt.Errorf("oeni: %s:%d: %w", f.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("oeni: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

// megabytes writes a limit for people: "16 MB", or "100 bytes" for one
// under a megabyte.
func megabytes(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%d MB", n>>20)
}

// whole turns a spreadsheet number such as "2021.0" into "2021".
func whole(s string) string {
	if i := strings.IndexByte(s, '.'); i > 0 && strings.Trim(s[i+1:], "0") == "" {
		return s[:i]
	}
	return s
}

func decodeRow(b *build.Builder, rep *codec.Report, r *tabular.Row) error {
	name := r.Get("Wine name")
	if name == "" {
		r.Warnf(rep, "Wine name", "row with no wine name skipped")
		return nil
	}
	producer := r.Get("Winery")
	v, err := cellar.ParseVintage(whole(r.Get("Vintage")))
	if err != nil {
		r.Warnf(rep, "Vintage", "%v; treated as unknown", err)
	}
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	colour, style := parseType(r.Get("Type"))
	if t := r.Get("Type"); t != "" && colour == "" && style == "" {
		r.Warnf(rep, "Type", "unrecognised type %q ignored", t)
	}
	w := cellar.Wine{
		ProducerID: pid, Name: name, Vintage: v, Colour: colour, Style: style,
		Origin: cellar.Origin{Appellation: vocab.Clean(r.Get("Appellation/Region"))},
	}
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}
	bt := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: r.Get("Personal notes")}
	if s := r.Get("Bottle size"); s != "" {
		if ml, ok := parseSize(s); ok {
			bt.SizeML = ml
		} else {
			r.Warnf(rep, "Bottle size", "unrecognised size %q; assumed 750ml", s)
		}
	}
	if c := r.Get("Cellar"); c != "" {
		bt.Location.Path = []string{c}
	}
	if m := vocab.Money(r.Get("Purchase price"), "", func(format string, args ...any) {
		r.Warnf(rep, "Purchase price", format, args...)
	}); m != nil {
		bt.Purchase = &cellar.Purchase{Price: m}
	}
	n := 1
	if q := whole(r.Get("Quantity")); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 0 {
			r.Warnf(rep, "Quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	bt.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = b.Bottles(bt, n)
	return err
}

// sizeAmount finds the amount in a size label: "(37.5 cl)", "Split
// 37,5cl", "Magnum 1,5L".
var sizeAmount = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(ml|cl|l)\b`)

func parseSize(s string) (int, bool) {
	for _, z := range sizes {
		if strings.EqualFold(z.label, s) {
			return z.ml, true
		}
	}
	if m := sizeAmount.FindStringSubmatch(s); m != nil {
		if ml, err := cellar.ParseSize(m[1] + m[2]); err == nil {
			return ml, true
		}
	}
	ml, err := cellar.ParseSize(s)
	return ml, err == nil
}

// sizeLabel returns the template's label for ml, or the nearest one and
// false when the template has no such size.
func sizeLabel(ml int) (string, bool) {
	best := sizes[0]
	for _, z := range sizes {
		if z.ml == ml {
			return z.label, true
		}
		if math.Abs(float64(z.ml-ml)) < math.Abs(float64(best.ml-ml)) {
			best = z
		}
	}
	return best.label, false
}

func parseType(s string) (cellar.Colour, cellar.Style) {
	k := strings.ToLower(strings.TrimSpace(s))
	switch k {
	case "":
		return "", ""
	case "sweet":
		return "", cellar.StyleDessert
	case "fortified":
		return "", cellar.StyleFortified
	}
	var c cellar.Colour
	switch {
	case strings.HasPrefix(k, "red"):
		c = cellar.ColourRed
	case strings.HasPrefix(k, "white"):
		c = cellar.ColourWhite
	case strings.HasPrefix(k, "rosé"), strings.HasPrefix(k, "rose"):
		c = cellar.ColourRose
	case strings.HasPrefix(k, "orange"):
		c = cellar.ColourOrange
	}
	if strings.Contains(k, "sparkling") {
		return c, cellar.StyleSparkling
	}
	if c != "" {
		return c, cellar.StyleStill
	}
	return "", ""
}

var colourNames = map[cellar.Colour]string{
	cellar.ColourRed: "Red", cellar.ColourWhite: "White", cellar.ColourRose: "Rosé", cellar.ColourOrange: "Orange",
}

// formatType returns Oeni's type for a wine, and whether it says all that
// decant knew. Oeni has no sparkling orange and no colour for sweet or
// fortified wines.
func formatType(c cellar.Colour, s cellar.Style) (string, bool) {
	switch s {
	case cellar.StyleSparkling:
		switch c {
		case cellar.ColourRed, cellar.ColourRose:
			return colourNames[c] + " Sparkling", true
		}
		return "White Sparkling", c == cellar.ColourWhite
	case cellar.StyleDessert:
		return "Sweet", c == ""
	case cellar.StyleFortified:
		return "Fortified", c == ""
	case "", cellar.StyleStill:
		return colourNames[c], c != ""
	}
	return colourNames[c], false
}

// Encode implements [codec.Codec].
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	type group struct {
		rec []xlsx.Cell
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
		size, exact := sizeLabel(b.SizeML)
		if !exact {
			lost.Add("bottle sizes Oeni doesn't list (the nearest is written)", b.ID)
		}
		typ, full := formatType(w.Colour, w.Style)
		if typ == "" {
			lost.Add("types (unknown; Oeni requires one)", w.ID)
		} else if !full {
			lost.Add("colours and styles Oeni's types can't express", w.ID)
		}
		place := defaultCellar
		if len(b.Location.Path) > 0 {
			place = b.Location.Path[0]
		}
		if len(b.Location.Path) > 1 || b.Location.Grid != nil {
			lost.Add("places within a cellar (Oeni's import takes the cellar only)", b.ID)
		}
		producer := ""
		if p := c.Producer(w.ProducerID); p != nil {
			producer = p.Name
		} else {
			lost.Add("wineries (none recorded; Oeni requires one)", w.ID)
		}
		vintage := ""
		switch y, ok := w.Vintage.Year(); {
		case ok:
			vintage = strconv.Itoa(y)
		case w.Vintage == cellar.NonVintage:
			lost.Add("non-vintage marks (Oeni's vintage is a year)", w.ID)
		}
		price := ""
		if p := b.Purchase; p != nil {
			price = vocab.Amount(p.Price)
			if vocab.Currency(p.Price) != "" {
				lost.Add("price currencies (Oeni assumes its own)", b.ID)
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
		rec := []xlsx.Cell{
			{Text: w.Name}, {Text: size}, {Text: typ}, {Text: place}, {Number: true},
			{Text: firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion, w.Origin.Region, w.Origin.Country)},
			{Text: producer}, {Text: vintage, Number: true}, {Text: price, Number: true}, {Text: b.Notes},
		}
		key := fmt.Sprint(rec)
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
		if n := len(nonEmpty(o.Appellation, o.Subregion, o.Region, o.Country)); n > 1 || o.Vineyard != "" || o.Designation != "" || o.Classification != "" {
			lost.Add("all but the most specific of appellation, region and country", w.ID)
		} else if n == 0 {
			lost.Add("appellations or regions (none recorded; Oeni requires one)", w.ID)
		}
		if len(w.Varietals) > 0 {
			lost.Add("grapes", w.ID)
		}
		if w.DrinkWindow != nil || w.PeakWindow != nil {
			lost.Add("drinking windows", w.ID)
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
	}

	rows := make([][]xlsx.Cell, 0, len(order)+1)
	head := make([]xlsx.Cell, len(Header))
	for i, h := range Header {
		head[i] = xlsx.Cell{Text: h}
	}
	rows = append(rows, head)
	for _, k := range order {
		g := groups[k]
		g.rec[4].Text = strconv.Itoa(g.n)
		rows = append(rows, g.rec)
	}
	data, err := xlsx.Write("Feuille 1", rows)
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "oeni-import.xlsx", Data: data}}, rep, nil
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func firstNonEmpty(ss ...string) string {
	if s := nonEmpty(ss...); len(s) > 0 {
		return s[0]
	}
	return ""
}
