// Package cellarion reads Cellarion's export and writes a file Cellarion
// imports. Cellarion (github.com/jagduvi1/Cellarion) is an open-source,
// self-hostable cellar app.
//
// Its formats are defined in its source (read 2026-12-07; AGPL, facts
// only): backend/src/services/cellarExport.js writes the export, and
// frontend/src/utils/importMappers.js reads imports.
//
// The export is "Export cellar data": data.json, alone or in a zip with the
// user's photos. It is an object with "schema": "cellarion-export@1" and
// "cellars", each with a "cellarName", its racks and its "bottles", one
// item per bottle. The importer also takes a plain array of such items, an
// object with a "bottles" array, and CSV whose header uses the same names
// (wineName, producer, vintage, …), where a "quantity" column stands for
// that many bottles. decant reads all of these but the zip; data.json from
// inside it reads.
//
// An item: wineName, producer, vintage (a year or "NV"), country, region,
// appellation, type (red, white, rosé, sparkling, dessert, fortified),
// colour (of a sparkling, dessert or fortified wine), category ("other" for
// a drink that isn't wine), grapes, bottleSize ("750ml"), dateAdded,
// price and currency, purchaseDate, purchaseLocation, barcode, location (free
// text), notes, drinkFrom, drinkTo, rating and ratingScale ("5", "20" or
// "100"), rackName with rackPosition (a slot) or a row and column (the export
// writes rackRow and rackCol, the importer reads row and col), and for a
// bottle that has left the cellar addToHistory, consumedReason (drank,
// gifted, sold, other), consumedAt, consumedNote and consumedRating. The
// export adds reviews, a sommelier's maturity window, photos and more;
// decant reads reviews as tastings and the maturity's peak as the peak
// window, and keeps the rest as extras.
//
// Encode writes "cellarion-import.json", a plain array of bottles, which
// Cellarion's bottle import reads into the cellar the user picks. (The
// export's own shape would go through "Import a cellar", which replaces a
// cellar of the same name.)
package cellarion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/build"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/codec/internal/vocab"
)

// Name is the codec's registered name.
const Name = "cellarion"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindExport = "export" // the data.json object, or a plain array
	KindCSV    = "csv"
)

// Schema is the export's schema marker.
const Schema = "cellarion-export@1"

func init() { codec.Register(Codec{}) }

// Codec is the Cellarion codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(f codec.File) string {
	data := bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf"))
	head := data
	if len(head) > 64<<10 {
		head = head[:64<<10]
	}
	trimmed := bytes.TrimLeft(head, " \t\r\n")
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		if bytes.Contains(head, []byte(`"`+Schema+`"`)) || bytes.Contains(head, []byte(`"wineName"`)) {
			return KindExport
		}
		return ""
	}
	// The CSV header is case sensitive in Cellarion, as here.
	h := tabular.Peek(f)
	have := map[string]bool{}
	for _, c := range h {
		have[c] = true
	}
	if have["wineName"] && have["producer"] && have["vintage"] {
		return KindCSV
	}
	return ""
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if k := kind(f); k != "" {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: k, Confidence: codec.Certain})
		}
	}
	return out
}

// item is one bottle (or, with a quantity, several) as Cellarion writes it.
type item struct {
	fields map[string]any
	used   map[string]bool
	cellar string // the export's cellar, when it has more than one
	file   string
	line   int // CSV only
}

func (it *item) raw(k string) any {
	it.used[k] = true
	return it.fields[k]
}

// str returns a field as text: numbers as written, absent as "".
func (it *item) str(k string) string {
	switch v := it.raw(k).(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func (it *item) num(k string) (float64, bool) {
	s := it.str(k)
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return f, err == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
}

func (it *item) int(k string) int {
	f, ok := it.num(k)
	if !ok || f < 0 || f > 1e6 {
		return 0
	}
	return int(f)
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("cellarion: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		var items []*item
		var err error
		switch kind(f) {
		case KindExport:
			items, err = readJSON(f)
		case KindCSV:
			items, err = readCSV(f)
		default:
			err = fmt.Errorf("%s: not a Cellarion file", f.Name)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("cellarion: %w", err)
		}
		for _, it := range items {
			if err := decodeItem(b, rep, it); err != nil {
				return nil, nil, fmt.Errorf("cellarion: %s: %w", f.Name, err)
			}
		}
	}
	return b.Cellar(), rep, nil
}

func readJSON(f codec.File) ([]*item, error) {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf"))))
	d.UseNumber()
	var top any
	if err := d.Decode(&top); err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	var out []*item
	add := func(list any, cellarName string) {
		arr, _ := list.([]any)
		for _, x := range arr {
			if m, ok := x.(map[string]any); ok {
				out = append(out, &item{fields: m, used: map[string]bool{}, cellar: cellarName, file: f.Name})
			}
		}
	}
	switch t := top.(type) {
	case []any:
		add(t, "")
	case map[string]any:
		if cellars, ok := t["cellars"].([]any); ok {
			for _, c := range cellars {
				if m, ok := c.(map[string]any); ok {
					name := ""
					if len(cellars) > 1 {
						name, _ = m["cellarName"].(string)
					}
					add(m["bottles"], strings.TrimSpace(name))
				}
			}
		} else {
			add(t["bottles"], "")
		}
	}
	return out, nil
}

func readCSV(f codec.File) ([]*item, error) {
	t, err := tabular.Read(f)
	if err != nil {
		return nil, err
	}
	var out []*item
	for r := range t.Rows() {
		m := map[string]any{}
		for _, h := range t.Header {
			if v := r.Get(h); v != "" {
				m[h] = v
			}
		}
		out = append(out, &item{fields: m, used: map[string]bool{}, file: f.Name, line: r.Line})
	}
	return out, t.Err()
}

func decodeItem(b *build.Builder, rep *codec.Report, it *item) error {
	warn := func(field, format string, args ...any) { rep.Warnf(it.file, it.line, field, format, args...) }
	name, producer := it.str("wineName"), it.str("producer")
	if name == "" && producer == "" {
		warn("wineName", "bottle with no wine name or producer skipped")
		return nil
	}
	if name == "" {
		name = producer
	}
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	v := cellar.UnknownVintage
	if s := it.str("vintage"); s != "" {
		if v, err = cellar.ParseVintage(s); err != nil {
			warn("vintage", "%v; treated as unknown", err)
		}
	}
	w := cellar.Wine{
		ProducerID: pid,
		Name:       name,
		Vintage:    v,
		Origin: cellar.Origin{
			Country:     vocab.Country(it.str("country")),
			Region:      it.str("region"),
			Appellation: it.str("appellation"),
		},
		DrinkWindow: vocab.Window(it.int("drinkFrom"), it.int("drinkTo")),
	}
	var ok bool
	if w.Colour, w.Style, ok = parseType(it.str("type"), it.str("colour")); !ok {
		warn("type", "unrecognised type %q kept as an extra", it.str("type"))
		it.used["type"] = false
	}
	if strings.EqualFold(it.str("category"), "other") {
		w.Style = cellar.StyleOther
	}
	switch g := it.raw("grapes").(type) {
	case []any:
		for _, x := range g {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				w.Varietals = append(w.Varietals, cellar.Varietal{Grape: strings.TrimSpace(s)})
			}
		}
	case string:
		w.Varietals = vocab.Varietals(g)
	}
	if r := rating(it, "rating", "ratingScale"); r != nil {
		w.Ratings = []cellar.Rating{*r}
	}
	if m, ok := it.raw("maturity").(map[string]any); ok && m["relative"] != true {
		year := func(k string) int {
			n, _ := m[k].(json.Number)
			y, _ := strconv.Atoi(n.String())
			return y
		}
		w.PeakWindow = vocab.Window(year("peakFrom"), year("peakUntil"))
		if w.PeakWindow != nil {
			delete(m, "peakFrom")
			delete(m, "peakUntil")
		}
		if len(m) > 0 {
			it.used["maturity"] = false
		}
	}
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}

	bt := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: it.str("notes")}
	if s := it.str("bottleSize"); s != "" {
		if bt.SizeML, err = cellar.ParseSize(s); err != nil {
			warn("bottleSize", "unrecognised size %q; using 750ml", s)
			bt.SizeML = cellar.Standard
		}
	}
	bt.AddedOn = date(it.str("dateAdded"), warn, "dateAdded")
	if s := it.str("barcode"); s != "" {
		bt.ExternalIDs = map[string]string{"barcode": s}
	}
	price := vocab.Money(vocab.LocaleAmount(it.str("price")), it.str("currency"), func(format string, args ...any) { warn("price", format, args...) })
	pdate := date(it.str("purchaseDate"), warn, "purchaseDate")
	if store := it.str("purchaseLocation"); price != nil || pdate != nil || store != "" {
		bt.Purchase = &cellar.Purchase{Price: price, Date: pdate, Source: store}
	}
	bt.Location = place(it)
	if s := it.str("addToHistory"); s == "true" || it.str("consumedReason") != "" || it.str("consumedAt") != "" {
		bt.Removal = &cellar.Removal{
			Reason: map[string]cellar.RemovalReason{"drank": cellar.RemovalDrunk, "gifted": cellar.RemovalGifted,
				"sold": cellar.RemovalSold, "other": cellar.RemovalOther}[strings.ToLower(it.str("consumedReason"))],
			Date: date(it.str("consumedAt"), warn, "consumedAt"),
			Note: it.str("consumedNote"),
		}
		if r := rating(it, "consumedRating", "consumedRatingScale"); r != nil {
			bt.Tastings = append(bt.Tastings, cellar.Tasting{Date: bt.Removal.Date, Rating: r})
		}
	}
	if revs, ok := it.raw("reviews").([]any); ok {
		for _, x := range revs {
			m, ok := x.(map[string]any)
			if !ok {
				continue
			}
			sub := &item{fields: m, used: map[string]bool{}}
			t := cellar.Tasting{Note: sub.str("tasting"), Rating: rating(sub, "rating", "ratingScale"),
				Date: date(sub.str("createdAt"), func(string, string, ...any) {}, "")}
			bt.Tastings = append(bt.Tastings, t)
		}
	}
	n := 1
	if q := it.str("quantity"); q != "" {
		if n, err = strconv.Atoi(q); err != nil || n < 1 {
			warn("quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	bt.Extras = extras(it)
	_, err = b.Bottles(bt, n)
	return err
}

// place builds a location: the cellar (when the export has several), then
// the rack or, with no rack, the free-text location, which is then kept as
// an extra.
func place(it *item) cellar.Location {
	var l cellar.Location
	if it.cellar != "" {
		l.Path = append(l.Path, it.cellar)
	}
	rack, free := it.str("rackName"), it.str("location")
	switch {
	case rack != "":
		l.Path = append(l.Path, rack)
		it.used["location"] = free == ""
	case free != "":
		l.Path = append(l.Path, free)
	}
	row, col := it.int("row"), it.int("col")
	if row == 0 && col == 0 {
		row, col = it.int("rackRow"), it.int("rackCol")
	}
	if rack != "" && (row > 0 || col > 0) {
		l.Grid = &cellar.Grid{Row: row, Column: col}
		it.used["rackPosition"] = true
	} else {
		it.used["rackPosition"] = false // a slot without a grid: kept
	}
	return l
}

// rating reads a score and its scale ("5" when none is given).
func rating(it *item, score, scale string) *cellar.Rating {
	s, ok := it.num(score)
	if !ok || s <= 0 {
		return nil
	}
	max := 5.0
	if m, ok := it.num(scale); ok && m > 0 {
		max = m
	}
	return &cellar.Rating{Source: "me", Score: s, Max: max}
}

// date reads "2024-10-30" or the date of an ISO timestamp.
func date(s string, warn func(field, format string, args ...any), field string) *cellar.Date {
	if s == "" {
		return nil
	}
	if len(s) > 10 && s[10] == 'T' {
		s = s[:10]
	}
	d, err := cellar.ParseDate(s)
	if err != nil {
		warn(field, "%v; ignored", err)
		return nil
	}
	return &d
}

// extras keeps every field decant has no place for, JSON-encoded when it
// isn't text.
func extras(it *item) map[string]string {
	var out map[string]string
	keys := make([]string, 0, len(it.fields))
	for k := range it.fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if it.used[k] {
			continue
		}
		var s string
		switch v := it.fields[k].(type) {
		case string:
			s = strings.TrimSpace(v)
		case json.Number:
			s = v.String()
		case nil:
		default:
			b, err := json.Marshal(v)
			if err != nil {
				continue
			}
			s = string(b)
		}
		if s == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[Name+":"+k] = s
	}
	return out
}

func parseType(typ, colour string) (cellar.Colour, cellar.Style, bool) {
	c := map[string]cellar.Colour{"red": cellar.ColourRed, "white": cellar.ColourWhite,
		"rosé": cellar.ColourRose, "rose": cellar.ColourRose}[strings.ToLower(colour)]
	switch t := strings.ToLower(strings.TrimSpace(typ)); t {
	case "":
		return c, "", true
	case "red", "white", "rosé", "rose":
		return map[string]cellar.Colour{"red": cellar.ColourRed, "white": cellar.ColourWhite,
			"rosé": cellar.ColourRose, "rose": cellar.ColourRose}[t], cellar.StyleStill, true
	case "sparkling":
		return c, cellar.StyleSparkling, true
	case "dessert":
		return c, cellar.StyleDessert, true
	case "fortified":
		return c, cellar.StyleFortified, true
	}
	return c, "", false
}

// out is one bottle as Encode writes it, in the importer's names.
type out struct {
	WineName            string          `json:"wineName"`
	Producer            string          `json:"producer"`
	Vintage             string          `json:"vintage,omitempty"`
	Country             string          `json:"country,omitempty"`
	Region              string          `json:"region,omitempty"`
	Appellation         string          `json:"appellation,omitempty"`
	Type                string          `json:"type,omitempty"`
	Colour              string          `json:"colour,omitempty"`
	Category            string          `json:"category,omitempty"`
	Grapes              []string        `json:"grapes,omitempty"`
	BottleSize          string          `json:"bottleSize"`
	DateAdded           string          `json:"dateAdded,omitempty"`
	Price               json.RawMessage `json:"price,omitempty"`
	Currency            string          `json:"currency,omitempty"`
	PurchaseDate        string          `json:"purchaseDate,omitempty"`
	PurchaseLocation    string          `json:"purchaseLocation,omitempty"`
	Barcode             string          `json:"barcode,omitempty"`
	Location            string          `json:"location,omitempty"`
	Notes               string          `json:"notes,omitempty"`
	DrinkFrom           int             `json:"drinkFrom,omitempty"`
	DrinkTo             int             `json:"drinkTo,omitempty"`
	Rating              json.RawMessage `json:"rating,omitempty"`
	RatingScale         string          `json:"ratingScale,omitempty"`
	RackName            string          `json:"rackName,omitempty"`
	RackPosition        int             `json:"rackPosition,omitempty"`
	Row                 int             `json:"row,omitempty"`
	Col                 int             `json:"col,omitempty"`
	AddToHistory        bool            `json:"addToHistory,omitempty"`
	ConsumedReason      string          `json:"consumedReason,omitempty"`
	ConsumedAt          string          `json:"consumedAt,omitempty"`
	ConsumedNote        string          `json:"consumedNote,omitempty"`
	ConsumedRating      json.RawMessage `json:"consumedRating,omitempty"`
	ConsumedRatingScale string          `json:"consumedRatingScale,omitempty"`
}

// formatType writes Cellarion's type and colour; ok is false for what it
// has no type for.
func formatType(c cellar.Colour, s cellar.Style) (typ, colour, category string, ok bool) {
	names := map[cellar.Colour]string{cellar.ColourRed: "red", cellar.ColourWhite: "white", cellar.ColourRose: "rosé"}
	switch s {
	case cellar.StyleSparkling, cellar.StyleDessert, cellar.StyleFortified:
		return string(s), names[c], "wine", c != cellar.ColourOrange
	case cellar.StyleSake, cellar.StyleSpirit, cellar.StyleOther:
		return "", "", "other", true
	}
	return names[c], "", "wine", c != cellar.ColourOrange
}

// scaled writes a rating out of 5, 20 or 100; ok is false for other scales.
func scaled(r cellar.Rating) (score json.RawMessage, scale string, ok bool) {
	if r.Score <= 0 {
		return nil, "", false
	}
	switch r.Max {
	case 5, 20, 100:
		return json.RawMessage(strconv.FormatFloat(r.Score, 'f', -1, 64)), strconv.Itoa(int(r.Max)), true
	}
	return nil, "", false
}

// Encode implements [codec.Codec]. It writes "cellarion-import.json".
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	items := []json.RawMessage{}
	for _, b := range c.Bottles() {
		w := c.Wine(b.WineID)
		o := out{WineName: w.Name, Vintage: w.Vintage.String(), BottleSize: strconv.Itoa(b.SizeML) + "ml", Notes: b.Notes}
		if p := c.Producer(w.ProducerID); p != nil {
			o.Producer = p.Name
		}
		org := w.Origin
		o.Country, o.Region, o.Appellation = org.Country, org.Region, firstNonEmpty(org.Appellation, org.Subregion)
		var ok bool
		if o.Type, o.Colour, o.Category, ok = formatType(w.Colour, w.Style); !ok {
			lost.Add("orange wines (Cellarion has no orange)", w.ID)
		}
		for _, v := range w.Varietals {
			o.Grapes = append(o.Grapes, v.Grape)
		}
		if d := w.DrinkWindow; d != nil {
			o.DrinkFrom, o.DrinkTo = d.From, d.Until
		}
		for _, r := range w.Ratings {
			if r.Source == "me" && o.Rating == nil {
				if o.Rating, o.RatingScale, ok = scaled(r); ok {
					continue
				}
			}
			lost.Add("ratings other than your own out of 5, 20 or 100", w.ID)
		}
		o.DateAdded = vocab.ISODate(b.AddedOn)
		o.Barcode = b.ExternalIDs["barcode"]
		if p := b.Purchase; p != nil {
			if p.Price != nil {
				o.Price, o.Currency = json.RawMessage(p.Price.Amount()), p.Price.Currency
			}
			o.PurchaseDate, o.PurchaseLocation = vocab.ISODate(p.Date), p.Source
			if p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
				lost.Add("purchase addresses, order numbers, notes and delivery dates", b.ID)
			}
		}
		where := strings.Join(b.Location.Path, " / ")
		pos, _ := strconv.Atoi(b.Extras[Name+":rackPosition"])
		switch g := b.Location.Grid; {
		case g != nil && where != "":
			o.RackName, o.Row, o.Col = where, g.Row, g.Column
			if g.Depth > 0 {
				lost.Add("rack depths", b.ID)
			}
		case pos > 0 && where != "":
			o.RackName, o.RackPosition = where, pos
		default:
			o.Location = where
			if g != nil {
				lost.Add("rack positions without a rack", b.ID)
			}
		}
		if r := b.Removal; r != nil {
			o.AddToHistory = true
			o.ConsumedReason = map[cellar.RemovalReason]string{cellar.RemovalDrunk: "drank", cellar.RemovalGifted: "gifted",
				cellar.RemovalSold: "sold"}[r.Reason]
			if o.ConsumedReason == "" {
				o.ConsumedReason = "other"
			}
			o.ConsumedAt, o.ConsumedNote = vocab.ISODate(r.Date), r.Note
			if r.Recipient != "" || r.Revenue != nil {
				lost.Add("recipients and sale prices", b.ID)
			}
		}
		for _, t := range b.Tastings {
			// The rating given on drinking: a rating with no note, on the
			// day the bottle left, as Decode reads consumedRating.
			if r := b.Removal; r != nil && o.ConsumedRating == nil && t.Rating != nil && t.Note == "" &&
				(t.Date == nil || (r.Date != nil && *t.Date == *r.Date)) {
				if o.ConsumedRating, o.ConsumedRatingScale, ok = scaled(*t.Rating); ok {
					continue
				}
			}
			lost.Add("tastings and reviews", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}
		item, err := withExtras(o, b.Extras)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, item)
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			lost.Add("wines with no bottles", w.ID)
		}
		org := w.Origin
		if org.Appellation != "" && org.Subregion != "" {
			lost.Add("subregions (Cellarion has one of appellation and subregion)", w.ID)
		}
		if org.Vineyard != "" || org.Designation != "" || org.Classification != "" {
			lost.Add("vineyards, designations and classifications", w.ID)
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
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "cellarion-import.json", Data: append(data, '\n')}}, rep, nil
}

// kept are the fields Decode keeps as extras that Encode doesn't write back:
// rackPosition and a type it didn't know are written in their own way, and
// the maturity window is the sommelier's, not the user's.
var kept = map[string]bool{"rackPosition": true, "type": true, "maturity": true}

// withExtras writes o, then the fields Decode kept from a Cellarion file,
// which Cellarion's importer reads as it reads its own export: JSON values
// as they were, the rest as text.
func withExtras(o out, extras map[string]string) (json.RawMessage, error) {
	data, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var keys []string
	for k := range extras {
		if f, ok := strings.CutPrefix(k, Name+":"); ok && !kept[f] && !strings.Contains(string(data), `"`+f+`":`) {
			keys = append(keys, f)
		}
	}
	if len(keys) == 0 {
		return data, nil
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.Write(data[:len(data)-1])
	for _, k := range keys {
		v := extras[Name+":"+k]
		val := json.RawMessage(v)
		if t := strings.TrimSpace(v); (t == "" || (t[0] != '[' && t[0] != '{')) || !json.Valid(val) {
			if val, err = json.Marshal(v); err != nil {
				return nil, err
			}
		}
		key, _ := json.Marshal(k)
		buf.WriteByte(',')
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
