// Package ploc reads and writes the files of Ploc, a French cellar app.
//
// Ploc exports a set of ";"-separated files, joined on each wine's IdVin (a
// GUID written in mixed case): Vins.csv, one row per wine with its stock;
// Caves.csv, one row per slot of each storage unit (empty slots included);
// Achats-Consos.csv, one row per purchase or consumption; and Producteurs.csv,
// an address book decant leaves alone. Users rename the files, so each is
// recognised by its columns. Ploc documents none of this: the layout comes
// from Cellarion (github.com/jagduvi1/Cellarion, AGPL-3.0; facts only),
// whose tests hold rows trimmed from a real English export. The French
// column names Cellarion also accepts are its guesses, and decant accepts
// them too. Ploc's import is assumed to take the same files.
//
// Vins.csv: Wine name; Vintage; Color (Red, White, Rosé, Sparkling, Sweet,
// Fortified); Stock; Stock (en cave); Producer; Country; Region;
// Appellation; Grapes ("80% Cabernet Sauvignon,20% Merlot"); Bottle format
// (Bottle, Magnum, …); Classification; Cuvee; Degree of alcohol; Reference;
// Tags; Apogee ("2025/2029"); Service temperature; Estimate (today's value);
// Note (the owner's score, on a scale the file doesn't give: decant takes
// the file's highest score, up to 5, 20 or 100, as the scale); Comments;
// IdVin; IdContact; IdDocument; IdDocumentCouverture.
//
// Caves.csv: Name (the storage unit); Row; Column; Wine name; Vintage; IdVin.
//
// Achats-Consos.csv: Date; Wine name; Vintage; Purchase (bottles bought);
// Consumption (bottles drunk); Unit price; Selling price; Currency (a symbol
// such as "£", or a code); Opportunity; Vendor; Comments; IdContact; IdVin.
// Dates such as "12/03/2024" are day first unless a date in the file can
// only be read month first; ISO dates and Unix seconds are read too.
//
// A wine's Stock is its bottles still in the cellar, each placed in one of
// the wine's slots in turn; every bottle consumed in the history is a
// bottle that has left. Purchases go to bottles oldest first, consumed ones
// first. A consumption with a selling price is a sale.
//
// Encode writes the same three files. Ploc keeps a bottle size per wine, so
// a wine held in two sizes becomes two Ploc wines.
package ploc

import (
	"crypto/sha256"
	"fmt"
	"math"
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
const Name = "ploc"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindWines   = "wines"   // Vins.csv
	KindCellars = "cellars" // Caves.csv
	KindHistory = "history" // Achats-Consos.csv
)

// Headers Encode writes, as Ploc's English export has them.
var (
	WinesHeader = []string{"Wine name", "Vintage", "Color", "Stock", "Stock (en cave)", "Producer", "Country",
		"Region", "Appellation", "Grapes", "Bottle format", "Classification", "Cuvee", "Degree of alcohol",
		"Reference", "Tags", "Apogee", "Service temperature", "Estimate", "Note", "Comments", "IdVin",
		"IdContact", "IdDocument", "IdDocumentCouverture"}
	CellarsHeader = []string{"Name", "Row", "Column", "Wine name", "Vintage", "IdVin"}
	HistoryHeader = []string{"Date", "Wine name", "Vintage", "Purchase", "Consumption", "Unit price",
		"Selling price", "Currency", "Opportunity", "Vendor", "Comments", "IdContact", "IdVin"}
)

// aliases lists each column's names, English first.
var aliases = map[string][]string{
	"name":     {"Wine name", "Nom du vin", "Vin"},
	"vintage":  {"Vintage", "Millésime", "Millesime"},
	"colour":   {"Color", "Colour", "Couleur"},
	"stock":    {"Stock"},
	"producer": {"Producer", "Producteur", "Domaine"},
	"country":  {"Country", "Pays"},
	"region":   {"Region", "Région"},
	"app":      {"Appellation"},
	"grapes":   {"Grapes", "Cépages", "Cepages", "Cépage"},
	"format":   {"Bottle format", "Format", "Contenant"},
	"class":    {"Classification", "Classement"},
	"cuvee":    {"Cuvee", "Cuvée"},
	"abv":      {"Degree of alcohol", "Degré d'alcool"},
	"tags":     {"Tags"},
	"apogee":   {"Apogee", "Apogée"},
	"estimate": {"Estimate", "Estimation", "Valeur"},
	"note":     {"Note", "Notation"},
	"comments": {"Comments", "Commentaires", "Commentaire"},
	"id":       {"IdVin"},
	"unit":     {"Name", "Nom", "Cave"},
	"row":      {"Row", "Ligne"},
	"column":   {"Column", "Colonne"},
	"date":     {"Date"},
	"bought":   {"Purchase", "Achat", "Achats"},
	"drunk":    {"Consumption", "Conso", "Consos"},
	"price":    {"Unit price", "Prix unitaire", "Prix"},
	"sold":     {"Selling price", "Prix de vente"},
	"currency": {"Currency", "Devise"},
	"occasion": {"Opportunity", "Occasion"},
	"vendor":   {"Vendor", "Fournisseur", "Vendeur"},
}

func has(header []string, field string) bool {
	for _, a := range aliases[field] {
		if tabular.HasAll(header, a) {
			return true
		}
	}
	return false
}

// kind tells Ploc's files apart by their columns.
func kind(header []string) string {
	if !has(header, "id") {
		return ""
	}
	switch {
	case has(header, "row") && has(header, "column"):
		return KindCellars
	case has(header, "bought") && has(header, "drunk"):
		return KindHistory
	case has(header, "stock") && has(header, "name"):
		return KindWines
	}
	return ""
}

func init() { codec.Register(Codec{}) }

// Codec is the Ploc codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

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

// row reads one of Ploc's rows by field.
type row struct{ r *tabular.Row }

func (x row) get(field string) string {
	for _, a := range aliases[field] {
		if v := x.r.Get(a); v != "" {
			return v
		}
	}
	return ""
}

func (x row) id() string { return strings.ToLower(x.get("id")) }

type slot struct {
	unit     string
	row, col int
}

// move is one line of the history.
type move struct {
	date           string // raw; parsed once the file's day order is known
	bought, drunk  int
	price, selling string
	currency       string
	occasion       string
	vendor         string
	comments       string
	file           string
	line           int
}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	rep := &codec.Report{}
	var wines []*tabular.Table
	slots := map[string][]slot{}
	moves := map[string][]move{}
	var dates []string
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("ploc: %w", err)
		}
		k := kind(t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("ploc: %s: not a Ploc file", f.Name)
		}
		if k == KindWines {
			wines = append(wines, t)
			continue
		}
		for r := range t.Rows() {
			x := row{r}
			switch k {
			case KindCellars:
				id := x.id()
				rw, e1 := strconv.Atoi(x.get("row"))
				cl, e2 := strconv.Atoi(x.get("column"))
				if id == "" { // an empty slot
					continue
				}
				if e1 != nil || e2 != nil {
					r.Warnf(rep, "Row", "slot %q, %q unreadable; ignored", x.get("row"), x.get("column"))
					continue
				}
				slots[id] = append(slots[id], slot{unit: x.get("unit"), row: rw, col: cl})
			case KindHistory:
				m := move{date: x.get("date"), price: x.get("price"), selling: x.get("sold"), currency: x.get("currency"),
					occasion: x.get("occasion"), vendor: x.get("vendor"), comments: x.get("comments"), file: f.Name, line: r.Line}
				m.bought, _ = strconv.Atoi(x.get("bought"))
				m.drunk, _ = strconv.Atoi(x.get("drunk"))
				moves[x.id()] = append(moves[x.id()], m)
				dates = append(dates, m.date)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("ploc: %w", err)
		}
	}
	if len(wines) == 0 {
		return nil, nil, fmt.Errorf("ploc: the wines file (Vins.csv) is needed: the others only hold places and history")
	}
	d := dateReader(dates)

	b := build.New()
	seen := map[string]bool{}
	for _, t := range wines {
		scale := ratingScale(t)
		for r := range t.Rows() {
			if err := decodeWine(b, rep, row{r}, scale, slots, moves, d, seen); err != nil {
				return nil, nil, fmt.Errorf("ploc: %s:%d: %w", t.Name, r.Line, err)
			}
		}
		if err := t.Err(); err != nil {
			return nil, nil, fmt.Errorf("ploc: %w", err)
		}
	}
	var unmatched []string
	for id := range moves {
		if !seen[id] {
			unmatched = append(unmatched, id)
		}
	}
	if len(unmatched) > 0 {
		rep.Warnf("", 0, "IdVin", "%d wines in the history aren't in the wines file; their history is ignored", len(unmatched))
	}
	return b.Cellar(), rep, nil
}

// ratingScale reads the whole wines file first: the highest score sets the
// scale. A file needs to be read twice for it, which is cheap.
func ratingScale(t *tabular.Table) float64 {
	top := 0.0
	for r := range t.Rows() {
		if f, err := strconv.ParseFloat(vocab.LocaleAmount(row{r}.get("note")), 64); err == nil && f > top {
			top = f
		}
	}
	switch {
	case top == 0:
		return 0
	case top <= 5:
		return 5
	case top <= 20:
		return 20
	}
	return 100
}

func decodeWine(b *build.Builder, rep *codec.Report, x row, scale float64, slots map[string][]slot,
	moves map[string][]move, d func(string) (*cellar.Date, bool), seen map[string]bool) error {
	warn := func(field, format string, args ...any) { x.r.Warnf(rep, field, format, args...) }
	name, producer := strings.TrimSpace(x.get("name")), x.get("producer")
	if name == "" && producer == "" {
		warn("Wine name", "wine with no name or producer skipped")
		return nil
	}
	if name == "" {
		name = producer
	}
	id := x.id()
	seen[id] = true
	pid, err := b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return err
	}
	v := cellar.UnknownVintage
	if s := x.get("vintage"); s != "" {
		if v, err = cellar.ParseVintage(s); err != nil {
			warn("Vintage", "%v; treated as unknown", err)
		}
	}
	w := cellar.Wine{
		ProducerID: pid,
		Name:       name,
		Vintage:    v,
		Origin: cellar.Origin{Country: vocab.Country(x.get("country")), Region: x.get("region"),
			Appellation: x.get("app"), Classification: x.get("class"), Designation: x.get("cuvee")},
		Varietals:   grapes(x.get("grapes")),
		ABV:         vocab.Percent(x.get("abv")),
		DrinkWindow: apogee(x.get("apogee")),
		Notes:       x.get("comments"),
	}
	if id != "" {
		w.ExternalIDs = map[string]string{Name: x.get("id")}
	}
	if s := x.get("colour"); s != "" {
		var ok bool
		if w.Colour, w.Style, ok = parseColour(s); !ok {
			warn("Color", "unrecognised colour %q kept as an extra", s)
			w.Extras = map[string]string{Name + ":Color": s}
		}
	}
	if m := vocab.Money(vocab.LocaleAmount(x.get("estimate")), "", func(string, ...any) {}); m != nil {
		w.MarketValue = m
	}
	if s := x.get("note"); s != "" && scale > 0 {
		if f, err := strconv.ParseFloat(vocab.LocaleAmount(s), 64); err == nil && f > 0 {
			w.Ratings = []cellar.Rating{{Source: "me", Score: f, Max: scale}}
		}
	}
	x.r.Skip("Stock (en cave)", "IdContact", "IdDocument", "IdDocumentCouverture")
	tags := splitTags(x.get("tags"))
	size := bottleSize(x.get("format"), warn)
	stock := 0
	if s := x.get("stock"); s != "" {
		if stock, err = strconv.Atoi(s); err != nil || stock < 0 {
			warn("Stock", "invalid stock %q; using 0", s)
			stock = 0
		}
	}
	w.Extras = tabular.Extras(w.Extras, Name, x.r.Unused())
	// One wine in two sizes is two Ploc wines, and one decant wine.
	wid, err := b.Wine(b.WineKey(producer, name, v), w, nil)
	if err != nil {
		return err
	}

	// The history: purchases oldest first, given to drunk bottles first.
	var buys []*cellar.Purchase
	type gone struct {
		date     *cellar.Date
		occasion string
		comments string
		revenue  *cellar.Money
	}
	var drunk []gone
	for _, m := range moves[id] {
		date, ok := d(m.date)
		if !ok {
			rep.Warnf(m.file, m.line, "Date", "unrecognised date %q ignored", m.date)
		}
		cur := currency(m.currency)
		for range max(m.bought, 0) {
			p := &cellar.Purchase{Date: date, Source: m.vendor,
				Price: vocab.Money(vocab.LocaleAmount(m.price), cur, func(string, ...any) {})}
			buys = append(buys, p)
		}
		for range max(m.drunk, 0) {
			drunk = append(drunk, gone{date: date, occasion: m.occasion, comments: m.comments,
				revenue: vocab.Money(vocab.LocaleAmount(m.selling), cur, func(string, ...any) {})})
		}
	}
	sort.SliceStable(buys, func(i, j int) bool { return before(buys[i].Date, buys[j].Date) })
	sort.SliceStable(drunk, func(i, j int) bool { return before(drunk[i].date, drunk[j].date) })
	next := func() *cellar.Purchase {
		if len(buys) == 0 {
			return nil
		}
		p := buys[0]
		buys = buys[1:]
		if p.Date == nil && p.Price == nil && p.Source == "" {
			return nil
		}
		return p
	}
	for _, g := range drunk {
		bt := cellar.Bottle{WineID: wid, SizeML: size, Tags: tags, Purchase: next(),
			Removal: &cellar.Removal{Reason: cellar.RemovalDrunk, Date: g.date, Note: g.occasion}}
		if g.revenue != nil {
			bt.Removal.Reason, bt.Removal.Revenue = cellar.RemovalSold, g.revenue
		}
		if g.comments != "" {
			bt.Tastings = []cellar.Tasting{{Date: g.date, Note: g.comments}}
		}
		if _, err := b.Bottles(bt, 1); err != nil {
			return err
		}
	}
	// The wines file says how many are left; the history only dates them.
	if len(buys) > stock {
		buys = buys[len(buys)-stock:]
	}
	places := slots[id]
	if len(places) > stock {
		warn("Stock", "%d slots for %d bottles; the extra slots are ignored", len(places), stock)
	}
	for i := range stock {
		bt := cellar.Bottle{WineID: wid, SizeML: size, Tags: tags, Purchase: next()}
		if i < len(places) {
			s := places[i]
			bt.Location = cellar.Location{Path: []string{s.unit}, Grid: &cellar.Grid{Row: s.row, Column: s.col}}
		}
		if _, err := b.Bottles(bt, 1); err != nil {
			return err
		}
	}
	return nil
}

func before(a, b *cellar.Date) bool {
	switch {
	case a == nil:
		return b != nil
	case b == nil:
		return false
	}
	return a.String() < b.String()
}

// grapes reads "80% Cabernet Sauvignon,18% Merlot" or "Chardonnay, Pinot Noir".
func grapes(s string) []cellar.Varietal {
	var out []cellar.Varietal
	for _, g := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		g = strings.TrimSpace(g)
		v := cellar.Varietal{Grape: g}
		if pct, rest, ok := strings.Cut(g, "%"); ok {
			if f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(pct), ",", "."), 64); err == nil && f > 0 && f <= 100 {
				v = cellar.Varietal{Grape: strings.TrimSpace(rest), Percent: f}
			}
		}
		if v.Grape != "" {
			out = append(out, v)
		}
	}
	return out
}

// apogee reads "2025/2029", "2025-2029" or one year.
func apogee(s string) *cellar.YearRange {
	var years []int
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
		if y := vocab.Year(f); y != 0 {
			years = append(years, y)
		}
	}
	switch {
	case len(years) == 0:
		return nil
	case len(years) == 1 || years[1] < years[0]:
		return &cellar.YearRange{From: years[0]}
	}
	return &cellar.YearRange{From: years[0], Until: years[1]}
}

func splitTags(s string) []string {
	var out []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

var colours = map[string]struct {
	c cellar.Colour
	s cellar.Style
}{
	"red": {cellar.ColourRed, cellar.StyleStill}, "rouge": {cellar.ColourRed, cellar.StyleStill},
	"white": {cellar.ColourWhite, cellar.StyleStill}, "blanc": {cellar.ColourWhite, cellar.StyleStill},
	"rose":      {cellar.ColourRose, cellar.StyleStill},
	"sparkling": {"", cellar.StyleSparkling}, "effervescent": {"", cellar.StyleSparkling},
	"petillant": {"", cellar.StyleSparkling},
	"sweet":     {"", cellar.StyleDessert}, "liquoreux": {"", cellar.StyleDessert}, "moelleux": {"", cellar.StyleDessert},
	"fortified": {"", cellar.StyleFortified}, "fortifie": {"", cellar.StyleFortified}, "mute": {"", cellar.StyleFortified},
}

func parseColour(s string) (cellar.Colour, cellar.Style, bool) {
	c, ok := colours[cellar.FoldName(s)]
	return c.c, c.s, ok
}

// formatColour writes Ploc's colour; ok is false when Ploc can't hold it.
func formatColour(c cellar.Colour, s cellar.Style) (string, bool) {
	plain := c == "" || c == cellar.ColourWhite
	switch s {
	case cellar.StyleSparkling:
		return "Sparkling", plain
	case cellar.StyleDessert:
		return "Sweet", plain
	case cellar.StyleFortified:
		return "Fortified", plain
	case "", cellar.StyleStill:
		switch c {
		case cellar.ColourRed:
			return "Red", true
		case cellar.ColourWhite:
			return "White", true
		case cellar.ColourRose:
			return "Rosé", true
		case "":
			return "", true
		}
	}
	return "", false
}

// Bottle formats. Ploc's export shows Bottle and Magnum; the other names
// are guesses.
var formats = map[string]int{
	"bottle": cellar.Standard, "bouteille": cellar.Standard,
	"magnum": cellar.Magnum,
	"half":   cellar.Half, "half bottle": cellar.Half, "demi": cellar.Half, "demi bouteille": cellar.Half,
	"jeroboam": cellar.Jeroboam, "double magnum": cellar.Jeroboam,
	"rehoboam":   cellar.Rehoboam,
	"mathusalem": cellar.Imperial, "methuselah": cellar.Imperial, "imperial": cellar.Imperial, "imperiale": cellar.Imperial,
	"salmanazar": cellar.Salmanazar,
}

var formatNames = map[int]string{
	cellar.Standard: "Bottle", cellar.Magnum: "Magnum", cellar.Half: "Half", cellar.Jeroboam: "Jeroboam",
	cellar.Rehoboam: "Rehoboam", cellar.Imperial: "Methuselah", cellar.Salmanazar: "Salmanazar",
}

func bottleSize(s string, warn func(field, format string, args ...any)) int {
	if s == "" {
		return cellar.Standard
	}
	if ml, ok := formats[cellar.FoldName(s)]; ok {
		return ml
	}
	ml, err := cellar.ParseSize(s)
	if err != nil {
		warn("Bottle format", "unrecognised format %q; using 750ml", s)
		return cellar.Standard
	}
	return ml
}

var symbols = map[string]string{"$": "USD", "us$": "USD", "€": "EUR", "£": "GBP", "kr": "SEK", "fr.": "CHF",
	"¥": "JPY", "ca$": "CAD", "a$": "AUD"}

var symbolOf = map[string]string{"EUR": "€", "GBP": "£", "USD": "$"}

func currency(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 3 && strings.ToUpper(s) != strings.ToLower(s) {
		return strings.ToUpper(s)
	}
	return symbols[strings.ToLower(s)]
}

// dateReader reads the history's dates. Slashed dates are day first unless
// one of them can only be month first.
func dateReader(samples []string) func(string) (*cellar.Date, bool) {
	dayFirst := true
	for _, s := range samples {
		a, b, _, ok := parts(s)
		if !ok {
			continue
		}
		if a > 12 && b <= 12 {
			break
		}
		if b > 12 && a <= 12 {
			dayFirst = false
			break
		}
	}
	return func(s string) (*cellar.Date, bool) {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, true
		}
		if len(s) >= 9 && len(s) <= 11 && strings.Trim(s, "0123456789") == "" {
			n, _ := strconv.ParseInt(s, 10, 64)
			t := time.Unix(n, 0).UTC()
			return &cellar.Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}, true
		}
		if d, err := cellar.ParseDate(s); err == nil {
			return &d, true
		}
		a, b, y, ok := parts(s)
		if !ok {
			return nil, false
		}
		day, month := a, b
		if a <= 12 && (b > 12 || !dayFirst) {
			day, month = b, a
		}
		d := cellar.Date{Year: y, Month: time.Month(month), Day: day}
		if month < 1 || month > 12 || day < 1 || day > 31 || y < 1900 || y > 2200 {
			return nil, false
		}
		return &d, true
	}
}

// parts splits "12/03/2024" (or with - or .) into its numbers; a two-digit
// year is in 1970 to 2069.
func parts(s string) (a, b, year int, ok bool) {
	f := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool { return r == '/' || r == '-' || r == '.' })
	if len(f) != 3 || len(f[0]) > 2 || len(f[1]) > 2 {
		return 0, 0, 0, false
	}
	var err1, err2, err3 error
	a, err1 = strconv.Atoi(f[0])
	b, err2 = strconv.Atoi(f[1])
	year, err3 = strconv.Atoi(f[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	if len(f[2]) == 2 {
		if year < 70 {
			year += 2000
		} else {
			year += 1900
		}
	}
	return a, b, year, true
}

// Encode implements [codec.Codec]. It writes Vins.csv, Caves.csv and
// Achats-Consos.csv.
func (Codec) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}
	rep := &codec.Report{}
	lost := &codec.Losses{}
	col := func(h []string) map[string]int {
		m := map[string]int{}
		for i, n := range h {
			m[n] = i
		}
		return m
	}
	wc, cc, hc := col(WinesHeader), col(CellarsHeader), col(HistoryHeader)
	wines := tabular.NewWriterSep(WinesHeader, false, ';')
	cellars := tabular.NewWriterSep(CellarsHeader, false, ';')
	history := tabular.NewWriterSep(HistoryHeader, false, ';')

	scale := ratingsScale(c)
	for _, w := range c.Wines() {
		bottles := c.BottlesOf(w.ID)
		if len(bottles) == 0 {
			lost.Add("wines with no bottles", w.ID)
			continue
		}
		bySize := map[int][]*cellar.Bottle{}
		var sizes []int
		for _, b := range bottles {
			if bySize[b.SizeML] == nil {
				sizes = append(sizes, b.SizeML)
			}
			bySize[b.SizeML] = append(bySize[b.SizeML], b)
		}
		producer := ""
		if p := c.Producer(w.ProducerID); p != nil {
			producer = p.Name
		}
		for i, size := range sizes {
			id := w.ExternalIDs[Name]
			if id == "" || i > 0 {
				id = guid(w.ID, size)
			}
			rec := make([]string, len(WinesHeader))
			set := func(k, v string) { rec[wc[k]] = v }
			set("Wine name", w.Name)
			set("Vintage", w.Vintage.String())
			colour, ok := formatColour(w.Colour, w.Style)
			set("Color", colour)
			if !ok {
				lost.Add("colours and styles Ploc doesn't have", w.ID)
			}
			set("Producer", producer)
			set("Country", w.Origin.Country)
			set("Region", w.Origin.Region)
			set("Appellation", firstNonEmpty(w.Origin.Appellation, w.Origin.Subregion))
			set("Classification", w.Origin.Classification)
			set("Cuvee", w.Origin.Designation)
			set("Grapes", formatGrapes(w.Varietals))
			set("Degree of alcohol", vocab.FloatString(w.ABV))
			if d := w.DrinkWindow; d != nil {
				set("Apogee", strings.Trim(vocab.IntString(d.From)+"/"+vocab.IntString(d.Until), "/"))
			}
			if w.MarketValue != nil {
				set("Estimate", w.MarketValue.Amount())
			}
			set("Note", note(w, scale, lost))
			set("Comments", w.Notes)
			set("IdVin", id)
			name, ok := formatNames[size]
			if !ok {
				name = vocab.FormatSize(size)
				lost.Add("bottle sizes Ploc may not name", bySize[size][0].ID)
			}
			set("Bottle format", name)
			stock := 0
			var tags []string
			type buy struct{ date, price, cur, vendor string }
			buys := map[buy]int{}
			var buyOrder []buy
			type out struct{ date, sold, cur, occasion, comments string }
			outs := map[out]int{}
			var outOrder []out
			for _, b := range bySize[size] {
				for _, t := range b.Tags {
					if !contains(tags, t) {
						tags = append(tags, t)
					}
				}
				if p := b.Purchase; p != nil && (p.Date != nil || p.Price != nil || p.Source != "") {
					k := buy{date: formatDate(p.Date), price: vocab.Amount(p.Price), cur: symbol(vocab.Currency(p.Price)), vendor: p.Source}
					if buys[k] == 0 {
						buyOrder = append(buyOrder, k)
					}
					buys[k]++
					if p.Address != "" || p.OrderNumber != "" || p.Note != "" || p.DeliveryDate != nil {
						lost.Add("purchase addresses, order numbers, notes and delivery dates", b.ID)
					}
				}
				if r := b.Removal; r != nil {
					k := out{date: formatDate(r.Date), occasion: r.Note}
					if r.Revenue != nil {
						k.sold, k.cur = r.Revenue.Amount(), symbol(r.Revenue.Currency)
					}
					for _, t := range b.Tastings {
						k.comments = strings.TrimSpace(k.comments + " " + t.Note)
						if t.Rating != nil {
							lost.Add("ratings of single bottles", b.ID)
						}
					}
					if outs[k] == 0 {
						outOrder = append(outOrder, k)
					}
					outs[k]++
					if r.Reason != cellar.RemovalDrunk && r.Reason != cellar.RemovalSold && r.Reason != "" {
						lost.Add("removals other than drinking and selling (recorded as drunk)", b.ID)
					}
					if r.Recipient != "" {
						lost.Add("recipients", b.ID)
					}
					continue
				}
				stock++
				if len(b.Tastings) > 0 {
					lost.Add("tastings of bottles still held", b.ID)
				}
				if g := b.Location.Grid; g != nil && g.Row > 0 && g.Column > 0 && len(b.Location.Path) > 0 {
					crec := make([]string, len(CellarsHeader))
					crec[cc["Name"]] = strings.Join(b.Location.Path, " / ")
					crec[cc["Row"]], crec[cc["Column"]] = strconv.Itoa(g.Row), strconv.Itoa(g.Column)
					crec[cc["Wine name"]], crec[cc["Vintage"]], crec[cc["IdVin"]] = w.Name, w.Vintage.String(), id
					cellars.Write(crec)
					if g.Depth > 0 {
						lost.Add("rack depths", b.ID)
					}
				} else if !b.Location.IsZero() {
					lost.Add("locations without a row and column", b.ID)
				}
			}
			// Ploc's own columns decant kept, such as Reference, go back.
			for i, h := range WinesHeader {
				if v, ok := w.Extras[Name+":"+h]; ok && rec[i] == "" {
					rec[i] = v
				}
			}
			set("Stock", strconv.Itoa(stock))
			set("Stock (en cave)", strconv.Itoa(stock))
			set("Tags", strings.Join(tags, ", "))
			wines.Write(rec)
			hist := func(date string, bought, drunk int, price, sold, cur, occasion, vendor, comments string) {
				h := make([]string, len(HistoryHeader))
				h[hc["Date"]], h[hc["Wine name"]], h[hc["Vintage"]] = date, w.Name, w.Vintage.String()
				h[hc["Purchase"]], h[hc["Consumption"]] = strconv.Itoa(bought), strconv.Itoa(drunk)
				h[hc["Unit price"]], h[hc["Selling price"]], h[hc["Currency"]] = price, sold, cur
				h[hc["Opportunity"]], h[hc["Vendor"]], h[hc["Comments"]], h[hc["IdVin"]] = occasion, vendor, comments, id
				history.Write(h)
			}
			for _, k := range buyOrder {
				hist(k.date, buys[k], 0, k.price, "", k.cur, "", k.vendor, "")
			}
			for _, k := range outOrder {
				hist(k.date, 0, outs[k], "", k.sold, k.cur, k.occasion, "", k.comments)
			}
		}
		if w.Origin.Appellation != "" && w.Origin.Subregion != "" {
			lost.Add("subregions (Ploc has one of appellation and subregion)", w.ID)
		}
		if w.Origin.Vineyard != "" {
			lost.Add("vineyards", w.ID)
		}
		if w.PeakWindow != nil {
			lost.Add("peak windows", w.ID)
		}
		if w.MarketValue != nil && w.MarketValue.Currency != "" {
			lost.Add("the currency of market values", w.ID)
		}
	}
	var files []codec.File
	for _, f := range []struct {
		name string
		w    *tabular.Writer
	}{{"Vins.csv", wines}, {"Caves.csv", cellars}, {"Achats-Consos.csv", history}} {
		data, err := f.w.Bytes()
		if err != nil {
			return nil, nil, err
		}
		files = append(files, codec.File{Name: f.name, Data: data})
	}
	lost.Report(rep)
	return files, rep, nil
}

// ratingsScale is the scale Encode writes scores on: the one every rating
// of your own shares, or 100 when they differ.
func ratingsScale(c *cellar.Cellar) float64 {
	scale := 0.0
	for _, w := range c.Wines() {
		for _, r := range w.Ratings {
			if r.Source != "me" || r.Score <= 0 || r.Max <= 0 {
				continue
			}
			if scale == 0 {
				scale = r.Max
			} else if scale != r.Max {
				return 100
			}
		}
	}
	return scale
}

func note(w *cellar.Wine, scale float64, lost *codec.Losses) string {
	out := ""
	for _, r := range w.Ratings {
		if r.Source != "me" || r.Score <= 0 || r.Max <= 0 || out != "" {
			lost.Add("ratings other than your own", w.ID)
			continue
		}
		s := r.Score
		if r.Max != scale {
			s = math.Round(r.Score/r.Max*scale*10) / 10
			lost.Add("ratings on another scale (rescaled to "+strconv.Itoa(int(scale))+")", w.ID)
		}
		out = strconv.FormatFloat(s, 'f', -1, 64)
	}
	return out
}

func formatGrapes(vs []cellar.Varietal) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = v.Grape
		if v.Percent > 0 {
			parts[i] = strconv.FormatFloat(v.Percent, 'f', -1, 64) + "% " + v.Grape
		}
	}
	return strings.Join(parts, ",")
}

// formatDate writes day first, as Ploc's export does.
func formatDate(d *cellar.Date) string {
	if d == nil {
		return ""
	}
	return fmt.Sprintf("%02d/%02d/%04d", d.Day, int(d.Month), d.Year)
}

func symbol(cur string) string {
	if s, ok := symbolOf[cur]; ok {
		return s
	}
	return cur
}

// guid makes a stable IdVin for a wine in one size.
func guid(wineID string, size int) string {
	h := sha256.Sum256([]byte(wineID + "\x00" + strconv.Itoa(size)))
	return fmt.Sprintf("%X-%X-%X-%X-%X", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
