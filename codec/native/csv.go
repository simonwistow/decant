package native

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
)

// CSV is the native CSV codec: one file, one row per bottle, with the
// bottle's wine and producer repeated on each row so the file reads well in
// a spreadsheet.
//
// A wine with no bottles gets a row with the bottle columns empty, and a
// producer with no wines a row with only producer columns, so nothing is
// lost.
//
// Simple lists (location path, tags, aliases) are joined with ";", with "\"
// escaping a literal ";" or "\". Varietals read "Pinot Noir (50%); Chardonnay".
// Structured fields (ratings, tastings, external IDs, extras) are JSON within
// the cell. Files are written as UTF-8 with a byte-order mark, so that Excel
// opens them with the right encoding.
//
// Row order is preserved for bottles. Producers and wines come back in the
// order they are first used.
type CSV struct{}

// Name implements [codec.Codec].
func (CSV) Name() string { return "csv" }

// row is the entities one CSV line describes. Any may be nil.
type row struct {
	p *cellar.Producer
	w *cellar.Wine
	b *cellar.Bottle
}

type entity int

const (
	producerCol entity = iota
	wineCol
	bottleCol
)

// column ties a header name to the field it carries. get returns "" for an
// empty value; set is only called with a non-empty value.
type column struct {
	name   string
	entity entity
	get    func(r row) (string, error)
	set    func(r row, s string) error
}

// columns is the native CSV layout. Its order is the header order.
var columns = []column{
	{"producer_id", producerCol, func(r row) (string, error) { return r.p.ID, nil }, func(r row, s string) error { r.p.ID = s; return nil }},
	{"producer_name", producerCol, func(r row) (string, error) { return r.p.Name, nil }, func(r row, s string) error { r.p.Name = s; return nil }},
	{"producer_sort_name", producerCol, func(r row) (string, error) { return r.p.SortName, nil }, func(r row, s string) error { r.p.SortName = s; return nil }},
	{"producer_aliases", producerCol, func(r row) (string, error) { return joinList(r.p.Aliases), nil }, func(r row, s string) error { r.p.Aliases = splitList(s); return nil }},
	{"producer_country", producerCol, func(r row) (string, error) { return r.p.Country, nil }, func(r row, s string) error { r.p.Country = s; return nil }},
	{"producer_website", producerCol, func(r row) (string, error) { return r.p.Website, nil }, func(r row, s string) error { r.p.Website = s; return nil }},
	{"producer_external_ids", producerCol, func(r row) (string, error) { return jsonCell(r.p.ExternalIDs) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.p.ExternalIDs) }},
	{"producer_extras", producerCol, func(r row) (string, error) { return jsonCell(r.p.Extras) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.p.Extras) }},

	{"wine_id", wineCol, func(r row) (string, error) { return r.w.ID, nil }, func(r row, s string) error { r.w.ID = s; return nil }},
	{"wine_name", wineCol, func(r row) (string, error) { return r.w.Name, nil }, func(r row, s string) error { r.w.Name = s; return nil }},
	{"vintage", wineCol, func(r row) (string, error) { return r.w.Vintage.String(), nil }, func(r row, s string) (err error) {
		r.w.Vintage, err = cellar.ParseVintage(s)
		return err
	}},
	{"colour", wineCol, func(r row) (string, error) { return string(r.w.Colour), nil }, func(r row, s string) error { r.w.Colour = cellar.Colour(s); return nil }},
	{"style", wineCol, func(r row) (string, error) { return string(r.w.Style), nil }, func(r row, s string) error { r.w.Style = cellar.Style(s); return nil }},
	{"varietals", wineCol, func(r row) (string, error) { return formatVarietals(r.w.Varietals), nil }, func(r row, s string) (err error) {
		r.w.Varietals, err = parseVarietals(s)
		return err
	}},
	{"country", wineCol, func(r row) (string, error) { return r.w.Origin.Country, nil }, func(r row, s string) error { r.w.Origin.Country = s; return nil }},
	{"region", wineCol, func(r row) (string, error) { return r.w.Origin.Region, nil }, func(r row, s string) error { r.w.Origin.Region = s; return nil }},
	{"subregion", wineCol, func(r row) (string, error) { return r.w.Origin.Subregion, nil }, func(r row, s string) error { r.w.Origin.Subregion = s; return nil }},
	{"appellation", wineCol, func(r row) (string, error) { return r.w.Origin.Appellation, nil }, func(r row, s string) error { r.w.Origin.Appellation = s; return nil }},
	{"vineyard", wineCol, func(r row) (string, error) { return r.w.Origin.Vineyard, nil }, func(r row, s string) error { r.w.Origin.Vineyard = s; return nil }},
	{"designation", wineCol, func(r row) (string, error) { return r.w.Origin.Designation, nil }, func(r row, s string) error { r.w.Origin.Designation = s; return nil }},
	{"classification", wineCol, func(r row) (string, error) { return r.w.Origin.Classification, nil }, func(r row, s string) error { r.w.Origin.Classification = s; return nil }},
	{"abv", wineCol, func(r row) (string, error) { return formatFloat(r.w.ABV), nil }, func(r row, s string) (err error) {
		r.w.ABV, err = strconv.ParseFloat(s, 64)
		return err
	}},
	{"drink_from", wineCol, func(r row) (string, error) { return rangeEnd(r.w.DrinkWindow, true), nil }, func(r row, s string) error { return setRangeEnd(&r.w.DrinkWindow, true, s) }},
	{"drink_until", wineCol, func(r row) (string, error) { return rangeEnd(r.w.DrinkWindow, false), nil }, func(r row, s string) error { return setRangeEnd(&r.w.DrinkWindow, false, s) }},
	{"peak_from", wineCol, func(r row) (string, error) { return rangeEnd(r.w.PeakWindow, true), nil }, func(r row, s string) error { return setRangeEnd(&r.w.PeakWindow, true, s) }},
	{"peak_until", wineCol, func(r row) (string, error) { return rangeEnd(r.w.PeakWindow, false), nil }, func(r row, s string) error { return setRangeEnd(&r.w.PeakWindow, false, s) }},
	{"market_value", wineCol, func(r row) (string, error) { return moneyAmount(r.w.MarketValue), nil }, func(r row, s string) error { return setMoneyAmount(&r.w.MarketValue, s) }},
	{"market_currency", wineCol, func(r row) (string, error) { return moneyCurrency(r.w.MarketValue), nil }, func(r row, s string) error { return setMoneyCurrency(&r.w.MarketValue, s) }},
	{"ratings", wineCol, func(r row) (string, error) { return jsonCell(r.w.Ratings) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.w.Ratings) }},
	{"wine_notes", wineCol, func(r row) (string, error) { return r.w.Notes, nil }, func(r row, s string) error { r.w.Notes = s; return nil }},
	{"wine_external_ids", wineCol, func(r row) (string, error) { return jsonCell(r.w.ExternalIDs) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.w.ExternalIDs) }},
	{"wine_extras", wineCol, func(r row) (string, error) { return jsonCell(r.w.Extras) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.w.Extras) }},

	{"bottle_id", bottleCol, func(r row) (string, error) { return r.b.ID, nil }, func(r row, s string) error { r.b.ID = s; return nil }},
	{"size_ml", bottleCol, func(r row) (string, error) { return strconv.Itoa(r.b.SizeML), nil }, func(r row, s string) (err error) {
		r.b.SizeML, err = strconv.Atoi(s)
		return err
	}},
	{"location", bottleCol, func(r row) (string, error) { return joinList(r.b.Location.Path), nil }, func(r row, s string) error { r.b.Location.Path = splitList(s); return nil }},
	{"grid_row", bottleCol, func(r row) (string, error) { return gridPart(r.b, 0), nil }, func(r row, s string) error { return setGridPart(r.b, 0, s) }},
	{"grid_column", bottleCol, func(r row) (string, error) { return gridPart(r.b, 1), nil }, func(r row, s string) error { return setGridPart(r.b, 1, s) }},
	{"grid_depth", bottleCol, func(r row) (string, error) { return gridPart(r.b, 2), nil }, func(r row, s string) error { return setGridPart(r.b, 2, s) }},
	{"purchase_date", bottleCol, func(r row) (string, error) { return dateCell(purchase(r.b).Date), nil }, func(r row, s string) error { return setDate(&ensurePurchase(r.b).Date, s) }},
	{"delivery_date", bottleCol, func(r row) (string, error) { return dateCell(purchase(r.b).DeliveryDate), nil }, func(r row, s string) error { return setDate(&ensurePurchase(r.b).DeliveryDate, s) }},
	{"purchase_price", bottleCol, func(r row) (string, error) { return moneyAmount(purchase(r.b).Price), nil }, func(r row, s string) error { return setMoneyAmount(&ensurePurchase(r.b).Price, s) }},
	{"purchase_currency", bottleCol, func(r row) (string, error) { return moneyCurrency(purchase(r.b).Price), nil }, func(r row, s string) error { return setMoneyCurrency(&ensurePurchase(r.b).Price, s) }},
	{"purchase_source", bottleCol, func(r row) (string, error) { return purchase(r.b).Source, nil }, func(r row, s string) error { ensurePurchase(r.b).Source = s; return nil }},
	{"purchase_address", bottleCol, func(r row) (string, error) { return purchase(r.b).Address, nil }, func(r row, s string) error { ensurePurchase(r.b).Address = s; return nil }},
	{"order_number", bottleCol, func(r row) (string, error) { return purchase(r.b).OrderNumber, nil }, func(r row, s string) error { ensurePurchase(r.b).OrderNumber = s; return nil }},
	{"purchase_note", bottleCol, func(r row) (string, error) { return purchase(r.b).Note, nil }, func(r row, s string) error { ensurePurchase(r.b).Note = s; return nil }},
	{"added_on", bottleCol, func(r row) (string, error) { return dateCell(r.b.AddedOn), nil }, func(r row, s string) error { return setDate(&r.b.AddedOn, s) }},
	{"removed", bottleCol, func(r row) (string, error) {
		if r.b.Removal != nil {
			return "yes", nil
		}
		return "", nil
	}, func(r row, s string) error {
		switch strings.ToLower(s) {
		case "yes", "true", "1":
			ensureRemoval(r.b)
			return nil
		case "no", "false", "0":
			return nil
		}
		return fmt.Errorf("want yes or blank, got %q", s)
	}},
	{"removal_date", bottleCol, func(r row) (string, error) { return dateCell(removal(r.b).Date), nil }, func(r row, s string) error { return setDate(&ensureRemoval(r.b).Date, s) }},
	{"removal_reason", bottleCol, func(r row) (string, error) { return string(removal(r.b).Reason), nil }, func(r row, s string) error {
		ensureRemoval(r.b).Reason = cellar.RemovalReason(s)
		return nil
	}},
	{"recipient", bottleCol, func(r row) (string, error) { return removal(r.b).Recipient, nil }, func(r row, s string) error { ensureRemoval(r.b).Recipient = s; return nil }},
	{"revenue", bottleCol, func(r row) (string, error) { return moneyAmount(removal(r.b).Revenue), nil }, func(r row, s string) error { return setMoneyAmount(&ensureRemoval(r.b).Revenue, s) }},
	{"revenue_currency", bottleCol, func(r row) (string, error) { return moneyCurrency(removal(r.b).Revenue), nil }, func(r row, s string) error { return setMoneyCurrency(&ensureRemoval(r.b).Revenue, s) }},
	{"removal_note", bottleCol, func(r row) (string, error) { return removal(r.b).Note, nil }, func(r row, s string) error { ensureRemoval(r.b).Note = s; return nil }},
	{"tastings", bottleCol, func(r row) (string, error) { return jsonCell(r.b.Tastings) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.b.Tastings) }},
	{"notes", bottleCol, func(r row) (string, error) { return r.b.Notes, nil }, func(r row, s string) error { r.b.Notes = s; return nil }},
	{"tags", bottleCol, func(r row) (string, error) { return joinList(r.b.Tags), nil }, func(r row, s string) error { r.b.Tags = splitList(s); return nil }},
	{"bottle_external_ids", bottleCol, func(r row) (string, error) { return jsonCell(r.b.ExternalIDs) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.b.ExternalIDs) }},
	{"bottle_extras", bottleCol, func(r row) (string, error) { return jsonCell(r.b.Extras) }, func(r row, s string) error { return json.Unmarshal([]byte(s), &r.b.Extras) }},
}

// Header returns the native CSV header.
func Header() []string {
	h := make([]string, len(columns))
	for i, c := range columns {
		h[i] = c.name
	}
	return h
}

// Detect implements [codec.Codec]. A file is native CSV when its header has
// the three ID columns.
func (CSV) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(f.Data, utf8BOM)))
		h, err := r.Read()
		if err != nil {
			continue
		}
		have := map[string]bool{}
		for _, n := range h {
			have[n] = true
		}
		if have["producer_id"] && have["wine_id"] && have["bottle_id"] {
			out = append(out, codec.Match{File: f.Name, Codec: "csv", Kind: "cellar", Confidence: codec.Certain})
		}
	}
	return out
}

// Encode implements [codec.Codec]. The single file is named "cellar.csv".
func (CSV) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	data, err := EncodeCSV(c)
	if err != nil {
		return nil, nil, err
	}
	return []codec.File{{Name: "cellar.csv", Data: data}}, &codec.Report{}, nil
}

// EncodeCSV returns c as a native CSV document.
func EncodeCSV(c *cellar.Cellar) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.Write(utf8BOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(Header()); err != nil {
		return nil, err
	}
	usedWines := map[string]bool{}
	usedProducers := map[string]bool{}
	write := func(r row) error {
		rec := make([]string, len(columns))
		for i, col := range columns {
			if (col.entity == producerCol && r.p == nil) || (col.entity == wineCol && r.w == nil) || (col.entity == bottleCol && r.b == nil) {
				continue
			}
			v, err := col.get(r)
			if err != nil {
				return fmt.Errorf("native csv: %s: %w", col.name, err)
			}
			rec[i] = v
		}
		return w.Write(rec)
	}
	for _, b := range c.Bottles() {
		wine := c.Wine(b.WineID)
		usedWines[wine.ID] = true
		usedProducers[wine.ProducerID] = true
		if err := write(row{p: c.Producer(wine.ProducerID), w: wine, b: b}); err != nil {
			return nil, err
		}
	}
	for _, wine := range c.Wines() {
		if usedWines[wine.ID] {
			continue
		}
		usedProducers[wine.ProducerID] = true
		if err := write(row{p: c.Producer(wine.ProducerID), w: wine}); err != nil {
			return nil, err
		}
	}
	for _, p := range c.Producers() {
		if !usedProducers[p.ID] {
			if err := write(row{p: p}); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// Decode implements [codec.Codec]. It expects exactly one file.
func (CSV) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) != 1 {
		return nil, nil, fmt.Errorf("native csv: want 1 file, got %d", len(files))
	}
	rep := &codec.Report{}
	c, err := decodeCSV(files[0].Name, files[0].Data, rep)
	if err != nil {
		return nil, nil, err
	}
	return c, rep, nil
}

// DecodeCSV parses a native CSV document. Inconsistencies that don't stop
// the import, such as a wine described differently on two rows, are
// returned as warnings.
func DecodeCSV(data []byte) (*cellar.Cellar, []codec.Warning, error) {
	rep := &codec.Report{}
	c, err := decodeCSV("", data, rep)
	if err != nil {
		return nil, nil, err
	}
	return c, rep.Warnings, nil
}

func decodeCSV(name string, data []byte, rep *codec.Report) (*cellar.Cellar, error) {
	fail := func(line int, format string, args ...any) error {
		prefix := "native csv"
		if name != "" {
			prefix += ": " + name
		}
		if line > 0 {
			prefix += ":" + strconv.Itoa(line)
		}
		return fmt.Errorf(prefix+": "+format, args...)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM)))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err == io.EOF {
		return nil, fail(0, "empty file")
	}
	if err != nil {
		return nil, fail(0, "%v", err)
	}
	index := map[string]int{} // column name -> position in the file
	for i, h := range header {
		h = strings.TrimSpace(h)
		if _, dup := index[h]; dup {
			return nil, fail(1, "duplicate column %q", h)
		}
		index[h] = i
	}
	known := map[string]bool{}
	for _, col := range columns {
		known[col.name] = true
	}
	for _, id := range []string{"producer_id", "wine_id", "bottle_id"} {
		if _, ok := index[id]; !ok {
			return nil, fail(1, "missing column %q", id)
		}
	}
	for _, h := range header {
		if !known[strings.TrimSpace(h)] {
			rep.Warnf(name, 1, h, "unknown column ignored")
		}
	}

	// Entities are collected first and added to the cellar afterwards, so
	// that a wine's producer exists before the wine is added whatever the
	// row order.
	var producers, wines, bottles []string
	pByID := map[string]*cellar.Producer{}
	wByID := map[string]*cellar.Wine{}
	bByID := map[string]*cellar.Bottle{}
	first := map[string]string{} // entity ID -> its encoded columns on first sight, to spot conflicts

	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fail(line, "%v", err)
		}
		cell := func(n string) string {
			if i, ok := index[n]; ok && i < len(rec) {
				return rec[i]
			}
			return ""
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue // blank line
		}
		var cur row
		if cell("producer_id") != "" {
			cur.p = &cellar.Producer{}
		}
		if cell("wine_id") != "" {
			cur.w = &cellar.Wine{}
		}
		if cell("bottle_id") != "" {
			cur.b = &cellar.Bottle{}
		}
		if cur.b != nil && cur.w == nil {
			return nil, fail(line, "bottle %q has no wine_id", cell("bottle_id"))
		}
		var sig [3]strings.Builder
		for _, col := range columns {
			v := cell(col.name)
			if (col.entity == producerCol && cur.p == nil) || (col.entity == wineCol && cur.w == nil) || (col.entity == bottleCol && cur.b == nil) {
				if strings.TrimSpace(v) != "" {
					return nil, fail(line, "%s is set but %s is empty", col.name, idColumn(col.entity))
				}
				continue
			}
			sig[col.entity].WriteString(v + "\x00")
			if v == "" {
				continue
			}
			if err := col.set(cur, v); err != nil {
				return nil, fail(line, "%s: %v", col.name, err)
			}
		}
		normalise(cur)
		if cur.w != nil && cur.p != nil {
			cur.w.ProducerID = cur.p.ID
		}
		if cur.b != nil {
			cur.b.WineID = cur.w.ID
		}

		if p := cur.p; p != nil {
			if _, seen := pByID[p.ID]; !seen {
				pByID[p.ID] = p
				producers = append(producers, p.ID)
				first["p:"+p.ID] = sig[producerCol].String()
			} else if first["p:"+p.ID] != sig[producerCol].String() {
				rep.Warnf(name, line, "producer_id", "producer %q differs from its first row; first row kept", p.ID)
			}
		}
		if w := cur.w; w != nil {
			if _, seen := wByID[w.ID]; !seen {
				wByID[w.ID] = w
				wines = append(wines, w.ID)
				first["w:"+w.ID] = sig[wineCol].String() + "\x01" + w.ProducerID
			} else if first["w:"+w.ID] != sig[wineCol].String()+"\x01"+w.ProducerID {
				rep.Warnf(name, line, "wine_id", "wine %q differs from its first row; first row kept", w.ID)
			}
		}
		if b := cur.b; b != nil {
			if _, dup := bByID[b.ID]; dup {
				return nil, fail(line, "bottle %q appears twice", b.ID)
			}
			bByID[b.ID] = b
			bottles = append(bottles, b.ID)
		}
	}

	c := cellar.New()
	for _, id := range producers {
		if _, err := c.AddProducer(*pByID[id]); err != nil {
			return nil, fail(0, "%v", err)
		}
	}
	for _, id := range wines {
		if _, err := c.AddWine(*wByID[id]); err != nil {
			return nil, fail(0, "%v", err)
		}
	}
	for _, id := range bottles {
		if _, err := c.AddBottle(*bByID[id]); err != nil {
			return nil, fail(0, "%v", err)
		}
	}
	return c, nil
}

func idColumn(e entity) string {
	return [...]string{"producer_id", "wine_id", "bottle_id"}[e]
}

// normalise turns empty optional structs into nil, which is how the model
// represents "not recorded". A CSV row can't tell the two apart.
func normalise(r row) {
	if b := r.b; b != nil {
		if b.Purchase != nil && *b.Purchase == (cellar.Purchase{}) {
			b.Purchase = nil
		}
		if g := b.Location.Grid; g != nil && *g == (cellar.Grid{}) {
			b.Location.Grid = nil
		}
	}
}

func jsonCell(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	switch string(b) {
	case "null", "{}", "[]":
		return "", nil
	}
	return string(b), nil
}

func formatFloat(f float64) string {
	if f == 0 {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func rangeEnd(r *cellar.YearRange, from bool) string {
	if r == nil {
		return ""
	}
	v := r.Until
	if from {
		v = r.From
	}
	if v == 0 {
		return ""
	}
	return strconv.Itoa(v)
}

func setRangeEnd(r **cellar.YearRange, from bool, s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	if *r == nil {
		*r = &cellar.YearRange{}
	}
	if from {
		(*r).From = n
	} else {
		(*r).Until = n
	}
	return nil
}

func moneyAmount(m *cellar.Money) string {
	if m == nil {
		return ""
	}
	return m.Amount()
}

func moneyCurrency(m *cellar.Money) string {
	if m == nil {
		return ""
	}
	return m.Currency
}

// setMoneyAmount and setMoneyCurrency can arrive in either order; the amount
// is reparsed once the currency is known, because the currency decides how
// many decimal places it has.
func setMoneyAmount(m **cellar.Money, s string) error {
	cur := ""
	if *m != nil {
		cur = (*m).Currency
	}
	v, err := cellar.ParseMoney(s, cur)
	if err != nil {
		return err
	}
	*m = &v
	return nil
}

func setMoneyCurrency(m **cellar.Money, s string) error {
	if *m == nil {
		return fmt.Errorf("currency %q without an amount", s)
	}
	v, err := cellar.ParseMoney((*m).Amount(), s)
	if err != nil {
		return err
	}
	*m = &v
	return nil
}

func dateCell(d *cellar.Date) string {
	if d == nil {
		return ""
	}
	return d.String()
}

func setDate(d **cellar.Date, s string) error {
	v, err := cellar.ParseDate(s)
	if err != nil {
		return err
	}
	*d = &v
	return nil
}

var (
	noPurchase cellar.Purchase
	noRemoval  cellar.Removal
)

func purchase(b *cellar.Bottle) *cellar.Purchase {
	if b.Purchase == nil {
		return &noPurchase
	}
	return b.Purchase
}

func ensurePurchase(b *cellar.Bottle) *cellar.Purchase {
	if b.Purchase == nil {
		b.Purchase = &cellar.Purchase{}
	}
	return b.Purchase
}

func removal(b *cellar.Bottle) *cellar.Removal {
	if b.Removal == nil {
		return &noRemoval
	}
	return b.Removal
}

func ensureRemoval(b *cellar.Bottle) *cellar.Removal {
	if b.Removal == nil {
		b.Removal = &cellar.Removal{}
	}
	return b.Removal
}

func gridPart(b *cellar.Bottle, i int) string {
	g := b.Location.Grid
	if g == nil {
		return ""
	}
	v := [...]int{g.Row, g.Column, g.Depth}[i]
	if v == 0 {
		return ""
	}
	return strconv.Itoa(v)
}

func setGridPart(b *cellar.Bottle, i int, s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	if b.Location.Grid == nil {
		b.Location.Grid = &cellar.Grid{}
	}
	switch i {
	case 0:
		b.Location.Grid.Row = n
	case 1:
		b.Location.Grid.Column = n
	default:
		b.Location.Grid.Depth = n
	}
	return nil
}

// joinList joins items with ";", escaping ";" and "\" with a backslash.
func joinList(items []string) string {
	esc := make([]string, len(items))
	for i, s := range items {
		s = strings.ReplaceAll(s, `\`, `\\`)
		esc[i] = strings.ReplaceAll(s, ";", `\;`)
	}
	return strings.Join(esc, ";")
}

// splitList reverses joinList.
func splitList(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case s[i] == ';':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	return append(out, cur.String())
}

func formatVarietals(vs []cellar.Varietal) string {
	items := make([]string, len(vs))
	for i, v := range vs {
		items[i] = v.Grape
		if v.Percent != 0 {
			items[i] += " (" + strconv.FormatFloat(v.Percent, 'f', -1, 64) + "%)"
		}
	}
	return joinList(items)
}

func parseVarietals(s string) ([]cellar.Varietal, error) {
	var out []cellar.Varietal
	for _, item := range splitList(s) {
		v := cellar.Varietal{Grape: strings.TrimSpace(item)}
		if strings.HasSuffix(v.Grape, "%)") {
			if open := strings.LastIndex(v.Grape, " ("); open >= 0 {
				pct, err := strconv.ParseFloat(v.Grape[open+2:len(v.Grape)-2], 64)
				if err == nil {
					v.Grape, v.Percent = v.Grape[:open], pct
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}
