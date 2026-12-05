// Package vivino reads Vivino's exports. Vivino has no import, so the
// codec can't write; Encode returns [codec.ErrNoEncode].
//
// Vivino offers two exports, neither documented by Vivino itself; the
// layouts here come from other apps' import guides and from open-source
// code that reads real files (docs/research/apps.md has the sources):
//
//   - "Export cellar" on vivino.com gives "Vivino cellar export.csv", with
//     bottle size, bin, location, tag and purchase columns;
//   - the account data export, a zip that Vivino e-mails, holds
//     full_wine_list.csv (every wine scanned or rated, with your rating,
//     review and Vivino's average), wishlisted.csv (the same, for the
//     wishlist), cellar.csv (wines with a "User cellar count") and
//     user_prices.csv.
//
// Wines are identified by the "Link to wine" URL, which carries Vivino's
// vintage ID, so the files join up. Bottles come from the cellar export
// when there is one, or else from cellar.csv's counts; the wine lists add
// details and ratings but no bottles. Your Vivino rating is kept as a
// rating out of 5 from "me", with your review as its note.
package vivino

import (
	"fmt"
	"math"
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
const Name = "vivino"

// File kinds, as reported in [codec.Match.Kind].
const (
	KindCellarExport = "cellar-export" // "Vivino cellar export.csv", from vivino.com's Export cellar
	KindCellar       = "cellar"        // cellar.csv in the account export
	KindWineList     = "wine-list"     // full_wine_list.csv or wishlisted.csv in the account export
	KindPrices       = "prices"        // user_prices.csv in the account export
)

func init() { codec.Register(Codec{}) }

// Codec is the Vivino codec.
type Codec struct{}

// Name implements [codec.Codec].
func (Codec) Name() string { return Name }

func kind(header []string) string {
	has := func(cols ...string) bool { return tabular.HasAll(header, cols...) }
	switch {
	case has("Winery", "Wine name", "Vintage", "Link to wine", "Bottle size", "Bin number", "Cellar Location"):
		return KindCellarExport
	case has("Winery", "Wine name", "Vintage", "Link to wine", "User cellar count"):
		return KindCellar
	case has("Winery", "Wine name", "Vintage", "Link to wine", "Scan date", "Your rating"):
		return KindWineList
	case has("Link to wine", "Vintage", "Wine price") && !has("Winery"):
		return KindPrices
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

// order is the order files are read in: bottles first, then the files
// that add to wines already seen.
var order = map[string]int{KindCellarExport: 0, KindCellar: 1, KindWineList: 2, KindPrices: 3}

// Decode implements [codec.Codec].
func (Codec) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("vivino: no files")
	}
	type input struct {
		t    *tabular.Table
		kind string
	}
	var inputs []input
	haveExport := false
	for _, f := range files {
		t, err := tabular.Read(f)
		if err != nil {
			return nil, nil, fmt.Errorf("vivino: %w", err)
		}
		k := kind(t.Header)
		if k == "" {
			return nil, nil, fmt.Errorf("vivino: %s: not a Vivino export", f.Name)
		}
		haveExport = haveExport || k == KindCellarExport
		inputs = append(inputs, input{t, k})
	}
	sort.SliceStable(inputs, func(i, j int) bool { return order[inputs[i].kind] < order[inputs[j].kind] })

	d := &decoder{b: build.New(), rep: &codec.Report{}}
	for _, in := range inputs {
		for r := range in.t.Rows() {
			var err error
			switch in.kind {
			case KindPrices:
				d.price(r)
				continue
			case KindCellarExport:
				err = d.exportRow(r)
			case KindCellar:
				err = d.cellarRow(r, !haveExport)
			case KindWineList:
				var wid string
				if wid, err = d.wine(r); err == nil {
					d.wineExtras(wid, r)
				}
			}
			if err != nil {
				return nil, nil, fmt.Errorf("vivino: %s:%d: %w", in.t.Name, r.Line, err)
			}
		}
		if err := in.t.Err(); err != nil {
			return nil, nil, fmt.Errorf("vivino: %w", err)
		}
	}
	return d.b.Cellar(), d.rep, nil
}

type decoder struct {
	b   *build.Builder
	rep *codec.Report
}

func (d *decoder) warn(r *tabular.Row, col string) func(string, ...any) {
	return func(format string, args ...any) { r.Warnf(d.rep, col, format, args...) }
}

// vintageID returns the ID at the end of a "Link to wine" URL, such as
// https://www.vivino.com/wines/160547630. Vivino links a vintage's page
// there, so the ID names a wine in one vintage, as decant's wines do.
func vintageID(link string) string {
	link = strings.TrimRight(strings.TrimSpace(link), "/")
	i := strings.LastIndexByte(link, '/')
	id := link[i+1:]
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return ""
	}
	return id
}

// nvSentinel is a vintage seen in a real full_wine_list.csv for which no
// year makes sense; it is taken, as a guess, to mean non-vintage.
const nvSentinel = "8888"

// wine reads the wine columns that every file but user_prices.csv has,
// with the ratings and notes of the wine lists, and returns the wine's ID.
func (d *decoder) wine(r *tabular.Row) (string, error) {
	producer := r.Get("Winery")
	name := r.Get("Wine name")
	var v cellar.Vintage
	if s := r.Get("Vintage"); s == nvSentinel {
		v = cellar.NonVintage
	} else {
		var err error
		if v, err = cellar.ParseVintage(s); err != nil {
			r.Warnf(d.rep, "Vintage", "%v; treated as unknown", err)
		}
	}
	pid, err := d.b.Producer(cellar.Producer{Name: producer})
	if err != nil {
		return "", err
	}
	colour, style := parseType(r.Get("Wine type"))
	w := cellar.Wine{
		ProducerID: pid,
		Name:       name,
		Vintage:    v,
		Colour:     colour,
		Style:      style,
		Origin: cellar.Origin{
			Country: vocab.Country(vocab.Clean(r.Get("Country"))),
			Region:  vocab.Clean(r.Get("Region")),
		},
		DrinkWindow: window(r.Get("Drinking Window")),
		MarketValue: d.money(r, "Wine price"),
		Notes:       r.Get("Personal Note"),
	}
	if w.Name == "" {
		w.Name = producer
	}
	if w.Name == "" {
		return "", fmt.Errorf("a row with neither wine name nor winery")
	}
	scanned := vocab.DatePtr(r.Get("Scan date"), d.warn(r, "Scan date"))
	if avg := rating(r.Get("Average rating")); avg > 0 {
		w.Ratings = append(w.Ratings, cellar.Rating{Source: "Vivino", Score: avg, Max: 5})
	}
	review := mention.ReplaceAllString(r.Get("Your review"), "@$1")
	if mine := rating(r.Get("Your rating")); mine > 0 || review != "" {
		w.Ratings = append(w.Ratings, cellar.Rating{Source: "me", Score: mine, Max: 5, Note: review, Date: scanned})
	}
	key := d.b.WineKey(producer, name, v)
	if id := vintageID(r.Get("Link to wine")); id != "" {
		key = "vivino:" + id
		w.ExternalIDs = map[string]string{"vivino-vintage": id}
	}
	return d.b.Wine(key, w, nil)
}

// wineExtras keeps the row's unread cells on the wine. Callers read their
// own columns first.
func (d *decoder) wineExtras(wid string, r *tabular.Row) {
	w := d.b.Cellar().Wine(wid)
	for k, v := range tabular.Extras(nil, Name, r.Unused()) {
		if w.Extras == nil {
			w.Extras = map[string]string{}
		}
		if _, ok := w.Extras[k]; !ok {
			w.Extras[k] = v
		}
	}
}

// mention matches Vivino's markup for a mention in a review,
// "@[1|649078|Name]", keeping the name.
var mention = regexp.MustCompile(`@\[\d+\|\d+\|([^\]]*)\]`)

func rating(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f <= 0 || f > 5 {
		return 0
	}
	return f
}

// window reads "2030 2040" (or "2030-2040").
func window(s string) *cellar.YearRange {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '-' || r == '–' })
	if len(f) != 2 {
		return nil
	}
	return vocab.Window(vocab.Year(f[0]), vocab.Year(f[1]))
}

// money reads Vivino's "BRL 116" or "USD 12.960000038146973", rounding to
// whole cents.
func (d *decoder) money(r *tabular.Row, col string) *cellar.Money {
	s := r.Get(col)
	if s == "" {
		return nil
	}
	cur, amount := "", s
	if f := strings.Fields(s); len(f) == 2 && len(f[0]) == 3 && strings.Trim(strings.ToUpper(f[0]), "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == "" {
		cur, amount = strings.ToUpper(f[0]), f[1]
	}
	if x, err := strconv.ParseFloat(amount, 64); err == nil && !math.IsInf(x, 0) && !math.IsNaN(x) {
		amount = strconv.FormatFloat(x, 'f', 2, 64)
	}
	return vocab.Money(amount, cur, d.warn(r, col))
}

func parseType(s string) (cellar.Colour, cellar.Style) {
	k := strings.ToLower(s)
	var c cellar.Colour
	switch {
	case strings.Contains(k, "red"):
		c = cellar.ColourRed
	case strings.Contains(k, "white"):
		c = cellar.ColourWhite
	case strings.Contains(k, "rosé"), strings.Contains(k, "rose"):
		c = cellar.ColourRose
	case strings.Contains(k, "orange"):
		c = cellar.ColourOrange
	}
	switch {
	case strings.Contains(k, "sparkling"):
		return c, cellar.StyleSparkling
	case strings.Contains(k, "dessert"):
		return c, cellar.StyleDessert
	case strings.Contains(k, "fortified"):
		return c, cellar.StyleFortified
	case c != "":
		return c, cellar.StyleStill
	}
	return c, ""
}

// cellarRow reads a row of cellar.csv. With bottles, its count becomes
// bottles; otherwise, when the cellar export supplies them, only the wine
// is read.
func (d *decoder) cellarRow(r *tabular.Row, bottles bool) error {
	wid, err := d.wine(r)
	if err != nil {
		return err
	}
	count := r.Get("User cellar count")
	d.wineExtras(wid, r)
	if !bottles {
		return nil
	}
	n := 0
	if count != "" {
		if n, err = strconv.Atoi(count); err != nil || n < 0 {
			r.Warnf(d.rep, "User cellar count", "invalid count %q; no bottles added", count)
			return nil
		}
	}
	_, err = d.b.Bottles(cellar.Bottle{WineID: wid, SizeML: cellar.Standard}, n)
	return err
}

// exportRow reads a row of the cellar export: one bottle, or as many as a
// count column says if there is one.
func (d *decoder) exportRow(r *tabular.Row) error {
	wid, err := d.wine(r)
	if err != nil {
		return err
	}
	b := cellar.Bottle{WineID: wid, SizeML: cellar.Standard, Notes: r.Get("Cellar note")}
	if s := r.Get("Bottle size"); s != "" {
		if ml, err := cellar.ParseSize(s); err == nil {
			b.SizeML = ml
		} else {
			r.Warnf(d.rep, "Bottle size", "%v; assumed 750ml", err)
		}
	}
	for _, col := range []string{"Cellar Location", "Bin number"} {
		if v := vocab.Clean(r.Get(col)); v != "" {
			b.Location.Path = append(b.Location.Path, v)
		}
	}
	if t := r.Get("Tag"); t != "" {
		for _, tag := range strings.Split(t, ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				b.Tags = append(b.Tags, tag)
			}
		}
	}
	p := cellar.Purchase{
		Date:   vocab.DatePtr(r.Get("Purchase Date"), d.warn(r, "Purchase Date")),
		Price:  vocab.Money(r.Get("Purchase Price"), r.Get("Purchase Price Currency"), d.warn(r, "Purchase Price")),
		Source: vocab.Clean(r.Get("Purchase Location")),
	}
	if p != (cellar.Purchase{}) {
		b.Purchase = &p
	}
	b.AddedOn = vocab.DatePtr(r.Get("Cellar Date"), d.warn(r, "Cellar Date"))
	n := 1
	for _, col := range []string{"Quantity", "Count", "User cellar count"} {
		if s := r.Get(col); s != "" {
			if n, err = strconv.Atoi(s); err != nil || n < 0 {
				r.Warnf(d.rep, col, "invalid count %q; using 1", s)
				n = 1
			}
			break
		}
	}
	b.Extras = tabular.Extras(nil, Name, r.Unused())
	_, err = d.b.Bottles(b, n)
	return err
}

// price reads a row of user_prices.csv. What its prices are (paid, or
// seen in a shop) isn't known, so each is kept as an extra on its wine,
// "vivino:user price".
func (d *decoder) price(r *tabular.Row) {
	id := vintageID(r.Get("Link to wine"))
	m := d.money(r, "Wine price")
	wid := d.b.LookupWine("vivino:" + id)
	if id == "" || m == nil {
		return
	}
	if wid == "" {
		r.Warnf(d.rep, "Link to wine", "price for a wine in no other file ignored")
		return
	}
	w := d.b.Cellar().Wine(wid)
	if w.Extras == nil {
		w.Extras = map[string]string{}
	}
	if _, dup := w.Extras["vivino:user price"]; !dup {
		w.Extras["vivino:user price"] = m.String()
	}
}

// Encode implements [codec.Codec]: Vivino has no import, so it always
// fails with [codec.ErrNoEncode].
func (Codec) Encode(*cellar.Cellar) ([]codec.File, *codec.Report, error) {
	return nil, nil, fmt.Errorf("%w: Vivino has no import; convert to the app you are moving to", codec.ErrNoEncode)
}
