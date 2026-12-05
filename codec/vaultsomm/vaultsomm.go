// Package vaultsomm reads VaultSomm's CSV export and import template, and
// writes the import template.
//
// VaultSomm (vaultsomm.com) values a collection rather than tracking what
// was drunk, so its files hold one row per wine and size with a quantity,
// and no colour, country, currency, removal or tasting columns. The import
// template is
//
//	name,producer,vintage,region,appellation,varietal,format,quantity,
//	purchase_price,purchase_date,drink_from,drink_to,storage_location,notes
//
// and the export (Settings, Data, "vaultsomm-cellar.csv") is
//
//	Name,Producer,Vintage,Region,Appellation,Varietal,Format,Quantity,
//	Purchase Price,Current Value,Drink From,Drink To,Storage,Notes
//
// VaultSomm's importer, as its web app's code showed in December 2026,
// requires a name and producer, reads a blank vintage as non-vintage and
// rejects years before 1900, keeps the format text as given, reads prices
// as US dollars after removing "$" and ",", and splits rows on line breaks
// even inside quotes. Its export writes "Unknown" for an unknown vintage.
//
// Encode writes the bottles still in the cellar, one row per group of
// bottles that would give identical rows. Removed bottles are left out,
// since VaultSomm values what you hold. A wine with no region gets its
// country in the region column, because VaultSomm looks up critic scores
// by region and has no country column. Line breaks become spaces.
package vaultsomm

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
const Name = "vaultsomm"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindImport = "import" // the import template (what Encode writes)
	KindExport = "export" // VaultSomm's own CSV export
)

// Header is VaultSomm's import template header, in its order.
var Header = []string{
	"name", "producer", "vintage", "region", "appellation", "varietal", "format", "quantity",
	"purchase_price", "purchase_date", "drink_from", "drink_to", "storage_location", "notes",
}

// locationSep joins a bottle's location path into the one storage_location
// column, and splits it again on the way back.
const locationSep = " / "

func init() { codec.Register(Codec{}) }

// Codec is the VaultSomm codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

// kind tells VaultSomm's template from its export. Both need their whole
// set of distinctive columns: "storage_location" for the template,
// "Current Value" and "Storage" for the export.
func kind(header []string) string {
	common := []string{"name", "producer", "vintage", "varietal", "format", "purchase price", "drink from", "drink to"}
	switch {
	case tabular.HasAll(header, append(common, "storage_location")...):
		return KindImport
	case tabular.HasAll(header, append(common, "current value", "storage")...):
		return KindExport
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
		return nil, nil, fmt.Errorf("vaultsomm: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("vaultsomm: %w", err)
		}
		k := kind(t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("vaultsomm: %s: not a VaultSomm file", f.Name)
		}
		for r := range t.Rows() {
			if err := decodeRow(b, rep, r, k); err != nil {
				return nil, nil, fmt.Errorf("vaultsomm: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("vaultsomm: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

// decodeRow reads a row of either kind. Their shared columns differ only
// in case and underscores, which [tabular.Row.Get] ignores.
func decodeRow(b *build.Builder, rep *codec.Report, r *tabular.Row, k string) error {
	warn := func(col string) func(string, ...any) {
		return func(format string, args ...any) { r.Warnf(rep, col, format, args...) }
	}
	producer := r.Get("producer")
	name := r.Get("name")
	v, err := cellar.ParseVintage(vocab.Clean(r.Get("vintage"))) // the export writes "Unknown"
	if err != nil {
		r.Warnf(rep, "vintage", "%v; treated as unknown", err)
	}
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	w := cellar.Wine{
		ProducerID: pid,
		Name:       name,
		Vintage:    v,
		Origin: cellar.Origin{
			Region:      vocab.Clean(r.Get("region")),
			Appellation: vocab.Clean(r.Get("appellation")),
		},
		Varietals:   vocab.Varietals(r.Get("varietal")),
		DrinkWindow: vocab.Window(year(r, rep, "drink_from"), year(r, rep, "drink_to")),
	}
	// Only the export's money is certainly VaultSomm's own US dollars; a
	// template may have been filled in from anywhere.
	currency := ""
	if k == KindExport {
		currency = "USD"
		w.MarketValue = vocab.Money(r.Get("Current Value"), currency, warn("Current Value"))
	}
	if w.Name == "" {
		w.Name = producer
	}
	if w.Name == "" {
		r.Warnf(rep, "", "row with neither name nor producer skipped")
		return nil
	}
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}

	bt := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: r.Get("notes")}
	if s := r.Get("format"); s != "" {
		if ml, err := cellar.ParseSize(s); err == nil {
			bt.SizeML = ml
		} else {
			r.Warnf(rep, "format", "%v; assumed 750ml", err)
		}
	}
	loc := r.Get("storage_location")
	if k == KindExport {
		loc = r.Get("Storage")
	}
	if loc != "" {
		for _, part := range strings.Split(loc, locationSep) {
			if part = strings.TrimSpace(part); part != "" {
				bt.Location.Path = append(bt.Location.Path, part)
			}
		}
	}
	p := cellar.Purchase{
		Date:  vocab.DatePtr(r.Get("purchase_date"), warn("purchase_date")),
		Price: vocab.Money(r.Get("purchase_price"), currency, warn("purchase_price")),
	}
	if p != (cellar.Purchase{}) {
		bt.Purchase = &p
	}
	n := 1
	if q := r.Get("quantity"); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 0 {
			r.Warnf(rep, "quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	bt.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = b.Bottles(bt, n)
	return err
}

// year reads a drinking-window year, warning about anything that isn't one.
func year(r *tabular.Row, rep *codec.Report, col string) int {
	s := r.Get(col)
	y := vocab.Year(s)
	if y == 0 && s != "" {
		r.Warnf(rep, col, "invalid year %q ignored", s)
	}
	return y
}

// Encode implements [codec.Codec]. It writes "vaultsomm-import.csv".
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
			lost.Add("removed bottles (VaultSomm values what you hold)", b.ID)
			continue
		}
		w := c.Wine(b.WineID)
		rec := make([]string, len(Header))
		set := func(name, v string) { rec[col[name]] = v }

		set("name", w.Name)
		if p := c.Producer(w.ProducerID); p != nil {
			set("producer", p.Name)
		} else {
			lost.Add("producers (none recorded; VaultSomm requires one)", w.ID)
		}
		switch y, ok := w.Vintage.Year(); {
		case w.Vintage == cellar.UnknownVintage:
			lost.Add("unknown vintages (VaultSomm reads a blank vintage as NV)", w.ID)
		case ok && y < 1900:
			lost.Add("bottles of vintages before 1900 (VaultSomm rejects them)", b.ID)
			continue
		default:
			set("vintage", w.Vintage.String())
		}
		set("region", w.Origin.Region)
		if w.Origin.Region == "" {
			set("region", w.Origin.Country)
		}
		set("appellation", firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion))
		set("varietal", vocab.Grapes(w.Varietals))
		set("format", formatSize(b.SizeML))
		if w.DrinkWindow != nil {
			set("drink_from", vocab.IntString(w.DrinkWindow.From))
			set("drink_to", vocab.IntString(w.DrinkWindow.Until))
		}
		set("storage_location", strings.Join(b.Location.Path, locationSep))
		if b.Location.Grid != nil {
			lost.Add("rack positions", b.ID)
		}
		set("notes", b.Notes)
		if p := b.Purchase; p != nil {
			set("purchase_price", vocab.Amount(p.Price))
			set("purchase_date", vocab.ISODate(p.Date))
			if vocab.Currency(p.Price) != "" {
				lost.Add("price currencies (VaultSomm assumes its own)", b.ID)
			}
			if p.Source != "" || p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
				lost.Add("purchase sources, notes, order numbers and delivery dates", b.ID)
			}
		}
		if len(b.Tastings) > 0 {
			lost.Add("tasting notes and ratings", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}

		for i, v := range rec {
			if strings.ContainsAny(v, "\r\n") {
				rec[i] = strings.Join(strings.Fields(v), " ")
				lost.Add("line breaks in text (VaultSomm's importer splits rows on them; replaced with spaces)", b.ID)
			}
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
		if w.Colour != "" || w.Style != "" {
			lost.Add("colours and styles", w.ID)
		}
		if w.Origin.Country != "" && w.Origin.Region != "" {
			lost.Add("countries (VaultSomm has no column; used as the region when there is none)", w.ID)
		}
		if len(w.Ratings) > 0 {
			lost.Add("wine ratings", w.ID)
		}
		if w.Notes != "" {
			lost.Add("wine notes", w.ID)
		}
		if w.MarketValue != nil {
			lost.Add("market values (VaultSomm makes its own)", w.ID)
		}
		if w.PeakWindow != nil {
			lost.Add("peak windows", w.ID)
		}
	}

	wr := tabular.NewWriter(Header, false)
	for _, k := range order {
		g := groups[k]
		g.rec[col["quantity"]] = strconv.Itoa(g.n)
		wr.Write(g.rec)
	}
	data, err := wr.Bytes()
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "vaultsomm-import.csv", Data: data}}, rep, nil
}

// formatSize writes millilitres the way VaultSomm lists sizes: "375ml",
// "750ml", "1.5L", "3L".
func formatSize(ml int) string {
	if ml < 1000 {
		return strconv.Itoa(ml) + "ml"
	}
	return strconv.FormatFloat(float64(ml)/1000, 'f', -1, 64) + "L"
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
