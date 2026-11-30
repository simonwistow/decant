// Package vinocell reads VinoCell's CSV exports and writes VinoCell's CSV
// import format.
//
// VinoCell exports four files, each UTF-16 with a byte-order mark and
// comma-separated, every one starting with the same 47 wine columns:
//
//   - wines: one row per wine, with a bottle count and location summary
//   - bottles stored: one row per bottle in the cellar
//   - bottles gone: one row per bottle that has left, with output date,
//     type (Drunk, Offered, Removed), price and comment
//   - ratings: one row per guide rating
//
// Give Decode every file you have. Bottles come from the stored and gone
// files. The wines file adds wines that have no bottles, or, used alone, is
// expanded into bottles. Dates follow the device's locale; the decoder
// works out day-first or month-first from the dates in each file.
//
// Encode writes VinoCell's import template: UTF-8 CSV, 36 columns in a fixed
// order, one row per wine and bottle size with counts of bottles stored and
// gone, and at most 500 rows per file, so a large cellar becomes several
// files. Several columns accept only VinoCell's own terms. There are no
// columns for locations, purchases or individual bottles; the Report lists
// what was left out.
//
// The format details are documented in docs/research/apps.md.
package vinocell

import (
	"fmt"
	"regexp"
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
const Name = "vinocell"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindWines   = "wines"
	KindStored  = "bottles-stored"
	KindGone    = "bottles-gone"
	KindRatings = "ratings"
	KindImport  = "import" // VinoCell's import template (what Encode writes)
)

// MaxRows is the most wines VinoCell accepts in one import file.
const MaxRows = 500

func init() { codec.Register(Codec{}) }

// Codec is the VinoCell codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(header []string) (string, codec.Confidence) {
	has := func(cols ...string) bool { return tabular.HasAll(header, cols...) }
	switch {
	case has("Winery/Producer/Chateau", "Bottles Stored - quantity"):
		return KindImport, codec.Certain
	case !has("Winery", "Effervescence", "Opening time"):
		return "", codec.No
	case has("Output date"):
		return KindGone, codec.Certain
	case has("Input date", "Cellar"):
		return KindStored, codec.Certain
	case has("Guide", "Score"):
		return KindRatings, codec.Certain
	case has("Bottles", "Location info"):
		return KindWines, codec.Certain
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

var kindOrder = map[string]int{KindStored: 0, KindGone: 1, KindImport: 2, KindWines: 3, KindRatings: 4}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("vinocell: no files")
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
			return nil, nil, fmt.Errorf("vinocell: %w", err)
		}
		k, _ := kind(t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("vinocell: %s: not a VinoCell export", f.Name)
		}
		if k == KindStored || k == KindGone || k == KindImport {
			haveBottles = true
		}
		inputs = append(inputs, input{t, k})
	}
	sort.SliceStable(inputs, func(i, j int) bool { return kindOrder[inputs[i].kind] < kindOrder[inputs[j].kind] })

	d := &decoder{b: build.New(), rep: &codec.Report{}}
	for _, in := range inputs {
		d.layouts = dateLayouts(in.t)
		var err error
		switch in.kind {
		case KindStored, KindGone:
			err = d.bottles(in.t, in.kind == KindGone)
		case KindWines:
			err = d.wines(in.t, !haveBottles)
		case KindRatings:
			err = d.ratings(in.t)
		case KindImport:
			err = d.importRows(in.t)
		}
		if err == nil {
			err = in.t.Err()
		}
		if err != nil {
			return nil, nil, fmt.Errorf("vinocell: %w", err)
		}
	}
	return d.b.Cellar(), d.rep, nil
}

type decoder struct {
	b       *build.Builder
	rep     *codec.Report
	layouts []string
}

var slashDate = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{2,4})$`)

// dateLayouts decides between month-first and day-first slash dates by
// looking for a first number over 12 anywhere in the file's date columns.
func dateLayouts(t *tabular.Table) []string {
	dayFirst := false
	for r := range t.Rows() {
		for _, col := range []string{"Input date", "Output date", "Date"} {
			if m := slashDate.FindStringSubmatch(r.Get(col)); m != nil {
				if n, _ := strconv.Atoi(m[1]); n > 12 {
					dayFirst = true
				}
			}
		}
	}
	if dayFirst {
		return []string{"2/1/06", "2/1/2006", "02.01.2006", "2.1.2006", "2006-01-02"}
	}
	return []string{"1/2/06", "1/2/2006", "02.01.2006", "2.1.2006", "2006-01-02"}
}

func warner(r *tabular.Row, rep *codec.Report, field string) func(string, ...any) {
	return func(format string, args ...any) { r.Warnf(rep, field, format, args...) }
}

// wineExtras are wine columns kept as extras so that a VinoCell round trip
// keeps them; several feed the import template.
var wineExtras = []string{
	"Producer", "Subcategory", "Specialty", "Sweetness", "Effervescence", "Container", "Hue", "Capsule", "Cork", "Acidity", "pH",
	"Sugar", "SO2", "Ageing type", "Ageing months", "Winemaking infos", "Viticulture", "Farming type", "Soil",
	"Temperature", "Opening type", "Opening time", "REF", "Web", "Pairings", "Groups", "Tasting", "Pro Ratings",
}

// wine reads the 47 shared wine columns and returns the wine's ID, or ""
// for VinoCell's empty "New wine" placeholder.
func (d *decoder) wine(r *tabular.Row) (string, error) {
	winery, name, year := r.Get("Winery"), r.Get("Name"), r.Get("Year")
	if winery == "New wine" && name == "" && year == "" && r.Get("Country") == "" {
		r.Warnf(d.rep, "Winery", "untitled \"New wine\" placeholder skipped")
		return "", nil
	}
	var v cellar.Vintage
	if strings.EqualFold(year, "Non vintage") {
		v = cellar.NonVintage
	} else if year != "" {
		var err error
		if v, err = cellar.ParseVintage(year); err != nil {
			r.Warnf(d.rep, "Year", "%v; treated as unknown", err)
		}
	}
	pid, err := d.b.Producer(cellar.Producer{Name: winery})
	if err != nil {
		return "", err
	}
	colour, style := parseStyle(r.Get("Category"), r.Get("Effervescence"), r.Get("Specialty"), r.Get("Subcategory"))
	w := cellar.Wine{
		ProducerID: pid,
		Name:       name,
		Vintage:    v,
		Colour:     colour,
		Style:      style,
		Varietals:  vocab.Varietals(r.Get("Grapes")),
		Origin: cellar.Origin{
			Country:        vocab.Country(r.Get("Country")),
			Region:         r.Get("Region"),
			Appellation:    r.Get("Subregion"), // VinoCell's import calls it "Subregion/Appellation"
			Classification: r.Get("Classification"),
		},
		ABV:         vocab.Percent(r.Get("Alcohol")),
		DrinkWindow: vocab.Window(vocab.Year(r.Get("Drink from")), vocab.Year(r.Get("Drink until"))),
		PeakWindow:  vocab.Window(vocab.Year(r.Get("Optimal from")), vocab.Year(r.Get("Optimal until"))),
		MarketValue: vocab.Money(r.Get("Price"), r.Get("Currency"), warner(r, d.rep, "Price")),
		Notes:       r.Get("Comment"),
	}
	if w.Name == "" {
		w.Name = winery // VinoCell allows a wine with only a winery, e.g. a house Champagne
	}
	if ean := r.Get("EAN/UPC"); ean != "" {
		w.ExternalIDs = map[string]string{"upc": ean}
	}
	for _, col := range wineExtras {
		if v := r.Get(col); v != "" {
			w.Extras = tabular.Extras(w.Extras, Name, map[string]string{col: v})
		}
	}
	for _, col := range []string{"Favorite", "Wishlist"} {
		if v := r.Get(col); v != "" && !strings.EqualFold(v, "No") {
			w.Extras = tabular.Extras(w.Extras, Name, map[string]string{col: v})
		}
	}
	r.Skip("Volume", "Last tasting", "Last rating", "Tastings", "Location", "Bottles", "Location info")
	return d.b.Wine(d.b.WineKey(winery, name, v), w, nil)
}

func (d *decoder) size(r *tabular.Row, col string) int {
	s := r.Get(col)
	if s == "" {
		return cellar.Standard
	}
	ml, err := cellar.ParseSize(s)
	if err != nil {
		r.Warnf(d.rep, col, "%v; assumed 750ml", err)
		return cellar.Standard
	}
	return ml
}

func (d *decoder) bottles(t *tabular.Table, gone bool) error {
	for r := range t.Rows() {
		wid, err := d.wine(r)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		if wid == "" {
			continue
		}
		warn := func(col string) func(string, ...any) { return warner(r, d.rep, col) }
		b := cellar.Bottle{WineID: wid, SizeML: d.size(r, "Volume")}
		for _, col := range []string{"Cellar", "Shelf"} {
			if v := r.Get(col); v != "" {
				b.Location.Path = append(b.Location.Path, v)
			}
		}
		b.AddedOn = vocab.DatePtr(r.Get("Input date"), warn("Input date"), d.layouts...)
		p := cellar.Purchase{
			Price:  vocab.Money(r.Get("Input price"), r.Get("Input currency"), warn("Input price")),
			Source: r.Get("Provider"),
			Note:   r.Get("Input comment"),
		}
		if p != (cellar.Purchase{}) {
			b.Purchase = &p
		}
		if gone {
			raw := r.Get("Output type")
			b.Removal = &cellar.Removal{
				Date:      vocab.DatePtr(r.Get("Output date"), warn("Output date"), d.layouts...),
				Reason:    parseReason(raw),
				Recipient: r.Get("Recipient"),
				Revenue:   vocab.Money(r.Get("Output price"), r.Get("Output currency"), warn("Output price")),
				Note:      r.Get("Output comment"),
			}
			if raw != "" {
				b.Extras = map[string]string{"vinocell:Output type": raw}
			}
		} else {
			r.Skip("Output currency")
		}
		r.Skip("Input currency")
		b.Extras = tabular.Extras(b.Extras, Name, r.Unused())
		if _, err := d.b.Bottles(b, 1); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
	}
	return nil
}

// wines reads the wines file. With expand, each wine's bottle count becomes
// bottles in the cellar.
func (d *decoder) wines(t *tabular.Table, expand bool) error {
	for r := range t.Rows() {
		wid, err := d.wine(r)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		if wid == "" || !expand {
			continue
		}
		n, _ := strconv.Atoi(r.Get("Bottles"))
		if n <= 0 {
			continue
		}
		b := cellar.Bottle{WineID: wid, SizeML: d.size(r, "Volume")}
		var places []string
		for _, l := range strings.Split(r.Get("Location info"), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				places = append(places, l)
			}
		}
		switch len(places) {
		case 0:
		case 1:
			for _, part := range strings.Split(places[0], ",") {
				b.Location.Path = append(b.Location.Path, strings.TrimSpace(part))
			}
		default:
			r.Warnf(d.rep, "Location info", "bottles are in several places (%s); locations not assigned, export the bottles files for those", strings.Join(places, "; "))
		}
		if _, err := d.b.Bottles(b, n); err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
	}
	return nil
}

var outOf = regexp.MustCompile(`^\s*([\d.]+)\s*/\s*([\d.]+)\s*$`)

func (d *decoder) ratings(t *tabular.Table) error {
	for r := range t.Rows() {
		wid, err := d.wine(r)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		if wid == "" {
			continue
		}
		rt := cellar.Rating{
			Source: r.Get("Guide"),
			Note:   r.Get("Notes"),
			Date:   vocab.DatePtr(r.Get("Date"), warner(r, d.rep, "Date"), d.layouts...),
		}
		score := r.Get("Score")
		if m := outOf.FindStringSubmatch(score); m != nil {
			rt.Score, _ = strconv.ParseFloat(m[1], 64)
			rt.Max, _ = strconv.ParseFloat(m[2], 64)
		} else if f, err := strconv.ParseFloat(strings.ReplaceAll(score, ",", "."), 64); err == nil {
			rt.Score = f
		} else {
			rt.Label = score
		}
		if rt.Source == "" {
			rt.Source = "guide"
		}
		w := d.b.Cellar().Wine(wid)
		w.Ratings = append(w.Ratings, rt)
	}
	return nil
}

// importRows reads the import template layout, expanding the stored and
// gone counts into bottles.
func (d *decoder) importRows(t *tabular.Table) error {
	for r := range t.Rows() {
		winery, name, year := r.Get("Winery/Producer/Chateau"), r.Get("Wine Name"), r.Get("Year")
		var v cellar.Vintage
		if strings.EqualFold(year, "Non vintage") {
			v = cellar.NonVintage
		} else {
			v, _ = cellar.ParseVintage(year)
		}
		pid, err := d.b.Producer(cellar.Producer{Name: winery})
		if err != nil {
			return err
		}
		colour, style := parseStyle(r.Get("Category"), r.Get("Effervescence"), r.Get("Specialty"), r.Get("Subcategory"))
		w := cellar.Wine{
			ProducerID: pid, Name: name, Vintage: v, Colour: colour, Style: style,
			Varietals: vocab.Varietals(r.Get("Varietals")),
			Origin: cellar.Origin{
				Country: vocab.Country(r.Get("Country")), Region: r.Get("Region"),
				Appellation: r.Get("Subregion/Appellation"), Classification: r.Get("Classification"),
			},
			ABV:         vocab.Percent(r.Get("alcohol")),
			DrinkWindow: vocab.Window(vocab.Year(r.Get("Drink from")), vocab.Year(r.Get("Drink until"))),
			PeakWindow:  vocab.Window(vocab.Year(r.Get("Apogee from")), vocab.Year(r.Get("Apogee until"))),
			MarketValue: vocab.Money(r.Get("Price"), "", warner(r, d.rep, "Price")),
			Notes:       r.Get("Comment"),
		}
		if w.Name == "" {
			w.Name = winery
		}
		if ean := r.Get("EAN/UPC"); ean != "" {
			w.ExternalIDs = map[string]string{"upc": ean}
		}
		for _, col := range []string{"Subcategory", "Specialty", "Sweetness"} {
			if v := r.Get(col); v != "" {
				w.Extras = tabular.Extras(w.Extras, Name, map[string]string{col: v})
			}
		}
		wid, err := d.b.Wine(d.b.WineKey(winery, name, v), w, nil)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", t.Name, r.Line, err)
		}
		size := cellar.Standard
		if s := r.Get("Bottle Volume (mL)"); s != "" {
			size = d.size(r, "Bottle Volume (mL)")
		}
		stored, _ := strconv.Atoi(r.Get("Bottles Stored - quantity"))
		gone, _ := strconv.Atoi(r.Get("Bottles Gone - quantity"))
		b := cellar.Bottle{WineID: wid, SizeML: size}
		if note := r.Get("Tasting"); note != "" && stored+gone > 0 {
			r.Warnf(d.rep, "Tasting", "tasting note kept on the wine's notes; the import layout doesn't say which bottle")
			cw := d.b.Cellar().Wine(wid)
			cw.Notes = strings.TrimSpace(cw.Notes + "\n" + note)
		}
		if stored > 0 {
			if _, err := d.b.Bottles(b, stored); err != nil {
				return err
			}
		}
		if gone > 0 {
			b.Removal = &cellar.Removal{}
			if _, err := d.b.Bottles(b, gone); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseStyle derives colour and style from VinoCell's category columns.
func parseStyle(category, effervescence, specialty, subcategory string) (cellar.Colour, cellar.Style) {
	var c cellar.Colour
	s := cellar.StyleStill
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "red wine", "red":
		c = cellar.ColourRed
	case "white wine", "white":
		c = cellar.ColourWhite
	case "rose wine", "rosé wine", "rose", "rosé":
		c = cellar.ColourRose
	case "spirit":
		return "", cellar.StyleSpirit
	case "fermented (others)", "beer":
		return "", cellar.StyleOther
	case "":
		s = ""
	}
	switch strings.ToLower(effervescence) {
	case "sparkling", "semi-sparkling", "lightly-sparkling":
		s = cellar.StyleSparkling
	}
	switch sp := strings.ToLower(specialty); {
	case sp == "fortified wine", sp == "vin cuit":
		s = cellar.StyleFortified
	case sp != "":
		s = cellar.StyleDessert
	}
	switch strings.ToLower(subcategory) {
	case "port", "sherry", "madeira", "marsala", "banyuls", "maury", "rivesaltes", "pineau des charentes", "floc de gascogne", "macvin", "rasteau":
		s = cellar.StyleFortified
	case "vermouth":
		s = cellar.StyleOther
	case "champagne", "crémant", "cremant", "clairette", "blanquette", "prosecco", "lambrusco", "talento", "asti spumante", "fragolino", "franciacorta", "sekt", "cava":
		s = cellar.StyleSparkling
	}
	return c, s
}

func parseReason(s string) cellar.RemovalReason {
	switch k := strings.ToLower(s); {
	case k == "":
		return ""
	case strings.Contains(k, "drunk"), strings.Contains(k, "drank"):
		return cellar.RemovalDrunk
	case strings.Contains(k, "offer"), strings.Contains(k, "gift"):
		return cellar.RemovalGifted
	case strings.Contains(k, "sold"):
		return cellar.RemovalSold
	case strings.Contains(k, "lost"), strings.Contains(k, "broke"):
		return cellar.RemovalLost
	case strings.Contains(k, "spoil"), strings.Contains(k, "cork"):
		return cellar.RemovalSpoiled
	case k == "removed":
		return "" // VinoCell's catch-all says nothing about why
	}
	return cellar.RemovalOther
}

// ImportHeader is the fixed header of VinoCell's import template.
var ImportHeader = []string{
	"Winery/Producer/Chateau", "Wine Name", "Year", "Price", "Country", "Region", "Subregion/Appellation",
	"Classification", "Category", "Subcategory", "Specialty", "Sweetness", "Effervescence", "Varietals",
	"Drink from", "Drink until", "Apogee from", "Apogee until", "Temperature", "Opening time (min)", "alcohol",
	"acidity", "sugar", "ph", "Aging time (months)", "Winemaking", "Soil", "Viticulture", "EAN/UPC", "REF",
	"Website", "Comment", "Bottles Stored - quantity", "Bottles Gone - quantity", "Tasting", "Bottle Volume (mL)",
}

// Allowed values in the import template's closed columns.
var (
	subcategories = []string{"Champagne", "Crémant", "Clairette", "Blanquette", "Banyuls", "Maury", "Rivesaltes",
		"Pineau des Charentes", "Floc de Gascogne", "Macvin", "Rasteau", "Prosecco", "Lambrusco", "Talento",
		"Asti spumante", "Fragolino", "Franciacorta", "Marsala", "Sekt", "Cava", "Sherry", "Port", "Madeira", "Vermouth"}
	specialties = []string{"Late-harvest grapes", "Yellow wine", "Noble rot wine", "Dried-grape wine", "Ice wine",
		"Fortified wine", "Vin cuit", "Natural sweet wine", "Dessert wine"}
	sweetnesses     = []string{"Brut nature", "Extra-brut", "Brut", "Extra-dry", "Dry", "Semi-dry", "Sweet", "Very sweet"}
	effervescences  = []string{"Still", "Lightly-sparkling", "Semi-sparkling", "Sparkling"}
	subcategoryHint = map[string]string{"porto": "Port", "jerez": "Sherry", "xérès": "Sherry", "cremant": "Crémant"}
)

// allowed returns the entry of list matching s case-insensitively, or "".
func allowed(list []string, s string) string {
	for _, v := range list {
		if strings.EqualFold(v, strings.TrimSpace(s)) {
			return v
		}
	}
	return ""
}

// countryNames maps decant's country names to VinoCell's where they
// differ. VinoCell's instructions say "United States of America" is
// recognised and "USA" isn't.
var countryNames = map[string]string{"United States": "United States of America"}

var openingTime = regexp.MustCompile(`^(?:(\d+)h)?(\d+)min$`)

// Encode implements [codec.Codec]. It writes "vinocell-import.csv", or
// "vinocell-import-1.csv", "-2", … when there are more than [MaxRows] rows.
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	col := map[string]int{}
	for i, h := range ImportHeader {
		col[h] = i
	}
	var records [][]string

	for _, w := range c.Wines() {
		// One row per bottle size: VinoCell's volume is a wine-level column.
		sizes := map[int][2]int{} // size -> stored, gone
		var sizeOrder []int
		var tasting string
		for _, b := range c.BottlesOf(w.ID) {
			if _, ok := sizes[b.SizeML]; !ok {
				sizeOrder = append(sizeOrder, b.SizeML)
			}
			n := sizes[b.SizeML]
			if b.InCellar() {
				n[0]++
			} else {
				n[1]++
			}
			sizes[b.SizeML] = n
			if !b.Location.IsZero() {
				lost.Add("bottle locations", b.ID)
			}
			if b.Purchase != nil {
				lost.Add("purchase details", b.ID)
			}
			if r := b.Removal; r != nil && (r.Date != nil || r.Reason != "" || r.Note != "" || r.Recipient != "" || r.Revenue != nil) {
				lost.Add("removal dates, reasons and notes", b.ID)
			}
			if b.Notes != "" || len(b.Tags) > 0 {
				lost.Add("bottle notes and tags", b.ID)
			}
			for _, t := range b.Tastings {
				if t.Note != "" {
					tasting = t.Note
				}
				if t.Rating != nil {
					lost.Add("tasting ratings", b.ID)
				}
			}
			if len(b.Tastings) > 1 {
				lost.Add("all but one tasting note per wine", b.ID)
			}
		}
		if len(sizeOrder) == 0 {
			sizeOrder = []int{cellar.Standard} // a wine with no bottles still gets a row
		}
		if len(w.Ratings) > 0 {
			lost.Add("wine ratings", w.ID)
		}
		if w.MarketValue != nil && w.MarketValue.Currency != "" {
			lost.Add("price currencies (VinoCell assumes its own)", w.ID)
		}

		base := make([]string, len(ImportHeader))
		set := func(name, v string) { base[col[name]] = v }
		set("Wine Name", w.Name)
		if p := c.Producer(w.ProducerID); p != nil {
			set("Winery/Producer/Chateau", p.Name)
			if w.Name == p.Name {
				// Decode names a wine after its winery when VinoCell had no
				// name; write it back blank rather than repeat the winery.
				set("Wine Name", "")
			}
		}
		switch {
		case w.Vintage == cellar.NonVintage:
			set("Year", "Non vintage")
		default:
			set("Year", w.Vintage.String())
		}
		set("Price", vocab.Amount(w.MarketValue))
		country := w.Origin.Country
		if v, ok := countryNames[country]; ok {
			country = v
		}
		set("Country", country)
		set("Region", w.Origin.Region)
		set("Subregion/Appellation", firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion))
		set("Classification", w.Origin.Classification)
		set("Category", category(w))
		set("Subcategory", subcategory(w))
		set("Specialty", specialty(w))
		set("Sweetness", allowed(sweetnesses, w.Extras["vinocell:Sweetness"]))
		set("Effervescence", effervescence(w))
		set("Varietals", vocab.Grapes(w.Varietals))
		if r := w.DrinkWindow; r != nil {
			set("Drink from", vocab.IntString(r.From))
			set("Drink until", vocab.IntString(r.Until))
		}
		if r := w.PeakWindow; r != nil {
			set("Apogee from", vocab.IntString(r.From))
			set("Apogee until", vocab.IntString(r.Until))
		}
		set("Temperature", w.Extras["vinocell:Temperature"])
		if m := openingTime.FindStringSubmatch(strings.ReplaceAll(w.Extras["vinocell:Opening time"], " ", "")); m != nil {
			h, _ := strconv.Atoi(m[1])
			mins, _ := strconv.Atoi(m[2])
			set("Opening time (min)", strconv.Itoa(h*60+mins))
		}
		set("alcohol", vocab.FloatString(w.ABV))
		set("acidity", w.Extras["vinocell:Acidity"])
		set("sugar", w.Extras["vinocell:Sugar"])
		set("ph", w.Extras["vinocell:pH"])
		set("Aging time (months)", w.Extras["vinocell:Ageing months"])
		set("Winemaking", w.Extras["vinocell:Winemaking infos"])
		set("Soil", w.Extras["vinocell:Soil"])
		set("Viticulture", w.Extras["vinocell:Viticulture"])
		set("EAN/UPC", w.ExternalIDs["upc"])
		set("REF", w.Extras["vinocell:REF"])
		set("Website", w.Extras["vinocell:Web"])
		set("Comment", w.Notes)
		set("Tasting", tasting)

		for i, size := range sizeOrder {
			rec := append([]string(nil), base...)
			n := sizes[size]
			rec[col["Bottles Stored - quantity"]] = strconv.Itoa(n[0])
			rec[col["Bottles Gone - quantity"]] = strconv.Itoa(n[1])
			rec[col["Bottle Volume (mL)"]] = strconv.Itoa(size)
			if i > 0 {
				rec[col["Tasting"]] = "" // once per wine
			}
			records = append(records, rec)
		}
	}

	var files []codec.File
	for start := 0; start < len(records) || start == 0; start += MaxRows {
		end := min(start+MaxRows, len(records))
		wr := tabular.NewWriter(ImportHeader, false) // VinoCell asks for plain UTF-8
		for _, rec := range records[start:end] {
			wr.Write(rec)
		}
		data, err := wr.Bytes()
		if err != nil {
			return nil, nil, err
		}
		files = append(files, codec.File{Data: data})
		if end >= len(records) {
			break
		}
	}
	for i := range files {
		if len(files) == 1 {
			files[i].Name = "vinocell-import.csv"
		} else {
			files[i].Name = fmt.Sprintf("vinocell-import-%d.csv", i+1)
		}
	}
	if len(files) > 1 {
		rep.Warnf("", 0, "", "split into %d files: VinoCell imports at most %d wines per file", len(files), MaxRows)
	}
	lost.Report(rep)
	return files, rep, nil
}

func category(w *cellar.Wine) string {
	switch w.Style {
	case cellar.StyleSpirit:
		return "Spirit"
	case cellar.StyleSake, cellar.StyleOther:
		return "Fermented (others)"
	}
	switch w.Colour {
	case cellar.ColourRed:
		return "Red wine"
	case cellar.ColourRose:
		return "Rose wine"
	case cellar.ColourWhite, cellar.ColourOrange:
		return "White wine"
	}
	return ""
}

// subcategory uses VinoCell's own value when the wine came from VinoCell,
// and otherwise recognises sparkling and fortified appellations by name.
func subcategory(w *cellar.Wine) string {
	if v := allowed(subcategories, w.Extras["vinocell:Subcategory"]); v != "" {
		return v
	}
	if w.Style != cellar.StyleSparkling && w.Style != cellar.StyleFortified && w.Style != cellar.StyleDessert {
		return ""
	}
	for _, text := range []string{w.Origin.Appellation, w.Origin.Subregion, w.Origin.Region, w.Name} {
		folded := build.Fold(text)
		for hint, v := range subcategoryHint {
			if strings.Contains(folded, build.Fold(hint)) {
				return v
			}
		}
		for _, v := range subcategories {
			if strings.Contains(" "+folded+" ", " "+build.Fold(v)+" ") {
				return v
			}
		}
	}
	return ""
}

func specialty(w *cellar.Wine) string {
	if v := allowed(specialties, w.Extras["vinocell:Specialty"]); v != "" {
		return v
	}
	switch w.Style {
	case cellar.StyleFortified:
		return "Fortified wine"
	case cellar.StyleDessert:
		return "Dessert wine"
	}
	return ""
}

func effervescence(w *cellar.Wine) string {
	if v := allowed(effervescences, w.Extras["vinocell:Effervescence"]); v != "" {
		return v
	}
	switch w.Style {
	case cellar.StyleSparkling:
		return "Sparkling"
	case cellar.StyleStill, cellar.StyleFortified, cellar.StyleDessert:
		return "Still"
	}
	return ""
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
