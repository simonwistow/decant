// Package macave reads and writes the CSV export of Ma Cave à Vins, a
// cellar app for iPhone and Android popular in France and Germany.
//
// The app's format isn't published. What decant knows comes from
// Cellarion's importer (importMaCave.js and its tests, read 2026-12-07),
// whose headers are the app's own in German, English and French:
//
//	Name;Category;Vintage;Country;Region;Sub-Region;Appellation;Winery;
//	Location;Purchase price;Market value;Currency;Quantity;
//	Purchase price total;Market value total;Capacity;Consumed;Score (/5);
//	Cellaring;Alcohol content;Grape Varieties;Food and wine pairings;
//	Comment;Added on;Photo
//
// Cells are separated by ";", an empty cell is "-" (or another dash), and
// lines end in CR CR LF. Capacity is in litres and prices use a decimal
// comma ("0,75", "8,5"); dates are day first ("24-09-2026"). One line is one
// wine: Quantity counts the bottles still held and Consumed the bottles
// drunk, with no dates. Decode makes a bottle for each, the consumed ones
// removed as drunk on an unknown date.
//
// The name often starts with the producer ("Weingut X Riesling"); Decode
// drops it when it ends at a word boundary. An appellation that only
// repeats the producer is dropped. Cellaring ("5 Jahre", "10 ans"), food
// pairings and the photo have no decant field: they are kept as extras,
// and Encode writes them back.
//
// Nothing says Ma Cave à Vins imports this file, or what it imports. Encode
// assumes the import is the export, and writes it with the English header.
// Its category words ("Red", "Sparkling Rosé", "Sweet White") and its
// "NV" for a non-vintage wine are guesses.
package macave

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/codec/internal/build"
	"github.com/simonwistow/decant/codec/internal/tabular"
	"github.com/simonwistow/decant/codec/internal/vocab"
)

// Name is the codec's registered name.
const Name = "macave"

// KindExport is the one file kind, as reported in [codec.Match.Kind].
const KindExport = "export"

// Header is what Encode writes: the app's English header.
var Header = []string{
	"Name", "Category", "Vintage", "Country", "Region", "Sub-Region", "Appellation", "Winery",
	"Location", "Purchase price", "Market value", "Currency", "Quantity",
	"Purchase price total", "Market value total", "Capacity", "Consumed", "Score (/5)",
	"Cellaring", "Alcohol content", "Grape Varieties", "Food and wine pairings",
	"Comment", "Added on", "Photo",
}

// kept are the columns with no decant field, kept as wine extras under
// their English names.
var kept = []string{"Cellaring", "Food and wine pairings", "Photo"}

func init() { codec.Register(Codec{}) }

// Codec is the Ma Cave à Vins codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

// fields maps each column, folded, in German, English and French, to the
// English column it is.
var fields = map[string]string{}

func init() {
	for en, others := range map[string][]string{
		"Name":                   {"Nom"},
		"Category":               {"Kategorie", "Catégorie"},
		"Vintage":                {"Jahrgang", "Millésime"},
		"Country":                {"Land", "Pays"},
		"Region":                 {"Région"},
		"Sub-Region":             {"Unterregion", "Sous-Région"},
		"Appellation":            {},
		"Winery":                 {"Winzer / Weingut", "Vigneron / Domaine"},
		"Location":               {"Standort", "Emplacement"},
		"Purchase price":         {"Kaufpreis", "Prix d'achat"},
		"Market value":           {"Marktwert", "Valeur marché"},
		"Currency":               {"Währung", "Devise"},
		"Quantity":               {"Menge", "Quantité"},
		"Purchase price total":   {"Kaufpreis gesamt", "Prix d'achat total"},
		"Market value total":     {"Marktwert gesamt", "Valeur marché totale"},
		"Capacity":               {"Kapazität", "Capacité"},
		"Consumed":               {"Konsumiert", "Consommées"},
		"Score (/5)":             {"Bewertung (/5)"},
		"Cellaring":              {"Lagerung", "Garde"},
		"Alcohol content":        {"Alkoholgehalt", "Taux d'alcool"},
		"Grape Varieties":        {"Rebsorten", "Cépages"},
		"Food and wine pairings": {"Speise- und Weinpaarungen", "Accords mets et vins"},
		"Comment":                {"Kommentar", "Commentaire"},
		"Added on":               {"Hinzufügedatum", "Date d'ajout"},
		"Photo":                  {"Foto"},
	} {
		fields[fold(en)] = en
		for _, o := range others {
			fields[fold(o)] = en
		}
	}
}

// fold compares names without case, accents (composed or not), spaces or
// punctuation, so "Winzer/Weingut" and "Prix d’achat" match.
func fold(s string) string {
	return strings.ReplaceAll(cellar.FoldName(strings.ReplaceAll(s, "ß", "ss")), " ", "")
}

// columns maps each English column to the header naming it.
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

// claims is true for a header with the columns that, together, only Ma Cave
// à Vins writes.
func claims(header []string) bool {
	c := columns(header)
	for _, f := range []string{"Winery", "Vintage", "Quantity", "Capacity", "Consumed", "Added on"} {
		if c[f] == "" {
			return false
		}
	}
	return true
}

// Detect implements [codec.Codec].
func (Codec) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		if claims(tabular.Peek(f)) {
			out = append(out, codec.Match{File: f.Name, Codec: Name, Kind: KindExport, Confidence: codec.Certain})
		}
	}
	return out
}

// empty is true for a cell the app leaves empty: "-" or another dash.
func empty(s string) bool {
	return strings.Trim(strings.TrimSpace(s), "-‐‑‒–—―−") == ""
}

type row struct {
	r    *tabular.Row
	cols map[string]string
	rep  *codec.Report
}

func (x row) get(field string) string {
	h := x.cols[field]
	if h == "" {
		return ""
	}
	v := x.r.Get(h)
	if empty(v) {
		return ""
	}
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(v))
}

func (x row) warn(field, format string, args ...any) {
	x.r.Warnf(x.rep, x.cols[field], format, args...)
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("macave: no files")
	}
	b := build.New()
	rep := &codec.Report{}
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("macave: %w", err)
		}
		if !claims(t.Header) {
			return nil, nil, fmt.Errorf("macave: %s: not a Ma Cave à Vins export", f.Name)
		}
		cols := columns(t.Header)
		var added []string
		for r := range t.Rows() {
			added = append(added, row{r, cols, rep}.get("Added on"))
		}
		date := vocab.DayFirstDates(added)
		for r := range t.Rows() {
			if err := decodeRow(b, row{r, cols, rep}, date); err != nil {
				return nil, nil, fmt.Errorf("macave: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("macave: %w", err)
		}
	}
	return b.Cellar(), rep, nil
}

func decodeRow(b *build.Builder, x row, date func(string) (*cellar.Date, bool)) error {
	producer := x.get("Winery")
	name := stripProducer(x.get("Name"), producer)
	if name == "" {
		name = producer
	}
	if name == "" {
		x.warn("Name", "row with no name skipped")
		return nil
	}
	v, err := cellar.ParseVintage(x.get("Vintage"))
	if err != nil {
		x.warn("Vintage", "%v; treated as unknown", err)
	}
	o := cellar.Origin{
		Country:     country(x.get("Country")),
		Region:      x.get("Region"),
		Subregion:   x.get("Sub-Region"),
		Appellation: x.get("Appellation"),
	}
	if producer != "" && cellar.FoldName(o.Appellation) == cellar.FoldName(producer) {
		o.Appellation = "" // the app fills it with the producer when there's none
	}
	w := cellar.Wine{
		Name:      name,
		Vintage:   v,
		Origin:    o,
		Varietals: grapes(x.get("Grape Varieties")),
		Notes:     x.get("Comment"),
	}
	if producer != "" {
		if w.ProducerID, err = b.Producer(cellar.Producer{Name: producer}); err != nil {
			return err
		}
	}
	if s := x.get("Category"); s != "" {
		var ok bool
		if w.Colour, w.Style, ok = parseCategory(s); !ok {
			x.warn("Category", "unrecognised category %q kept as an extra", s)
			w.Extras = map[string]string{Name + ":Category": s}
		}
	}
	for _, k := range kept {
		if s := x.get(k); s != "" {
			if w.Extras == nil {
				w.Extras = map[string]string{}
			}
			w.Extras[Name+":"+k] = s
		}
	}
	if s := x.get("Score (/5)"); s != "" {
		if f, err := strconv.ParseFloat(vocab.LocaleAmount(s), 64); err == nil && f > 0 && f <= 5 {
			w.Ratings = []cellar.Rating{{Source: "me", Score: f, Max: 5}}
		} else {
			x.warn("Score (/5)", "unrecognised score %q ignored", s)
		}
	}
	if s := x.get("Alcohol content"); s != "" {
		if f, err := strconv.ParseFloat(vocab.LocaleAmount(s), 64); err == nil && f > 0 && f < 100 {
			w.ABV = f
		} else {
			x.warn("Alcohol content", "unrecognised alcohol content %q ignored", s)
		}
	}
	cur := currency(x.get("Currency"))
	if s := x.get("Currency"); s != "" && cur == "" {
		x.warn("Currency", "unrecognised currency %q ignored", s)
	}
	w.MarketValue = money(x, "Market value", cur)
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}

	bt := cellar.Bottle{WineID: wid, SizeML: capacity(x)}
	if l := x.get("Location"); l != "" {
		bt.Location.Path = []string{l}
	}
	if m := money(x, "Purchase price", cur); m != nil {
		bt.Purchase = &cellar.Purchase{Price: m}
	}
	if s := x.get("Added on"); s != "" {
		d, ok := date(s)
		if !ok {
			x.warn("Added on", "unrecognised date %q ignored", s)
		}
		bt.AddedOn = d
	}
	// Every known column is read or follows from others (the totals are
	// price times quantity); the rest are kept.
	for _, h := range x.cols {
		x.r.Skip(h)
	}
	unused := x.r.Unused()
	for k, v := range unused {
		if empty(v) {
			delete(unused, k)
		}
	}
	bt.Extras = tabular.Extras(nil, Name, unused)

	consumed := count(x, "Consumed", 0)
	held := count(x, "Quantity", 1)
	if x.get("Quantity") == "" && consumed > 0 {
		held = 0 // a line for a wine that's all drunk
	}
	if _, err := b.Bottles(bt, held); err != nil {
		return err
	}
	gone := bt
	gone.Location = cellar.Location{}
	gone.Removal = &cellar.Removal{Reason: cellar.RemovalDrunk}
	_, err = b.Bottles(gone, consumed)
	return err
}

func count(x row, field string, otherwise int) int {
	s := x.get(field)
	if s == "" {
		return otherwise
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		x.warn(field, "invalid count %q; using %d", s, otherwise)
		return otherwise
	}
	return n
}

func money(x row, field, cur string) *cellar.Money {
	s := x.get(field)
	clean := vocab.LocaleAmount(s)
	if s != "" && clean == "" {
		x.warn(field, "unrecognised amount %q ignored", s)
		return nil
	}
	if cur == "" {
		cur = currency(strings.Trim(s, "0123456789.,- "))
	}
	return vocab.Money(clean, cur, func(format string, args ...any) { x.warn(field, format, args...) })
}

// capacity reads a size in litres ("0,75"); a number of 50 or more is
// millilitres.
func capacity(x row) int {
	s := x.get("Capacity")
	if s == "" {
		return cellar.Standard
	}
	if f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimRight(strings.ToLower(s), " l"), ",", "."), 64); err == nil && f > 0 {
		if f < 50 {
			return int(math.Round(f * 1000))
		}
		return int(math.Round(f))
	}
	if ml, err := cellar.ParseSize(s); err == nil {
		return ml
	}
	x.warn("Capacity", "unrecognised capacity %q; using 750ml", s)
	return cellar.Standard
}

// countries names the main wine countries in German and French, folded.
var countries = map[string]string{
	"deutschland": "Germany", "allemagne": "Germany", "frankreich": "France",
	"italien": "Italy", "italie": "Italy", "spanien": "Spain", "espagne": "Spain",
	"osterreich": "Austria", "autriche": "Austria", "schweiz": "Switzerland", "suisse": "Switzerland",
	"sudafrika": "South Africa", "afrique du sud": "South Africa",
	"vereinigte staaten": "United States", "usa": "United States", "etats unis": "United States",
	"australien": "Australia", "australie": "Australia", "neuseeland": "New Zealand", //nolint:misspell // German
	"nouvelle zelande": "New Zealand", "argentinien": "Argentina", "argentine": "Argentina",
	"chili": "Chile", "ungarn": "Hungary", "hongrie": "Hungary", "griechenland": "Greece", //nolint:misspell // French
	"grece": "Greece", "libanon": "Lebanon", "liban": "Lebanon", "georgien": "Georgia", "georgie": "Georgia",
}

// country reads a country in German, French or English.
func country(s string) string {
	if c, ok := countries[cellar.FoldName(s)]; ok {
		return c
	}
	return vocab.Country(s)
}

var symbols = map[string]string{"€": "EUR", "£": "GBP", "$": "USD", "chf": "CHF", "fr.": "CHF"}

// currency reads a code ("EUR") or a sign.
func currency(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 3 && strings.ToUpper(s) != strings.ToLower(s) {
		return strings.ToUpper(s)
	}
	return symbols[strings.ToLower(s)]
}

// stripProducer drops a leading producer from a name, when it ends at a
// space, ":", "," or " - ".
func stripProducer(name, producer string) string {
	if producer == "" || len(name) <= len(producer) || !strings.EqualFold(name[:len(producer)], producer) {
		return name
	}
	rest := name[len(producer):]
	switch rest[0] {
	case ':', ',':
		rest = rest[1:]
	case ' ':
		rest = strings.TrimPrefix(strings.TrimLeft(rest, " "), "- ")
		rest = strings.TrimPrefix(rest, "– ")
	default:
		return name
	}
	if rest = strings.TrimSpace(rest); rest == "" {
		return name
	}
	return rest
}

// grapes reads "100% Riesling", "Cabernet Sauvignon 60%, Merlot 40%" or
// "Grenache/Syrah".
func grapes(s string) []cellar.Varietal {
	var out []cellar.Varietal
	for _, g := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '/' }) {
		v := cellar.Varietal{}
		var words []string
		for _, f := range strings.Fields(g) {
			if p, ok := strings.CutSuffix(f, "%"); ok {
				if n, err := strconv.ParseFloat(strings.ReplaceAll(p, ",", "."), 64); err == nil && n > 0 && n <= 100 {
					v.Percent = n
					continue
				}
			}
			words = append(words, f)
		}
		if v.Grape = strings.Join(words, " "); v.Grape != "" {
			out = append(out, v)
		}
	}
	return out
}

// The category words Cellarion's importer knows, in German, English and
// French, folded. A style word wins; the colour is kept beside it.
var (
	styleWords = map[string]cellar.Style{}
	colourWord = map[string]cellar.Colour{}
)

func init() {
	for st, ws := range map[cellar.Style][]string{
		cellar.StyleSparkling: {"schaumwein", "sekt", "perlwein", "crémant", "champagner", "spumante", "prosecco",
			"cava", "sparkling", "champagne", "effervescent", "pétillant", "mousseux"},
		cellar.StyleDessert: {"süßwein", "dessertwein", "edelsüß", "süß", "eiswein", "beerenauslese",
			"trockenbeerenauslese", "sweet", "dessert", "liquoreux", "moelleux"},
		cellar.StyleFortified: {"likörwein", "portwein", "sherry", "madeira", "marsala", "fortified", "port",
			"porto", "xérès"},
		cellar.StyleSpirit: {"spirituose", "schnaps", "weinbrand", "obstbrand", "likör", "wodka", "grappa", "spiritueux", "spirits"},
		cellar.StyleOther:  {"bier", "bière", "beer"},
	} {
		for _, w := range ws {
			styleWords[fold(w)] = st
		}
	}
	for c, ws := range map[cellar.Colour][]string{
		cellar.ColourRose:  {"rosé", "roséwein", "weißherbst", "rotling"},
		cellar.ColourWhite: {"weiß", "weißwein", "white", "blanc", "blanche"},
		cellar.ColourRed:   {"rot", "rotwein", "red", "rouge"},
	} {
		for _, w := range ws {
			colourWord[fold(w)] = c
		}
	}
}

var stylePriority = []cellar.Style{cellar.StyleSpirit, cellar.StyleOther, cellar.StyleSparkling, cellar.StyleFortified, cellar.StyleDessert}

// parseCategory reads a category such as "Rot" or "Sparkling Rosé". ok is
// false when it has no word decant knows.
func parseCategory(s string) (c cellar.Colour, st cellar.Style, ok bool) {
	found := map[cellar.Style]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		w = fold(w)
		if x, hit := styleWords[w]; hit {
			found[x] = true
		}
		if x, hit := colourWord[w]; hit && c == "" { // the first colour named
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

// formatCategory writes the English words parseCategory reads. ok is false
// for what it can't say: orange wine, sake and unknown styles.
func formatCategory(c cellar.Colour, s cellar.Style) (string, bool) {
	colour := map[cellar.Colour]string{cellar.ColourRed: "Red", cellar.ColourWhite: "White", cellar.ColourRose: "Rosé"}[c]
	switch s {
	case "", cellar.StyleStill:
		return colour, colour != "" || c == ""
	case cellar.StyleSparkling:
		return strings.TrimSpace("Sparkling " + colour), c != cellar.ColourOrange
	case cellar.StyleDessert:
		return strings.TrimSpace("Sweet " + colour), c != cellar.ColourOrange
	case cellar.StyleFortified:
		return strings.TrimSpace("Fortified " + colour), c != cellar.ColourOrange
	case cellar.StyleSpirit:
		return "Spirits", true
	}
	return "", false
}

// Encode implements [codec.Codec]. It writes "macave-import.csv", one line
// for each wine, size, place, price and date added, with the wine's drunk
// bottles counted on its first line of that size. Columns kept from an
// export that the header lacks are written after it.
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
	type line struct {
		rec            []string
		held, consumed int
		price, value   *cellar.Money
	}
	var lines []*line
	var extra []string // columns kept from an export, written after Header
	byKey := map[string]*line{}
	first := map[string]*line{} // a wine's first line, by wine and size

	for _, b := range c.Bottles() {
		w := c.Wine(b.WineID)
		rec := make([]string, len(Header))
		set := func(name, v string) { rec[col[name]] = v }
		set("Name", w.Name)
		cat, ok := formatCategory(w.Colour, w.Style)
		if !ok {
			lost.Add("orange wines, sake and other styles the app's categories don't name", w.ID)
		}
		if cat == "" {
			cat = w.Extras[Name+":Category"]
		}
		set("Category", cat)
		if w.Vintage != cellar.UnknownVintage {
			set("Vintage", w.Vintage.String())
		}
		o := w.Origin
		set("Country", o.Country)
		set("Region", o.Region)
		set("Sub-Region", o.Subregion)
		set("Appellation", o.Appellation)
		if p := c.Producer(w.ProducerID); p != nil {
			set("Winery", p.Name)
		}
		set("Capacity", litres(b.SizeML))
		if r := ownRating(w); r != nil {
			set("Score (/5)", decimal(r.Score/r.Max*5, 2))
		}
		if w.ABV != 0 {
			set("Alcohol content", decimal(w.ABV, 2))
		}
		set("Grape Varieties", formatGrapes(w.Varietals))
		set("Comment", w.Notes)
		for _, k := range kept {
			set(k, w.Extras[Name+":"+k])
		}
		var price *cellar.Money
		if b.InCellar() {
			set("Location", strings.Join(b.Location.Path, " / "))
			if b.Location.Grid != nil {
				lost.Add("rack positions (the app's location is one text)", b.ID)
			}
		}
		if p := b.Purchase; p != nil {
			price = p.Price
			if p.Date != nil || p.Source != "" || p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
				lost.Add("purchase dates, shops and other purchase details", b.ID)
			}
		}
		set("Purchase price", amount(price))
		set("Added on", formatDate(b.AddedOn))
		for _, k := range slices.Sorted(maps.Keys(b.Extras)) {
			v := b.Extras[k]
			if h, ok := strings.CutPrefix(k, Name+":"); ok {
				if _, known := col[h]; !known {
					col[h] = len(Header) + len(extra)
					extra = append(extra, h)
				}
				for len(rec) <= col[h] {
					rec = append(rec, "")
				}
				rec[col[h]] = v
			}
		}
		set("Market value", amount(w.MarketValue))
		cur := vocab.Currency(price)
		if cur == "" {
			cur = vocab.Currency(w.MarketValue)
		}
		if price != nil && w.MarketValue != nil && price.Currency != w.MarketValue.Currency {
			lost.Add("market values in a currency other than the price's", w.ID)
		}
		set("Currency", cur)

		if !b.InCellar() {
			r := b.Removal
			if r.Reason != cellar.RemovalDrunk || r.Date != nil || r.Note != "" || r.Recipient != "" || r.Revenue != nil {
				lost.Add("how and when bottles left (the app counts them as consumed)", b.ID)
			}
		}
		if len(b.Tastings) > 0 || b.Notes != "" {
			lost.Add("tastings and bottle notes", b.ID)
		}
		if len(b.Tags) > 0 {
			lost.Add("tags", b.ID)
		}

		wineSize := b.WineID + "\x00" + rec[col["Capacity"]]
		var l *line
		if b.InCellar() {
			key := strings.Join(rec, "\x00")
			if l = byKey[key]; l == nil {
				l = &line{rec: rec, price: price, value: w.MarketValue}
				byKey[key] = l
				lines = append(lines, l)
			}
			l.held++
		} else if l = first[wineSize]; l == nil {
			l = &line{rec: rec, value: w.MarketValue}
			lines = append(lines, l)
		}
		if first[wineSize] == nil {
			first[wineSize] = l
		}
		if !b.InCellar() {
			l.consumed++ // l is the wine's first line of this size
		}
	}
	for _, w := range c.Wines() {
		if len(c.BottlesOf(w.ID)) == 0 {
			lost.Add("wines with no bottles", w.ID)
		}
		o := w.Origin
		if o.Vineyard != "" || o.Designation != "" || o.Classification != "" {
			lost.Add("vineyards, designations and classifications", w.ID)
		}
		if w.DrinkWindow != nil || w.PeakWindow != nil {
			lost.Add("drinking windows", w.ID)
		}
		n := 0
		for _, r := range w.Ratings {
			if r.Source == "me" && r.Max > 0 {
				n++
			}
		}
		if len(w.Ratings) > n || n > 1 {
			lost.Add("ratings other than one of your own", w.ID)
		}
	}

	wr := tabular.NewWriterSep(append(append([]string(nil), Header...), extra...), false, ';')
	for _, l := range lines {
		rec := append(l.rec, make([]string, len(Header)+len(extra)-len(l.rec))...)
		rec[col["Quantity"]] = strconv.Itoa(l.held)
		rec[col["Consumed"]] = strconv.Itoa(l.consumed)
		rec[col["Purchase price total"]] = amount(times(l.price, l.held))
		rec[col["Market value total"]] = amount(times(l.value, l.held))
		for i, v := range rec {
			if v == "" {
				rec[i] = "-"
			}
		}
		wr.Write(rec)
	}
	data, err := wr.Bytes()
	if err != nil {
		return nil, nil, err
	}
	lost.Report(rep)
	return []codec.File{{Name: "macave-import.csv", Data: data}}, rep, nil
}

// ownRating is the wine's first rating of your own.
func ownRating(w *cellar.Wine) *cellar.Rating {
	for i, r := range w.Ratings {
		if r.Source == "me" && r.Max > 0 {
			return &w.Ratings[i]
		}
	}
	return nil
}

func times(m *cellar.Money, n int) *cellar.Money {
	if m == nil || n == 0 {
		return nil
	}
	t := *m
	t.Minor *= int64(n)
	return &t
}

// amount writes money with a decimal comma: "48,50".
func amount(m *cellar.Money) string {
	return strings.Replace(vocab.Amount(m), ".", ",", 1)
}

// decimal writes f with at most places decimals and a decimal comma.
func decimal(f float64, places int) string {
	return strings.Replace(strconv.FormatFloat(math.Round(f*math.Pow10(places))/math.Pow10(places), 'f', -1, 64), ".", ",", 1)
}

// litres writes a size as the app does: "0,75", "1,5".
func litres(ml int) string { return decimal(float64(ml)/1000, 3) }

func formatDate(d *cellar.Date) string {
	if d == nil {
		return ""
	}
	return fmt.Sprintf("%02d-%02d-%04d", d.Day, d.Month, d.Year)
}

// formatGrapes writes "Cabernet Sauvignon 60%, Merlot 40%".
func formatGrapes(vs []cellar.Varietal) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = v.Grape
		if v.Percent > 0 {
			parts[i] += " " + strconv.FormatFloat(v.Percent, 'f', -1, 64) + "%"
		}
	}
	return strings.Join(parts, ", ")
}
