// Package build assembles a cellar from rows of an app export, where the
// same producer and wine repeat on many rows and nothing has a decant ID.
//
// IDs are assigned in sequence ("p0001", "w0001", "b0001"), so decoding the
// same files twice gives the same cellar.
package build

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/simonwistow/decant"
)

// Builder accumulates producers, wines and bottles.
type Builder struct {
	c          *decant.Cellar
	producers  map[string]string // folded name -> ID
	wines      map[string]string // caller's key -> ID
	np, nw, nb int
}

// New returns an empty Builder.
func New() *Builder {
	return &Builder{c: decant.New(), producers: map[string]string{}, wines: map[string]string{}}
}

// Cellar returns the cellar built so far.
func (b *Builder) Cellar() *decant.Cellar { return b.c }

// Fold reduces a name to a matching key: lower case, accents removed,
// punctuation and spacing collapsed. "Château d'Exemple" and "chateau
// d’yquem" fold to the same key.
func Fold(s string) string {
	var out strings.Builder
	space := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r): // combining accent
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && out.Len() > 0 {
				out.WriteByte(' ')
			}
			space = false
			out.WriteRune(r)
		default:
			space = true
		}
	}
	return out.String()
}

// Producer returns the ID of the producer with p's name, adding it if new.
// Empty fields of an existing producer are filled from p. An empty name
// returns "".
func (b *Builder) Producer(p decant.Producer) (string, error) {
	key := Fold(p.Name)
	if key == "" {
		return "", nil
	}
	if id, ok := b.producers[key]; ok {
		have := b.c.Producer(id)
		fill(&have.Country, p.Country)
		fill(&have.SortName, p.SortName)
		fill(&have.Website, p.Website)
		have.ExternalIDs = merge(have.ExternalIDs, p.ExternalIDs)
		have.Extras = merge(have.Extras, p.Extras)
		return id, nil
	}
	b.np++
	p.ID = fmt.Sprintf("p%04d", b.np)
	if _, err := b.c.AddProducer(p); err != nil {
		return "", err
	}
	b.producers[key] = p.ID
	return p.ID, nil
}

// WineKey is the usual identity of a wine in an app export: producer, name
// and vintage, folded.
func WineKey(producer, name string, v decant.Vintage) string {
	return Fold(producer) + "\x00" + Fold(name) + "\x00" + v.String()
}

// Wine returns the ID of the wine registered under key, adding w if the key
// is new. For an existing wine, empty fields are filled from w and
// conflicting values are left alone; conflict, if non-nil, is called with
// the field name for each disagreement.
func (b *Builder) Wine(key string, w decant.Wine, conflict func(field string)) (string, error) {
	if id, ok := b.wines[key]; ok {
		Fill(b.c.Wine(id), &w, conflict)
		return id, nil
	}
	b.nw++
	w.ID = fmt.Sprintf("w%04d", b.nw)
	if _, err := b.c.AddWine(w); err != nil {
		return "", err
	}
	b.wines[key] = w.ID
	return w.ID, nil
}

// LookupWine returns the ID registered under key, or "".
func (b *Builder) LookupWine(key string) string { return b.wines[key] }

// Bottles adds n copies of bt.
func (b *Builder) Bottles(bt decant.Bottle, n int) ([]*decant.Bottle, error) {
	out := make([]*decant.Bottle, 0, n)
	for range n {
		b.nb++
		bt.ID = fmt.Sprintf("b%04d", b.nb)
		added, err := b.c.AddBottle(bt)
		if err != nil {
			return nil, err
		}
		out = append(out, added)
	}
	return out, nil
}

// Fill copies src's fields into dst's empty ones. conflict, if non-nil, is
// called for each field where both are set and differ.
func Fill(dst, src *decant.Wine, conflict func(field string)) {
	str := func(name string, d *string, s string) {
		if *d == "" {
			*d = s
		} else if s != "" && s != *d && conflict != nil {
			conflict(name)
		}
	}
	str("colour", (*string)(&dst.Colour), string(src.Colour))
	str("style", (*string)(&dst.Style), string(src.Style))
	str("country", &dst.Origin.Country, src.Origin.Country)
	str("region", &dst.Origin.Region, src.Origin.Region)
	str("subregion", &dst.Origin.Subregion, src.Origin.Subregion)
	str("appellation", &dst.Origin.Appellation, src.Origin.Appellation)
	str("vineyard", &dst.Origin.Vineyard, src.Origin.Vineyard)
	str("designation", &dst.Origin.Designation, src.Origin.Designation)
	str("classification", &dst.Origin.Classification, src.Origin.Classification)
	str("notes", &dst.Notes, src.Notes)
	if dst.ABV == 0 {
		dst.ABV = src.ABV
	}
	if len(dst.Varietals) == 0 {
		dst.Varietals = src.Varietals
	}
	if dst.DrinkWindow == nil {
		dst.DrinkWindow = src.DrinkWindow
	}
	if dst.PeakWindow == nil {
		dst.PeakWindow = src.PeakWindow
	}
	if dst.MarketValue == nil {
		dst.MarketValue = src.MarketValue
	} else if src.MarketValue != nil && *src.MarketValue != *dst.MarketValue && conflict != nil {
		conflict("market value")
	}
	for _, r := range src.Ratings {
		if !hasRating(dst.Ratings, r) {
			dst.Ratings = append(dst.Ratings, r)
		}
	}
	dst.ExternalIDs = merge(dst.ExternalIDs, src.ExternalIDs)
	dst.Extras = merge(dst.Extras, src.Extras)
}

func fill(dst *string, src string) {
	if *dst == "" {
		*dst = src
	}
}

func merge(dst, src map[string]string) map[string]string {
	for k, v := range src {
		if dst == nil {
			dst = map[string]string{}
		}
		if _, ok := dst[k]; !ok {
			dst[k] = v
		}
	}
	return dst
}

// hasRating reports whether rs already holds r, so that a rating repeated on
// every row of an export is kept once.
func hasRating(rs []decant.Rating, r decant.Rating) bool {
	for _, x := range rs {
		if x.Source == r.Source && x.Score == r.Score && x.Max == r.Max && x.Label == r.Label && x.Note == r.Note {
			return true
		}
	}
	return false
}
