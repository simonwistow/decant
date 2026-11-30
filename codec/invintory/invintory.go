// Package invintory reads InVintory's CSV exports and writes InVintory's
// spreadsheet import format.
//
// InVintory exports a collection in two groupings, each for current and past
// (removed) bottles:
//
//   - by bottle: one row per bottle, with purchase details, location and
//     InVintory's bottle code; past bottles add removal date, reason, note,
//     rating and review
//   - by label: one row per wine, cellar and size, with a quantity
//
// Give Decode every file you have. By-bottle files are the main source.
// A by-label file adds only the subregion when a by-bottle file of the same
// kind (current or past) is present; on its own it is expanded into bottles.
// Current and past by-label files have identical headers, so a by-label file
// counts as past when its name contains "past".
//
// Encode writes InVintory's import template, which InVintory's staff match
// by hand. It can't carry ratings, tasting notes, drinking windows or
// regions; the Report lists what was left out.
//
// The format details are documented in docs/research/invintory.md.
package invintory

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/build"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/codec/internal/vocab"
)

// Name is the codec's registered name.
const Name = "invintory"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindBottles     = "bottles"      // current, grouped by bottle
	KindPastBottles = "past-bottles" // removed, grouped by bottle
	KindLabels      = "labels"       // current, grouped by label
	KindPastLabels  = "past-labels"  // removed, grouped by label
	KindImport      = "import"       // InVintory's import template (what Encode writes)
)

// Now returns the current time. Encode uses it to date removed bottles that
// have no removal date, since InVintory needs one. Tests replace it.
var Now = time.Now

func init() { codec.Register(Codec{}) }

// Codec is the InVintory codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(name string, header []string) (string, codec.Confidence) {
	has := func(cols ...string) bool { return tabular.HasAll(header, cols...) }
	switch {
	case has("Bottle Code", "Cellar or Fridge Name", "Removal Date"):
		return KindPastBottles, codec.Certain
	case has("Bottle Code", "Cellar or Fridge Name"):
		return KindBottles, codec.Certain
	case has("Cellar or Fridge Name", "Wine Name", "Quantity", "Average Market Price (USD)"):
		if strings.Contains(strings.ToLower(name), "past") {
			return KindPastLabels, codec.Certain
		}
		return KindLabels, codec.Certain
	case has("Vintage", "Producer", "Wine name", "Cellar or fridge name", "Removal date") && !has("Bottle Code"):
		return KindImport, codec.Maybe
	}
	return "", codec.No
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if k, conf := kind(f.Name, tabular.Peek(f)); conf > codec.No {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: k, Confidence: conf})
		}
	}
	return out
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("invintory: no files")
	}
	rep := &codec.Report{}
	type input struct {
		t    *tabular.Table
		kind string
	}
	var inputs []input
	haveBottles := map[bool]bool{} // past? -> a by-bottle file is present
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("invintory: %w", err)
		}
		k, _ := kind(f.Name, t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("invintory: %s: not an InVintory export", f.Name)
		}
		inputs = append(inputs, input{t, k})
		switch k {
		case KindBottles, KindImport:
			haveBottles[false] = true
		case KindPastBottles:
			haveBottles[true] = true
		}
	}
	// Bottle-level files first, so that label files can enrich their wines.
	sort.SliceStable(inputs, func(i, j int) bool {
		return !isLabels(inputs[i].kind) && isLabels(inputs[j].kind)
	})

	d := &decoder{b: build.New(), rep: rep}
	for _, in := range inputs {
		past := in.kind == KindPastBottles || in.kind == KindPastLabels
		var err error
		switch {
		case isLabels(in.kind) && haveBottles[past]:
			d.enrich(in.t)
		case isLabels(in.kind):
			err = d.labels(in.t, past)
		default:
			err = d.bottles(in.t, in.kind)
		}
		if err == nil {
			err = in.t.Err()
		}
		if err != nil {
			return nil, nil, fmt.Errorf("invintory: %w", err)
		}
	}
	return d.b.Cellar(), rep, nil
}

func isLabels(k string) bool { return k == KindLabels || k == KindPastLabels }

type decoder struct {
	b   *build.Builder
	rep *codec.Report
}

func warner(r *tabular.Row, rep *codec.Report, field string) func(string, ...any) {
	return func(format string, args ...any) { r.Warnf(rep, field, format, args...) }
}

// wine reads the wine and producer columns common to every InVintory file
// and returns the wine's ID.
func (d *decoder) wine(r *tabular.Row, sizeML int, labelFile bool) (string, error) {
	producerName := r.Get("Producer")
	fullName := r.Get("Wine Name")
	vintage := r.Get("Vintage")
	v := cellar.NonVintage // InVintory writes NV as "" (by bottle) or "N.V." (by label)
	if vintage != "" {
		var err error
		if v, err = cellar.ParseVintage(vintage); err != nil {
			r.Warnf(d.rep, "Vintage", "%v; treated as unknown", err)
			v = cellar.UnknownVintage
		}
	}
	pid, err := d.b.Producer(cellar.Producer{Name: producerName})
	if err != nil {
		return "", err
	}
	colour, style := parseType(r.Get("Wine Type"))
	w := cellar.Wine{
		ProducerID: pid,
		Name:       vocab.StripProducer(fullName, producerName),
		Vintage:    v,
		Colour:     colour,
		Style:      style,
		Varietals:  vocab.Varietals(r.Get("Grapes")),
		Origin: cellar.Origin{
			Country:     vocab.Country(r.Get("Country")),
			Region:      r.Get("Region"),
			Appellation: r.Get("Subregion"), // InVintory's "Subregion" holds appellations: Russian River Valley
		},
		ABV: vocab.Percent(r.Get("ABV")),
	}
	if w.Name == "" {
		w.Name = fullName
	}
	if labelFile {
		if from, until, ok := strings.Cut(r.Get("Drink Window"), "-"); ok {
			w.DrinkWindow = vocab.Window(vocab.Year(from), vocab.Year(until))
		}
	} else {
		w.DrinkWindow = vocab.Window(vocab.Year(r.Get("Drink Window Start")), vocab.Year(r.Get("Drink Window End")))
	}
	priceCol := "Market Price (USD)"
	if labelFile {
		priceCol = "Average Market Price (USD)"
		r.Skip("Total Market Price (USD)", "Total Purchase Price (USD)")
	}
	if m := vocab.Money(r.Get(priceCol), "USD", warner(r, d.rep, priceCol)); m != nil {
		// Market price depends on bottle size; the wine keeps the price of a
		// standard bottle, and other sizes keep theirs as an extra.
		if sizeML == cellar.Standard {
			w.MarketValue = m
		}
	}
	return d.b.Wine(d.b.WineKey(producerName, fullName, v), w, nil)
}

func (d *decoder) size(r *tabular.Row) int {
	s := r.Get("Size")
	if s == "" {
		return cellar.Standard
	}
	ml, err := cellar.ParseSize(s)
	if err != nil {
		r.Warnf(d.rep, "Size", "%v; assumed 750ml", err)
		return cellar.Standard
	}
	return ml
}

var gridPattern = regexp.MustCompile(`(?i)^(.*?)\s*row:\s*(\d+)\s+column:\s*(\d+)(?:\s+depth:\s*(\d+))?\s*$`)

func (d *decoder) location(r *tabular.Row) cellar.Location {
	var loc cellar.Location
	add := func(s string) {
		if s != "" {
			loc.Path = append(loc.Path, s)
		}
	}
	add(r.Get("Cellar or Fridge Name"))
	add(r.Get("Section Name"))
	custom := r.Get("Custom Bottle Location")
	if m := gridPattern.FindStringSubmatch(custom); m != nil {
		// The import template writes rack positions as "Row:1 Column:2 Depth:1",
		// after any other location text.
		add(strings.TrimSpace(m[1]))
		loc.Grid = &cellar.Grid{}
		loc.Grid.Row, _ = strconv.Atoi(m[2])
		loc.Grid.Column, _ = strconv.Atoi(m[3])
		loc.Grid.Depth, _ = strconv.Atoi(m[4])
	} else {
		add(custom)
	}
	g := cellar.Grid{}
	for i, col := range []string{"Row", "Column", "Depth"} {
		v := r.Get(col)
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			add(col + " " + v)
			continue
		}
		*[]*int{&g.Row, &g.Column, &g.Depth}[i] = n
	}
	if g != (cellar.Grid{}) {
		loc.Grid = &g
	}
	return loc
}

func (d *decoder) bottles(t *tabular.Table, k string) error {
	for r := range t.Rows() {
		size := d.size(r)
		wid, err := d.wine(r, size, false)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		warn := func(col string) func(string, ...any) { return warner(r, d.rep, col) }
		b := cellar.Bottle{WineID: wid, SizeML: size, Location: d.location(r)}

		purchase := cellar.Purchase{
			Date:    vocab.DatePtr(r.Get("Purchase Date"), warn("Purchase Date")),
			Price:   vocab.Money(r.Get("Purchase Price"), r.Get("Currency"), warn("Purchase Price")),
			Source:  r.Get("Source"),
			Address: r.Get("Source Address"),
		}
		if purchase != (cellar.Purchase{}) {
			b.Purchase = &purchase
		}
		b.Notes = r.Get("Personal Notes")
		b.AddedOn = vocab.DatePtr(r.Get("Added On"), warn("Added On"))
		for _, tag := range strings.Split(r.Get("Tags"), ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				b.Tags = append(b.Tags, tag)
			}
		}
		if code := r.Get("Bottle Code"); code != "" {
			b.ExternalIDs = map[string]string{"invintory": code}
		}
		if bc := r.Get("Barcode"); bc != "" {
			if b.ExternalIDs == nil {
				b.ExternalIDs = map[string]string{}
			}
			b.ExternalIDs["invintory-barcode"] = bc
		}
		if size != cellar.Standard {
			if m := r.Get("Market Price (USD)"); m != "" {
				b.Extras = map[string]string{"invintory:Market Price (USD)": m}
			}
		}

		if k == KindPastBottles || (k == KindImport && r.Get("Removal date") != "") {
			b.Removal = d.removal(r)
			if t := d.tasting(r, b.Removal.Date); t != nil {
				b.Tastings = []cellar.Tasting{*t}
			}
		}

		n := 1
		if q := r.Get("Quantity"); q != "" {
			if n, err = strconv.Atoi(q); err != nil || n < 1 {
				r.Warnf(d.rep, "Quantity", "invalid quantity %q; using 1", q)
				n = 1
			}
		}
		b.Extras = tabular.Extras(b.Extras, Name, r.Unused())
		if _, err := d.b.Bottles(b, n); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
	}
	return nil
}

func (d *decoder) removal(r *tabular.Row) *cellar.Removal {
	rem := &cellar.Removal{
		Date: vocab.DatePtr(r.Get("Removal Date"), warner(r, d.rep, "Removal Date")),
		Note: r.Get("Removal Note"),
	}
	raw := r.Get("Removal Reason")
	rem.Reason = parseReason(raw)
	if rem.Reason == cellar.RemovalOther && raw != "" {
		rem.Note = strings.TrimSpace(raw + ". " + rem.Note)
	}
	return rem
}

func (d *decoder) tasting(r *tabular.Row, date *cellar.Date) *cellar.Tasting {
	label, review, notes := r.Get("Latest Rating"), r.Get("Latest Review"), r.Get("Tasting Notes")
	if label == "" && review == "" && notes == "" {
		return nil
	}
	t := &cellar.Tasting{Date: date, Note: notes}
	if label != "" || review != "" {
		t.Rating = &cellar.Rating{Source: "me", Label: label, Note: review}
	}
	return t
}

// labels expands a by-label file into bottles.
func (d *decoder) labels(t *tabular.Table, past bool) error {
	for r := range t.Rows() {
		size := d.size(r)
		wid, err := d.wine(r, size, true)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		n, err := strconv.Atoi(r.Get("Quantity"))
		if err != nil || n < 1 {
			r.Warnf(d.rep, "Quantity", "invalid quantity; row skipped")
			continue
		}
		b := cellar.Bottle{WineID: wid, SizeML: size}
		if c := r.Get("Cellar or Fridge Name"); c != "" {
			b.Location.Path = []string{c}
		}
		if m := vocab.Money(r.Get("Average Purchase Price (USD)"), "USD", warner(r, d.rep, "Average Purchase Price (USD)")); m != nil {
			b.Purchase = &cellar.Purchase{Price: m}
		}
		if past {
			b.Removal = &cellar.Removal{}
		}
		b.Extras = tabular.Extras(nil, Name, r.Unused())
		if _, err := d.b.Bottles(b, n); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
	}
	return nil
}

// enrich takes the subregion from a by-label file, the one column the
// by-bottle files lack, and adds it to the matching wines.
func (d *decoder) enrich(t *tabular.Table) {
	for r := range t.Rows() {
		v := cellar.NonVintage
		if s := r.Get("Vintage"); s != "" {
			v, _ = cellar.ParseVintage(s)
		}
		id := d.b.LookupWine(d.b.WineKey(r.Get("Producer"), r.Get("Wine Name"), v))
		if id == "" {
			r.Warnf(d.rep, "", "wine %q isn't in the by-bottle export; by-label row ignored", r.Get("Wine Name"))
			continue
		}
		w := d.b.Cellar().Wine(id)
		if w.Origin.Appellation == "" {
			w.Origin.Appellation = r.Get("Subregion")
		}
	}
}

// typeReplacer folds the spellings of wine types the two formats use.
var typeReplacer = strings.NewReplacer("_", " ", "é", "e", "-", " ")

// parseType reads both the export's "rose_sparkling" style and the import
// template's "Rosé Sparkling" style.
func parseType(s string) (cellar.Colour, cellar.Style) {
	k := typeReplacer.Replace(strings.ToLower(strings.TrimSpace(s)))
	k = strings.Join(strings.Fields(k), " ")
	switch k {
	case "red":
		return cellar.ColourRed, cellar.StyleStill
	case "white":
		return cellar.ColourWhite, cellar.StyleStill
	case "rose":
		return cellar.ColourRose, cellar.StyleStill
	case "orange":
		return cellar.ColourOrange, cellar.StyleStill
	case "sparkling", "white sparkling":
		return cellar.ColourWhite, cellar.StyleSparkling
	case "red sparkling":
		return cellar.ColourRed, cellar.StyleSparkling
	case "rose sparkling":
		return cellar.ColourRose, cellar.StyleSparkling
	case "fortified":
		return "", cellar.StyleFortified
	case "dessert":
		return "", cellar.StyleDessert
	case "sake":
		return "", cellar.StyleSake
	case "distillate", "spirit":
		return "", cellar.StyleSpirit
	}
	return "", ""
}

// formatType writes the import template's wine type names.
func formatType(c cellar.Colour, s cellar.Style) string {
	switch s {
	case cellar.StyleSparkling:
		switch c {
		case cellar.ColourRed:
			return "Red Sparkling"
		case cellar.ColourRose:
			return "Rosé Sparkling"
		}
		return "White Sparkling"
	case cellar.StyleFortified:
		return "Fortified"
	case cellar.StyleDessert:
		return "Dessert"
	case cellar.StyleSake:
		return "Sake"
	case cellar.StyleSpirit:
		return "Distillate"
	}
	switch c {
	case cellar.ColourRed:
		return "Red"
	case cellar.ColourWhite:
		return "White"
	case cellar.ColourRose:
		return "Rosé"
	case cellar.ColourOrange:
		return "Orange"
	}
	return ""
}

func parseReason(s string) cellar.RemovalReason {
	k := strings.ToLower(s)
	switch {
	case k == "":
		return ""
	case strings.Contains(k, "consum"), strings.Contains(k, "drunk"), strings.Contains(k, "drank"), strings.Contains(k, "drink"):
		return cellar.RemovalDrunk
	case strings.Contains(k, "gift"), strings.Contains(k, "gave"):
		return cellar.RemovalGifted
	case strings.Contains(k, "sold"), strings.Contains(k, "sell"):
		return cellar.RemovalSold
	case strings.Contains(k, "spoil"), strings.Contains(k, "cork"), strings.Contains(k, "defect"), strings.Contains(k, "bad"):
		return cellar.RemovalSpoiled
	case strings.Contains(k, "lost"), strings.Contains(k, "broke"), strings.Contains(k, "missing"):
		return cellar.RemovalLost
	}
	return cellar.RemovalOther
}

// ImportHeader is the header of InVintory's spreadsheet import template.
var ImportHeader = []string{
	"Vintage", "Producer", "Wine name", "Cellar or fridge name", "Size", "Quantity", "Wine type", "Grapes",
	"Removal date", "Source", "Purchase Price", "Currency", "Purchase date", "Custom bottle location", "Personal notes",
}

// Encode implements [codec.Codec]. It writes one file,
// "invintory-import.csv", in InVintory's import template layout. Bottles
// that would produce identical rows are merged with a Quantity.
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
	today := cellar.DateOf(Now())

	for _, b := range c.Bottles() {
		w := c.Wine(b.WineID)
		producer := ""
		if p := c.Producer(w.ProducerID); p != nil {
			producer = p.Name
		} else {
			lost.Add("wines with no producer (InVintory requires one)", w.ID)
		}
		cellar, custom := "", ""
		if len(b.Location.Path) > 0 {
			cellar = b.Location.Path[0]
			custom = strings.Join(b.Location.Path[1:], " / ")
		}
		if g := b.Location.Grid; g != nil {
			pos := fmt.Sprintf("Row:%d Column:%d", g.Row, g.Column)
			if g.Depth != 0 {
				pos += fmt.Sprintf(" Depth:%d", g.Depth)
			}
			custom = strings.TrimSpace(custom + " " + pos)
		}
		var removal string
		if b.Removal != nil {
			if b.Removal.Date != nil {
				removal = b.Removal.Date.String()
			} else {
				removal = today.String()
				lost.Add("removed bottles with no removal date (dated today, because InVintory needs a date)", b.ID)
			}
			if b.Removal.Reason != "" || b.Removal.Note != "" || b.Removal.Recipient != "" || b.Removal.Revenue != nil {
				lost.Add("removal reasons and notes", b.ID)
			}
		}
		var price, currency, pdate, source string
		if p := b.Purchase; p != nil {
			price, currency = vocab.Amount(p.Price), vocab.Currency(p.Price)
			pdate = vocab.ISODate(p.Date)
			source = p.Source
			if p.Address != "" || p.Note != "" || p.OrderNumber != "" || p.DeliveryDate != nil {
				lost.Add("purchase addresses, notes, order numbers and delivery dates", b.ID)
			}
		}
		if len(b.Tastings) > 0 {
			lost.Add("tasting notes and ratings", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}
		rec := []string{
			w.Vintage.String(), producer, w.Name, cellar, vocab.FormatSize(b.SizeML), "",
			formatType(w.Colour, w.Style), vocab.Grapes(w.Varietals),
			removal, source, price, currency, pdate, custom, b.Notes,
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
		if w.DrinkWindow != nil || w.PeakWindow != nil {
			lost.Add("drinking windows (InVintory supplies its own)", w.ID)
		}
		if w.Origin != (cellar.Origin{}) {
			lost.Add("country, region and appellation (InVintory matches wines itself)", w.ID)
		}
		if len(w.Ratings) > 0 {
			lost.Add("wine ratings", w.ID)
		}
		if w.Notes != "" {
			lost.Add("wine notes", w.ID)
		}
		if len(c.BottlesOf(w.ID)) == 0 {
			lost.Add("wines with no bottles", w.ID)
		}
	}

	wr := tabular.NewWriter(ImportHeader, true)
	for _, k := range order {
		g := groups[k]
		g.rec[5] = strconv.Itoa(g.n)
		wr.Write(g.rec)
	}
	data, err := wr.Bytes()
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "invintory-import.csv", Data: data}}, rep, nil
}
