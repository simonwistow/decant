// Package oeno reads the CSV export of Oeno by Vintec, the cellar app that
// Vintec, a maker of wine cabinets, ran with Vivino's label recognition.
// (Oeni, a different app, has its own codec.) Oeno has no import, so the
// codec can't write; Encode returns [codec.ErrNoEncode].
//
// Neither Vintec nor Oeno documents the export. Its layout comes from
// Cellarion (github.com/jagduvi1/Cellarion, AGPL-3.0; facts only, no code),
// whose importer reads real exports; docs/research/apps.md has the details.
// No real export has been seen here.
//
// One file holds two sections. The first describes the cabinets, one row per
// layer: Cabinet ID, Cabinet Label, Cabinet Brand, Cabinet Model, Column
// Index, Shelf Index, Layer Index, Layer ID, Disabled Slots, and totals. A
// row reading "User Bottles Details" then introduces the bottles, one row
// each: Bottle ID, Cabinet ID, Column ID, Shelf ID, Layer ID, Slot, Bottle
// Size Liters, Wine Year, Wine Type, Bottle Note, Wine Title, Wine Country
// (a two-letter code), Wine Region, Wine Winery, Purchase Cost, Purchase
// Currency, Purchase Date, Opened On and Consumed On. Missing values are
// "null"; a bottle not in a cabinet has null cabinet and layer.
//
// Oeno wrote two dialects: early exports leave cells bare and don't escape
// quotes ("Reserve" bottle, a 2" cork), later ones quote every cell and may
// open with a title row. A quoted note may span lines. Cells are split so
// that a quote opens a quoted cell only at its start and closes it only
// before a comma or the end of a line; a record that doesn't come out with
// its section's number of cells is read again a line at a time.
//
// A bottle's location is its cabinet's label, plus "Column N" when the
// cabinet has more than one column, and a grid position: the shelf as the
// row, the slot as the column, and the layer as the depth. Oeno's layers
// are front and back on sliding shelves, but rows stacked on one shelf in
// some cabinets; the file doesn't say which.
package oeno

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
const Name = "oeno"

// KindExport is the one file kind, as reported in [codec.Match.Kind].
const KindExport = "export"

// Markers in the export.
const (
	cabinetHeader = "Cabinet ID"
	bottleHeader  = "Bottle ID"
	bottlesTitle  = "User Bottles Details"
)

// maxNoteLines bounds how far a quoted cell may run on before it is taken
// to be an unescaped quote instead.
const maxNoteLines = 200

func init() { codec.Register(Codec{}) }

// Codec is the Oeno by Vintec codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

// Detect implements [codec.Codec]. It claims a file in which a line begins
// a bottle section ("Bottle ID", with Wine Title and Layer ID) or a cabinet
// section ("Cabinet ID", with Layer ID and Disabled Slots), within its
// first 64 KiB.
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		data := f.Data
		if len(data) > 64<<10 {
			data = data[:64<<10]
		}
		text, _, err := tabular.Decode(data)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			if headerKind(split(strings.TrimRight(line, "\r"))) != "" {
				out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: KindExport, Confidence: codec.Certain})
				break
			}
		}
	}
	return out
}

// headerKind says which section's header cells is, or "".
func headerKind(cells []string) string {
	if len(cells) == 0 {
		return ""
	}
	has := func(names ...string) bool { return tabular.HasAll(cells, names...) }
	switch strings.TrimSpace(cells[0]) {
	case bottleHeader:
		if has("Wine Title", "Layer ID") {
			return bottleHeader
		}
	case cabinetHeader:
		if has("Layer ID", "Disabled Slots") {
			return cabinetHeader
		}
	}
	return ""
}

// layer is one row of the cabinet section.
type layer struct {
	cabinet             string
	column, shelf, deep int
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("oeno: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		text, _, err := tabular.Decode(f.Data)
		if err != nil {
			return nil, nil, fmt.Errorf("oeno: %s: %w", f.Name, err)
		}
		if err := decodeFile(b, rep, f.Name, text); err != nil {
			return nil, nil, fmt.Errorf("oeno: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

func decodeFile(b *build.Builder, rep *codec.Report, name, text string) error {
	layers := map[string]layer{}
	labels := map[string]string{}        // cabinet ID → label
	columns := map[string]map[int]bool{} // cabinet ID → its column indexes
	var header []string
	section := ""
	bottles := 0
	for rec := range records(text) {
		cells := rec.cells
		if k := headerKind(cells); k != "" {
			section, header = k, cells
			continue
		}
		if section == "" || blank(cells) {
			continue
		}
		row := map[string]string{}
		for i, h := range header {
			if i < len(cells) {
				if v := strings.TrimSpace(cells[i]); v != "" && v != "null" {
					row[strings.TrimSpace(h)] = v
				}
			}
		}
		if section == cabinetHeader {
			id, lid := row["Cabinet ID"], row["Layer ID"]
			if id == "" || lid == "" {
				continue
			}
			l := layer{cabinet: id, column: atoi(row["Column Index"]), shelf: atoi(row["Shelf Index"]), deep: atoi(row["Layer Index"])}
			layers[lid] = l
			if labels[id] == "" {
				labels[id] = firstNonEmpty(row["Cabinet Label"], "Cabinet "+id)
			}
			if columns[id] == nil {
				columns[id] = map[int]bool{}
			}
			columns[id][l.column] = true
			continue
		}
		if row["Bottle ID"] == "" {
			continue
		}
		bottles++
		warn := func(field, format string, args ...any) { rep.Warnf(name, rec.line, field, format, args...) }
		if err := decodeBottle(b, row, warn, func(lid, cabinet string) cellar.Location {
			return locate(layers, labels, columns, lid, cabinet, row["Slot"], warn)
		}); err != nil {
			return fmt.Errorf("%s:%d: %w", name, rec.line, err)
		}
	}
	if section == "" {
		return fmt.Errorf("%s: not an Oeno export", name)
	}
	if bottles == 0 {
		rep.Warnf(name, 0, "", "no bottles: the file has no %q section, or it is empty", bottlesTitle)
	}
	return nil
}

// used lists the bottle columns read into fields, or deliberately left out
// (Oeno's internal IDs for columns and shelves); the rest become extras.
var used = map[string]bool{
	"Bottle ID": true, "Cabinet ID": true, "Column ID": true, "Shelf ID": true, "Layer ID": true,
	"Slot": true, "Bottle Size Liters": true, "Wine Year": true, "Wine Type": true, "Bottle Note": true,
	"Wine Title": true, "Wine Country": true, "Wine Region": true, "Wine Winery": true,
	"Purchase Cost": true, "Purchase Currency": true, "Purchase Date": true, "Consumed On": true,
}

func decodeBottle(b *build.Builder, row map[string]string, warn func(field, format string, args ...any),
	locate func(layerID, cabinet string) cellar.Location) error {
	producer, title := row["Wine Winery"], row["Wine Title"]
	if title == "" {
		if producer == "" {
			warn("Wine Title", "bottle %s with no wine or winery skipped", row["Bottle ID"])
			return nil
		}
		title = producer
	}
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	v := cellar.UnknownVintage
	if y := row["Wine Year"]; y == "1001" {
		v = cellar.NonVintage
	} else if y != "" {
		if v, err = cellar.ParseVintage(y); err != nil {
			warn("Wine Year", "%v; treated as unknown", err)
		}
	}
	w := cellar.Wine{
		ProducerID: pid,
		Name:       title,
		Vintage:    v,
		Origin:     cellar.Origin{Country: vocab.CountryCode(row["Wine Country"]), Region: row["Wine Region"]},
	}
	if t := row["Wine Type"]; t != "" {
		var ok bool
		if w.Colour, w.Style, ok = parseType(t); !ok {
			warn("Wine Type", "unrecognised type %q kept as an extra", t)
			w.Extras = map[string]string{Name + ":Wine Type": t}
		}
	}
	wid, err := b.Wine(b.WineKey(producer, title, v), w, nil)
	if err != nil {
		return err
	}
	bt := cellar.Bottle{
		WineID:      wid,
		SizeML:      size(row["Bottle Size Liters"], warn),
		Notes:       row["Bottle Note"],
		Location:    locate(row["Layer ID"], row["Cabinet ID"]),
		ExternalIDs: map[string]string{Name: row["Bottle ID"]},
	}
	price := vocab.Money(row["Purchase Cost"], row["Purchase Currency"], func(format string, args ...any) {
		warn("Purchase Cost", format, args...)
	})
	date := vocab.DatePtr(row["Purchase Date"], func(format string, args ...any) { warn("Purchase Date", format, args...) })
	if price != nil || date != nil {
		bt.Purchase = &cellar.Purchase{Price: price, Date: date}
	}
	if s := row["Consumed On"]; s != "" {
		bt.Removal = &cellar.Removal{Reason: cellar.RemovalDrunk,
			Date: vocab.DatePtr(s, func(format string, args ...any) { warn("Consumed On", format, args...) })}
	}
	unused := map[string]string{}
	for k, val := range row {
		if !used[k] {
			unused[k] = val
		}
	}
	bt.Extras = tabular.Extras(nil, Name, unused)
	_, err = b.Bottles(bt, 1)
	return err
}

// locate turns a bottle's layer and slot into a location.
func locate(layers map[string]layer, labels map[string]string, columns map[string]map[int]bool,
	layerID, cabinet, slot string, warn func(field, format string, args ...any)) cellar.Location {
	if layerID == "" && cabinet == "" {
		return cellar.Location{} // not in a cabinet
	}
	l, ok := layers[layerID]
	if !ok {
		warn("Layer ID", "layer %q isn't among the cabinets; bottle placed by cabinet only", layerID)
		if cabinet == "" {
			return cellar.Location{}
		}
		return cellar.Location{Path: []string{firstNonEmpty(labels[cabinet], "Cabinet "+cabinet)}}
	}
	loc := cellar.Location{Path: []string{labels[l.cabinet]}}
	if len(columns[l.cabinet]) > 1 {
		loc.Path = append(loc.Path, "Column "+strconv.Itoa(l.column))
	}
	g := cellar.Grid{Row: max(l.shelf, 0), Column: max(atoi(slot), 0), Depth: max(l.deep, 0)}
	if g != (cellar.Grid{}) {
		loc.Grid = &g
	}
	return loc
}

// parseType reads Oeno's types, which follow Vivino's ("Red Wine",
// "Dessert Wine"). ok is false for a type it doesn't know.
func parseType(s string) (cellar.Colour, cellar.Style, bool) {
	k := strings.ToLower(s)
	switch {
	case strings.Contains(k, "sparkling") || strings.Contains(k, "champagne"):
		if strings.Contains(k, "rosé") || strings.Contains(k, "rose") {
			return cellar.ColourRose, cellar.StyleSparkling, true
		}
		return "", cellar.StyleSparkling, true
	case strings.Contains(k, "dessert") || strings.Contains(k, "sweet"):
		return "", cellar.StyleDessert, true
	case strings.Contains(k, "fortified") || strings.Contains(k, "port") || strings.Contains(k, "sherry"):
		return "", cellar.StyleFortified, true
	case strings.Contains(k, "rosé") || strings.Contains(k, "rose"):
		return cellar.ColourRose, cellar.StyleStill, true
	case strings.Contains(k, "orange"):
		return cellar.ColourOrange, cellar.StyleStill, true
	case strings.Contains(k, "white"):
		return cellar.ColourWhite, cellar.StyleStill, true
	case strings.Contains(k, "red"):
		return cellar.ColourRed, cellar.StyleStill, true
	}
	return "", "", false
}

// size reads litres ("0.75"); a missing size is a standard bottle.
func size(s string, warn func(field, format string, args ...any)) int {
	if s == "" {
		return cellar.Standard
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	if err != nil || f <= 0 || f > 100 {
		warn("Bottle Size Liters", "unrecognised size %q; using 750ml", s)
		return cellar.Standard
	}
	return int(f*1000 + 0.5)
}

// Encode implements [codec.Codec]: Oeno has no import, so it always fails
// with [codec.ErrNoEncode].
func (Codec) Encode(*cellar.Cellar) ([]codec.File, *codec.Report, error) {
	return nil, nil, fmt.Errorf("%w: Oeno by Vintec has no import; convert to the app you are moving to", codec.ErrNoEncode)
}

// record is one logical row of the file, and the line it starts on.
type record struct {
	cells []string
	line  int
}

// records splits text into rows of cells; see the package comment.
func records(text string) func(yield func(record) bool) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	return func(yield func(record) bool) {
		want := 0 // cells in the current section's header
		for i := 0; i < len(lines); i++ {
			cells, open := splitOpen(lines[i])
			if open {
				if joined, n, ok := runOn(lines, i, want); ok {
					cells = joined
					i += n
				} else {
					cells = toggle(lines[i], want, cells)
				}
			}
			if headerKind(cells) != "" {
				want = len(cells)
			}
			if !yield(record{cells: cells, line: i + 1}) {
				return
			}
		}
	}
}

// runOn joins lines[i] with the lines after it until its open quote closes.
// It succeeds when the record then has want cells (any, when want is 0) and
// no continuation line would make a row of want cells by itself, which
// would mean the quote has swallowed rows. n is the number of lines joined
// on.
func runOn(lines []string, i, want int) (cells []string, n int, ok bool) {
	text := lines[i]
	for n = 1; i+n < len(lines) && n <= maxNoteLines; n++ {
		next := lines[i+n]
		if c, _ := splitOpen(next); want > 0 && len(c) == want {
			return nil, 0, false
		}
		text += "\n" + next
		var open bool
		if cells, open = splitOpen(text); !open {
			return cells, n, want == 0 || len(cells) == want
		}
	}
	return nil, 0, false
}

// toggle reads a line whose quote never closes, as an unescaped quote in
// the bare dialect: every quote toggles quoting. It keeps that reading if
// it gives want cells, and fallback otherwise.
func toggle(line string, want int, fallback []string) []string {
	var cells []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '"' && in && i+1 < len(line) && line[i+1] == '"':
			cur.WriteByte('"')
			i++
		case c == '"':
			in = !in
		case c == ',' && !in:
			cells = append(cells, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	cells = append(cells, cur.String())
	if want > 0 && len(cells) != want {
		return fallback
	}
	return cells
}

// split is splitOpen without the flag.
func split(s string) []string {
	cells, _ := splitOpen(s)
	return cells
}

// splitOpen splits s into cells. A quote opens a quoted cell only at the
// start of a cell; inside one, "" is a quote, and a quote closes the cell
// only before a comma or the end of s; any other quote is literal. open
// reports a quoted cell still open at the end of s.
func splitOpen(s string) (cells []string, open bool) {
	var cur strings.Builder
	start, in := true, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case in && c == '"' && i+1 < len(s) && s[i+1] == '"':
			cur.WriteByte('"')
			i++
		case in && c == '"' && (i+1 == len(s) || s[i+1] == ','):
			in = false
		case in:
			cur.WriteByte(c)
		case c == '"' && start:
			in, start = true, false
		case c == ',':
			cells = append(cells, cur.String())
			cur.Reset()
			start = true
		default:
			cur.WriteByte(c)
			start = false
		}
	}
	return append(cells, cur.String()), in
}

func blank(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
