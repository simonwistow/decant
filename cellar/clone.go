package cellar

import (
	"maps"
	"slices"
)

// The Add methods store deep copies, so that a caller reusing a template
// value (for example adding six bottles from one Bottle) never ends up with
// entities that share slices, maps or pointers.

func ptrClone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (p Producer) clone() Producer {
	p.Aliases = slices.Clone(p.Aliases)
	p.ExternalIDs = maps.Clone(p.ExternalIDs)
	p.Extras = maps.Clone(p.Extras)
	return p
}

func (r Rating) clone() Rating {
	r.Date = ptrClone(r.Date)
	return r
}

func (w Wine) clone() Wine {
	w.Varietals = slices.Clone(w.Varietals)
	w.DrinkWindow = ptrClone(w.DrinkWindow)
	w.PeakWindow = ptrClone(w.PeakWindow)
	w.MarketValue = ptrClone(w.MarketValue)
	if w.Ratings != nil {
		rs := make([]Rating, len(w.Ratings))
		for i, r := range w.Ratings {
			rs[i] = r.clone()
		}
		w.Ratings = rs
	}
	w.ExternalIDs = maps.Clone(w.ExternalIDs)
	w.Extras = maps.Clone(w.Extras)
	return w
}

func (b Bottle) clone() Bottle {
	b.Location.Path = slices.Clone(b.Location.Path)
	b.Location.Grid = ptrClone(b.Location.Grid)
	if b.Purchase != nil {
		p := *b.Purchase
		p.Date = ptrClone(p.Date)
		p.DeliveryDate = ptrClone(p.DeliveryDate)
		p.Price = ptrClone(p.Price)
		b.Purchase = &p
	}
	b.AddedOn = ptrClone(b.AddedOn)
	if b.Removal != nil {
		r := *b.Removal
		r.Date = ptrClone(r.Date)
		r.Revenue = ptrClone(r.Revenue)
		b.Removal = &r
	}
	if b.Tastings != nil {
		ts := make([]Tasting, len(b.Tastings))
		for i, t := range b.Tastings {
			t.Date = ptrClone(t.Date)
			if t.Rating != nil {
				r := t.Rating.clone()
				t.Rating = &r
			}
			ts[i] = t
		}
		b.Tastings = ts
	}
	b.Tags = slices.Clone(b.Tags)
	b.ExternalIDs = maps.Clone(b.ExternalIDs)
	b.Extras = maps.Clone(b.Extras)
	return b
}
