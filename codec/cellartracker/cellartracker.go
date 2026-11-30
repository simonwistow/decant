// Package cellartracker reads CellarTracker exports and writes
// CellarTracker's bulk-import spreadsheet.
//
// Decode understands:
//
//   - bottle-level exports, one row per bottle including consumed ones
//     (the browser export of a bottle view, or WebQuery Table=Bottles):
//     the best source, with locations, purchases and consumption
//   - list exports, one row per wine with a quantity (the browser My Cellar
//     view, or WebQuery Table=List): wine details, scores and valuations
//   - the bulk-import layout that Encode writes
//
// Given a bottle-level and a list export together, the bottles come from
// the former and the list adds wine details. CellarTracker's browser
// exports are Windows-1252, WebQuery ones UTF-8 with HTML entities; both
// are handled.
//
// Encode writes the bulk-import layout as CSV. CellarTracker's staff match
// each wine by hand from the UserWine columns, so those carry producer,
// name, appellation, region, country, type, grapes and, where known, the
// CellarTracker wine ID.
//
// The format details are documented in docs/research/apps.md.
package cellartracker

import (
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
const Name = "cellartracker"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindBottles = "bottles" // one row per bottle
	KindList    = "list"    // one row per wine, with quantity
	KindImport  = "import"  // the bulk-import template (what Encode writes)
)

// ntSentinel and unknownSentinel are CellarTracker's special vintages.
const (
	nvSentinel      = "1001"
	unknownSentinel = "9999"
)

// critics are the professional-score columns in CellarTracker exports, with
// the scale each uses when it isn't 100.
var critics = map[string]float64{
	"WA": 100, "WS": 100, "IWC": 100, "BH": 100, "AG": 100, "WE": 100, "JR": 20, "RH": 100, "JG": 100,
	"GV": 100, "JK": 100, "LD": 100, "CW": 100, "WFW": 100, "PR": 100, "SJ": 100, "WD": 100, "RR": 100,
	"JH": 100, "MFW": 100, "WWR": 100, "IWR": 100, "CHG": 100, "TT": 100, "TWF": 100, "DR": 100, "FP": 100,
	"JM": 100, "PG": 100, "WAL": 100, "BR": 100, "LF": 100, "GA": 100,
}

func init() { codec.Register(Codec{}) }

// Codec is the CellarTracker codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(header []string) (string, codec.Confidence) {
	has := func(cols ...string) bool { return tabular.HasAll(header, cols...) }
	switch {
	case has("BottleState", "UserWine1"):
		return KindImport, codec.Certain
	case has("BottleState", "iWine", "BottleSize"):
		return KindBottles, codec.Certain
	case has("iWine", "Quantity", "Wine", "Vintage"):
		return KindList, codec.Certain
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
		return nil, nil, fmt.Errorf("cellartracker: no files")
	}
	type input struct {
		t    *tabular.Table
		kind string
	}
	var inputs []input
	haveBottles := false
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("cellartracker: %w", err)
		}
		k, _ := kind(t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("cellartracker: %s: not a CellarTracker export", f.Name)
		}
		if k != KindList {
			haveBottles = true
		}
		inputs = append(inputs, input{t, k})
	}
	sort.SliceStable(inputs, func(i, j int) bool { return inputs[i].kind != KindList && inputs[j].kind == KindList })

	d := &decoder{b: build.New(), rep: &codec.Report{}}
	for _, in := range inputs {
		var err error
		switch {
		case in.kind == KindImport:
			err = d.importRows(in.t)
		case in.kind == KindList && haveBottles:
			err = d.list(in.t, false)
		case in.kind == KindList:
			err = d.list(in.t, true)
		default:
			err = d.bottles(in.t)
		}
		if err == nil {
			err = in.t.Err()
		}
		if err != nil {
			return nil, nil, fmt.Errorf("cellartracker: %w", err)
		}
	}
	return d.b.Cellar(), d.rep, nil
}

type decoder struct {
	b   *build.Builder
	rep *codec.Report
}

func warner(r *tabular.Row, rep *codec.Report, field string) func(string, ...any) {
	return func(format string, args ...any) { r.Warnf(rep, field, format, args...) }
}

func parseVintage(r *tabular.Row, rep *codec.Report, s string) cellar.Vintage {
	switch s {
	case nvSentinel:
		return cellar.NonVintage
	case unknownSentinel, "":
		return cellar.UnknownVintage
	}
	v, err := cellar.ParseVintage(s)
	if err != nil {
		r.Warnf(rep, "Vintage", "%v; treated as unknown", err)
	}
	return v
}

// parseType reads "White - Sparkling" from Type, falling back to the
// separate Color and Category columns.
func parseType(typ, color, category string) (cellar.Colour, cellar.Style) {
	colourPart, stylePart, _ := strings.Cut(typ, " - ")
	if colourPart == "" {
		colourPart = color
	}
	if stylePart == "" {
		stylePart = category
	}
	var c cellar.Colour
	switch strings.ToLower(strings.TrimSpace(colourPart)) {
	case "red":
		c = cellar.ColourRed
	case "white":
		c = cellar.ColourWhite
	case "rosé", "rose":
		c = cellar.ColourRose
	case "orange", "amber":
		c = cellar.ColourOrange
	}
	var s cellar.Style
	switch k := strings.ToLower(stylePart); {
	case strings.Contains(k, "sparkling"):
		s = cellar.StyleSparkling
	case strings.Contains(k, "fortified"):
		s = cellar.StyleFortified
	case strings.Contains(k, "sweet"), strings.Contains(k, "dessert"):
		s = cellar.StyleDessert
	case strings.Contains(k, "spirit"):
		s = cellar.StyleSpirit
	case strings.Contains(k, "sake"):
		s = cellar.StyleSake
	case k == "dry", k == "" && c != "":
		s = cellar.StyleStill
	}
	return c, s
}

func formatType(c cellar.Colour, s cellar.Style) string {
	colour := map[cellar.Colour]string{cellar.ColourRed: "Red", cellar.ColourWhite: "White", cellar.ColourRose: "Rosé", cellar.ColourOrange: "Orange"}[c]
	style := map[cellar.Style]string{cellar.StyleSparkling: "Sparkling", cellar.StyleFortified: "Fortified", cellar.StyleDessert: "Sweet/Dessert"}[s]
	switch {
	case colour != "" && style != "":
		return colour + " - " + style
	case colour != "":
		return colour
	}
	return style
}

func consumeYear(s string) int {
	if s == unknownSentinel {
		return 0
	}
	return vocab.Year(s)
}

func parseScore(source, s string) (cellar.Rating, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return cellar.Rating{}, false
	}
	max := critics[source]
	if max == 0 {
		max = 100
	}
	r := cellar.Rating{Source: source, Max: max}
	// Ranges such as "92-94" (barrel scores) keep their text as the label.
	if f, err := strconv.ParseFloat(strings.TrimSuffix(s, "+"), 64); err == nil {
		r.Score = f
	} else {
		r.Label = s
	}
	return r, true
}

// wine reads the wine columns shared by the bottle and list exports.
func (d *decoder) wine(r *tabular.Row) (string, error) {
	producerName := r.GetHTML("Producer")
	full := r.GetHTML("Wine")
	v := parseVintage(r, d.rep, r.Get("Vintage"))
	pid, err := d.b.Producer(cellar.Producer{Name: producerName, SortName: r.GetHTML("SortProducer")})
	if err != nil {
		return "", err
	}
	country := vocab.Country(vocab.Clean(r.GetHTML("Country")))
	region := vocab.Clean(r.GetHTML("Region"))
	if region == r.GetHTML("Country") || vocab.Country(region) == country {
		region = "" // CellarTracker repeats the country when there's no region
	}
	colour, style := parseType(r.Get("Type"), r.Get("Color"), r.Get("Category"))
	w := cellar.Wine{
		ProducerID: pid,
		Name:       vocab.StripProducer(full, producerName),
		Vintage:    v,
		Colour:     colour,
		Style:      style,
		Origin: cellar.Origin{
			Country:     country,
			Region:      region,
			Subregion:   vocab.Clean(r.GetHTML("SubRegion")),
			Appellation: vocab.Clean(r.GetHTML("Appellation")),
			Vineyard:    vocab.Clean(r.GetHTML("Vineyard")),
			Designation: vocab.Clean(r.GetHTML("Designation")),
		},
		DrinkWindow: vocab.Window(consumeYear(r.Get("BeginConsume")), consumeYear(r.Get("EndConsume"))),
	}
	if w.Name == "" {
		w.Name = full
	}
	if g := vocab.Clean(r.GetHTML("Varietal")); g != "" {
		w.Varietals = []cellar.Varietal{{Grape: g}}
	}
	cur := r.Get("Currency")
	for _, col := range []string{"Valuation", "Value"} {
		if m := vocab.Money(r.Get(col), cur, warner(r, d.rep, col)); m != nil && w.MarketValue == nil {
			w.MarketValue = m
		}
	}
	for src := range critics {
		if rt, ok := parseScore(src, r.Get(src)); ok {
			w.Ratings = append(w.Ratings, rt)
		}
		r.Skip(src + "Web")
	}
	for _, col := range []string{"CT", "CScore"} {
		if rt, ok := parseScore("CT", r.Get(col)); ok {
			w.Ratings = append(w.Ratings, rt)
		}
	}
	for _, col := range []string{"MY", "PScore"} {
		if rt, ok := parseScore("me", r.Get(col)); ok {
			w.Ratings = append(w.Ratings, rt)
		}
	}
	sort.Slice(w.Ratings, func(i, j int) bool { return w.Ratings[i].Source < w.Ratings[j].Source })
	r.Skip("Locale", "SortWine", "CNotes", "PNotes", "TotalQuantity")

	key := "ct:" + r.Get("iWine")
	if r.Get("iWine") == "" {
		key = d.b.WineKey(producerName, full, v)
	} else {
		w.ExternalIDs = map[string]string{"cellartracker": r.Get("iWine")}
	}
	return d.b.Wine(key, w, nil)
}

func (d *decoder) bottles(t *tabular.Table) error {
	for r := range t.Rows() {
		wid, err := d.wine(r)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		b, n := d.bottle(r, wid)
		b.Extras = tabular.Extras(b.Extras, Name, r.Unused())
		if _, err := d.b.Bottles(b, n); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
	}
	return nil
}

// bottle reads the bottle columns shared by bottle-level exports and the
// bulk-import layout. It returns the bottle and how many copies to add.
func (d *decoder) bottle(r *tabular.Row, wid string) (cellar.Bottle, int) {
	warn := func(col string) func(string, ...any) { return warner(r, d.rep, col) }
	b := cellar.Bottle{WineID: wid, SizeML: cellar.Standard}
	if s := r.Get("BottleSize"); s != "" {
		if ml, err := cellar.ParseSize(s); err == nil {
			b.SizeML = ml
		} else {
			r.Warnf(d.rep, "BottleSize", "%v; assumed 750ml", err)
		}
	}
	for _, col := range []string{"Location", "Bin"} {
		if v := vocab.Clean(r.GetHTML(col)); v != "" {
			b.Location.Path = append(b.Location.Path, v)
		}
	}
	p := cellar.Purchase{
		Date:         vocab.DatePtr(r.Get("PurchaseDate"), warn("PurchaseDate")),
		DeliveryDate: vocab.DatePtr(r.Get("DeliveryDate"), warn("DeliveryDate")),
		Price:        vocab.Money(r.Get("BottleCost"), r.Get("BottleCostCurrency"), warn("BottleCost")),
		Source:       vocab.Clean(r.GetHTML("Store")),
		Note:         r.GetHTML("PurchaseNote"),
	}
	if p != (cellar.Purchase{}) {
		b.Purchase = &p
	}
	b.Notes = r.GetHTML("BottleNote")
	if bc := r.Get("Barcode"); bc != "" {
		b.ExternalIDs = map[string]string{"cellartracker-barcode": bc}
	}
	switch state := r.Get("BottleState"); state {
	case "0":
		rem := &cellar.Removal{
			Date:    vocab.DatePtr(r.Get("ConsumptionDate"), warn("ConsumptionDate")),
			Note:    r.GetHTML("ConsumptionNote"),
			Revenue: vocab.Money(r.Get("ConsumptionRevenue"), r.Get("ConsumptionRevenueCurrency"), warn("ConsumptionRevenue")),
		}
		raw := r.Get("ConsumptionType")
		rem.Reason = parseReason(raw, r.Get("ShortType"))
		if raw != "" {
			// CellarTracker's types are finer than decant's; keep the original
			// so that a round trip writes it back unchanged.
			b.Extras = map[string]string{"cellartracker:ConsumptionType": raw}
		}
		b.Removal = rem
	case "-1":
		b.Tags = append(b.Tags, "pending")
		r.Warnf(d.rep, "BottleState", "pending (undelivered) bottle kept in the cellar, tagged \"pending\"")
	case "1", "":
	default:
		r.Warnf(d.rep, "BottleState", "unknown state %q; treated as in the cellar", state)
	}
	if note := r.GetHTML("TastingNotes"); note != "" || r.Get("Rating") != "" {
		t := cellar.Tasting{Note: note}
		if rt, ok := parseScore("me", r.Get("Rating")); ok {
			t.Rating = &rt
		}
		if b.Removal != nil {
			t.Date = b.Removal.Date
		}
		b.Tastings = []cellar.Tasting{t}
	}
	n := 1
	if q := r.Get("Quantity"); q != "" {
		var err error
		if n, err = strconv.Atoi(q); err != nil || n < 1 {
			r.Warnf(d.rep, "Quantity", "invalid quantity %q; using 1", q)
			n = 1
		}
	}
	r.Skip("ShortType")
	return b, n
}

// list reads a one-row-per-wine export. With expand, each row's Quantity
// becomes bottles; otherwise only wine details are taken.
func (d *decoder) list(t *tabular.Table, expand bool) error {
	for r := range t.Rows() {
		wid, err := d.wine(r)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		if !expand {
			continue
		}
		n, err := strconv.Atoi(r.Get("Quantity"))
		if err != nil || n < 0 {
			r.Warnf(d.rep, "Quantity", "invalid quantity; row skipped")
			continue
		}
		pending, _ := strconv.Atoi(r.Get("Pending"))
		b := cellar.Bottle{WineID: wid, SizeML: cellar.Standard}
		if s := r.Get("Size"); s != "" {
			if ml, err := cellar.ParseSize(s); err == nil {
				b.SizeML = ml
			}
		}
		for _, col := range []string{"Location", "Bin"} {
			if v := vocab.Clean(r.GetHTML(col)); v != "" {
				b.Location.Path = append(b.Location.Path, v)
			}
		}
		if m := vocab.Money(r.Get("Price"), r.Get("Currency"), warner(r, d.rep, "Price")); m != nil {
			b.Purchase = &cellar.Purchase{Price: m}
		}
		b.Extras = tabular.Extras(nil, Name, r.Unused())
		if _, err := d.b.Bottles(b, n); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		if pending > 0 {
			b.Tags = []string{"pending"}
			if _, err := d.b.Bottles(b, pending); err != nil {
				return err
			}
			r.Warnf(d.rep, "Pending", "%d pending bottles kept in the cellar, tagged \"pending\"", pending)
		}
	}
	return nil
}

// importRows reads the bulk-import layout, with UserWine columns in the
// order Encode writes them.
func (d *decoder) importRows(t *tabular.Table) error {
	for r := range t.Rows() {
		producerName := r.Get("UserWine1")
		name := r.Get("UserWine2")
		v := parseVintage(r, d.rep, r.Get("Vintage"))
		pid, err := d.b.Producer(cellar.Producer{Name: producerName})
		if err != nil {
			return err
		}
		colour, style := parseType(r.Get("UserWine6"), "", "")
		w := cellar.Wine{
			ProducerID: pid, Name: name, Vintage: v, Colour: colour, Style: style,
			Origin: cellar.Origin{
				Appellation: r.Get("UserWine3"), Region: r.Get("UserWine4"), Country: r.Get("UserWine5"),
			},
			Varietals:   vocab.Varietals(r.Get("UserWine7")),
			DrinkWindow: vocab.Window(consumeYear(r.Get("BeginConsume")), consumeYear(r.Get("EndConsume"))),
			MarketValue: vocab.Money(r.Get("Valuation"), "", warner(r, d.rep, "Valuation")),
			Notes:       r.Get("PrivateNote"),
		}
		if w.Name == "" {
			w.Name = producerName
		}
		key := d.b.WineKey(producerName, name, v)
		if id, ok := strings.CutPrefix(r.Get("UserWine8"), "CT iWine "); ok {
			w.ExternalIDs = map[string]string{"cellartracker": id}
			key = "ct:" + id
		}
		for _, src := range []string{"WA", "WS", "WE"} {
			if rt, ok := parseScore(src, r.Get(src)); ok {
				rt.Note = r.Get(src + "Text")
				w.Ratings = append(w.Ratings, rt)
			}
			r.Skip(src+"Begin", src+"End")
		}
		wid, err := d.b.Wine(key, w, nil)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		b, n := d.bottle(r, wid)
		r.Skip("Defective")
		b.Extras = tabular.Extras(b.Extras, Name, r.Unused())
		if _, err := d.b.Bottles(b, n); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
	}
	return nil
}

func parseReason(typ, short string) cellar.RemovalReason {
	k := strings.ToLower(typ + " " + short)
	switch {
	case strings.TrimSpace(k) == "":
		return ""
	case strings.Contains(k, "drank"), strings.Contains(k, "drunk"), strings.Contains(k, "drink"):
		return cellar.RemovalDrunk
	case strings.Contains(k, "gave"), strings.Contains(k, "gift"):
		return cellar.RemovalGifted
	case strings.Contains(k, "sold"):
		return cellar.RemovalSold
	case strings.Contains(k, "spoil"), strings.Contains(k, "defect"), strings.Contains(k, "cork"):
		return cellar.RemovalSpoiled
	case strings.Contains(k, "missing"), strings.Contains(k, "lost"), strings.Contains(k, "broke"):
		return cellar.RemovalLost
	}
	return cellar.RemovalOther
}

// consumptionTypes are written for each removal reason. Only "Drank from my
// cellar" has been seen in a real export; the others follow
// CellarTracker's wording as best known and are for staff to read.
var consumptionTypes = map[cellar.RemovalReason]string{
	cellar.RemovalDrunk:   "Drank from my cellar",
	cellar.RemovalGifted:  "Gave away",
	cellar.RemovalSold:    "Sold",
	cellar.RemovalSpoiled: "Spoiled",
	cellar.RemovalLost:    "Missing",
	cellar.RemovalOther:   "Other",
	"":                    "Other",
}

// ImportHeader is the header of CellarTracker's bulktemplate.xlsx.
var ImportHeader = []string{
	"BottleState", "Vintage", "UserWine1", "UserWine2", "UserWine3", "UserWine4", "UserWine5", "UserWine6",
	"UserWine7", "UserWine8", "Quantity", "BottleSize", "Location", "Bin", "Valuation", "BeginConsume",
	"EndConsume", "Store", "PurchaseDate", "DeliveryDate", "BottleCost", "BottleCostCurrency", "BottleNote",
	"PurchaseNote", "PrivateNote", "ConsumptionDate", "ConsumptionType", "ConsumptionNote",
	"ConsumptionRevenue", "ConsumptionRevenueCurrency", "TastingNotes", "Rating", "Defective",
	"WA", "WAText", "WABegin", "WAEnd", "WS", "WSText", "WSBegin", "WSEnd", "WE", "WEText", "WEBegin", "WEEnd",
}

// Encode implements [codec.Codec]. It writes "cellartracker-import.csv" in
// the bulk-import layout, merging bottles that give identical rows.
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	type group struct {
		rec []string
		n   int
	}
	var order []string
	groups := map[string]*group{}
	col := map[string]int{}
	for i, h := range ImportHeader {
		col[h] = i
	}

	for _, b := range c.Bottles() {
		w := c.Wine(b.WineID)
		rec := make([]string, len(ImportHeader))
		set := func(name, v string) { rec[col[name]] = v }

		set("BottleState", "1")
		switch {
		case w.Vintage == cellar.NonVintage:
			set("Vintage", nvSentinel)
		case w.Vintage == cellar.UnknownVintage:
			lost.Add("vintages (unknown; CellarTracker requires one)", w.ID)
		default:
			set("Vintage", w.Vintage.String())
		}
		if p := c.Producer(w.ProducerID); p != nil {
			set("UserWine1", p.Name)
		}
		set("UserWine2", w.Name)
		set("UserWine3", firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion))
		set("UserWine4", w.Origin.Region)
		set("UserWine5", w.Origin.Country)
		set("UserWine6", formatType(w.Colour, w.Style))
		set("UserWine7", vocab.Grapes(w.Varietals))
		if id := w.ExternalIDs["cellartracker"]; id != "" {
			set("UserWine8", "CT iWine "+id)
		}
		set("BottleSize", vocab.FormatSize(b.SizeML))
		if len(b.Location.Path) > 0 {
			set("Location", b.Location.Path[0])
			set("Bin", strings.Join(b.Location.Path[1:], " / "))
		}
		if g := b.Location.Grid; g != nil {
			pos := fmt.Sprintf("R%d C%d", g.Row, g.Column)
			if g.Depth != 0 {
				pos += fmt.Sprintf(" D%d", g.Depth)
			}
			set("Bin", strings.TrimSpace(rec[col["Bin"]]+" "+pos))
		}
		set("Valuation", vocab.Amount(w.MarketValue))
		if w.DrinkWindow != nil {
			set("BeginConsume", vocab.IntString(w.DrinkWindow.From))
			set("EndConsume", vocab.IntString(w.DrinkWindow.Until))
		}
		if p := b.Purchase; p != nil {
			set("Store", p.Source)
			set("PurchaseDate", vocab.USDate(p.Date))
			set("DeliveryDate", vocab.USDate(p.DeliveryDate))
			set("BottleCost", vocab.Amount(p.Price))
			set("BottleCostCurrency", vocab.Currency(p.Price))
			set("PurchaseNote", p.Note)
			if p.Address != "" || p.OrderNumber != "" {
				lost.Add("purchase addresses and order numbers", b.ID)
			}
		}
		set("BottleNote", b.Notes)
		set("PrivateNote", w.Notes)
		if r := b.Removal; r != nil {
			set("BottleState", "0")
			set("ConsumptionDate", vocab.USDate(r.Date))
			typ := consumptionTypes[r.Reason]
			if raw := b.Extras["cellartracker:ConsumptionType"]; raw != "" && parseReason(raw, "") == r.Reason {
				typ = raw
			}
			set("ConsumptionType", typ)
			set("ConsumptionNote", strings.TrimSpace(strings.Join(nonEmpty(r.Note, recipient(r.Recipient)), "\n")))
			set("ConsumptionRevenue", vocab.Amount(r.Revenue))
			set("ConsumptionRevenueCurrency", vocab.Currency(r.Revenue))
			if r.Reason == cellar.RemovalSpoiled {
				set("Defective", "1")
			}
		}
		if len(b.Tastings) > 0 {
			t := b.Tastings[len(b.Tastings)-1]
			set("TastingNotes", t.Note)
			if t.Rating != nil {
				if score, ok := hundred(*t.Rating); ok {
					set("Rating", score)
				} else {
					lost.Add("ratings without a numeric score", b.ID)
				}
			}
			if len(b.Tastings) > 1 {
				lost.Add("all but the latest tasting note", b.ID)
			}
		}
		for _, rt := range w.Ratings {
			switch rt.Source {
			case "WA", "WS", "WE":
				set(rt.Source, vocab.FloatString(rt.Score))
				set(rt.Source+"Text", rt.Note)
			}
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
		for _, rt := range w.Ratings {
			if rt.Source != "WA" && rt.Source != "WS" && rt.Source != "WE" {
				lost.Add("ratings other than WA, WS and WE", w.ID)
				break
			}
		}
		if w.PeakWindow != nil {
			lost.Add("peak windows", w.ID)
		}
	}

	wr := tabular.NewWriter(ImportHeader, true)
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
	return []codec.File{{Name: "cellartracker-import.csv", Data: data}}, rep, nil
}

// hundred converts a numeric rating to CellarTracker's 100-point scale.
func hundred(r cellar.Rating) (string, bool) {
	if r.Score == 0 {
		return "", false
	}
	max := r.Max
	if max == 0 {
		max = 100
	}
	return strconv.Itoa(int(math.Round(r.Score / max * 100))), true
}

func recipient(s string) string {
	if s == "" {
		return ""
	}
	return "To: " + s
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
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
