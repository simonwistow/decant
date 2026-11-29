package decant

import (
	"sort"
	"strings"
)

// Vertical is a set of vintages of the same wine.
type Vertical struct {
	ProducerID string
	Name       string
	Wines      []*Wine // one per vintage, oldest first
}

// Verticals finds wines held in more than one vintage: the same producer
// and wine name (compared with [FoldName]), or the same LWIN-7 when both
// wines have an "lwin" external ID. Non-vintage and unknown-vintage wines
// don't count as vintages.
//
// With inCellar, only wines with a bottle still in the cellar count.
// Verticals are sorted by size, largest first, then by name.
func (c *Cellar) Verticals(inCellar bool) []Vertical {
	groups := map[string][]*Wine{}
	var order []string
	for _, w := range c.Wines() {
		if _, ok := w.Vintage.Year(); !ok {
			continue
		}
		if inCellar && !c.hasBottleInCellar(w.ID) {
			continue
		}
		key := ""
		if lwin := w.ExternalIDs["lwin"]; len(lwin) >= 7 {
			key = "lwin:" + lwin[:7]
		} else {
			producer := ""
			if p := c.Producer(w.ProducerID); p != nil {
				producer = p.Name
			}
			key = FoldName(producer) + "\x00" + FoldName(w.Name)
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], w)
	}
	var out []Vertical
	for _, key := range order {
		ws := groups[key]
		byYear := map[Vintage]*Wine{}
		for _, w := range ws {
			if _, dup := byYear[w.Vintage]; !dup {
				byYear[w.Vintage] = w
			}
		}
		if len(byYear) < 2 {
			continue
		}
		v := Vertical{ProducerID: ws[0].ProducerID, Name: ws[0].Name}
		for _, w := range byYear {
			v.Wines = append(v.Wines, w)
		}
		sort.Slice(v.Wines, func(i, j int) bool { return v.Wines[i].Vintage < v.Wines[j].Vintage })
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Wines) != len(out[j].Wines) {
			return len(out[i].Wines) > len(out[j].Wines)
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (c *Cellar) hasBottleInCellar(wineID string) bool {
	for _, b := range c.BottlesOf(wineID) {
		if b.InCellar() {
			return true
		}
	}
	return false
}
