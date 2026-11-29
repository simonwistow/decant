package codec

// Losses tallies what an Encode couldn't carry over, per kind of data, so
// the Report says "tasting notes (12 affected)" once rather than twelve
// times.
type Losses struct {
	order []string
	ids   map[string]map[string]bool
}

// Add records that the entity with the given ID lost what.
func (l *Losses) Add(what, id string) {
	if l.ids == nil {
		l.ids = map[string]map[string]bool{}
	}
	if l.ids[what] == nil {
		l.ids[what] = map[string]bool{}
		l.order = append(l.order, what)
	}
	l.ids[what][id] = true
}

// Report adds one warning per kind of loss to rep, in the order first seen.
func (l *Losses) Report(rep *Report) {
	for _, what := range l.order {
		rep.Warnf("", 0, "", "not exported: %s (%d affected)", what, len(l.ids[what]))
	}
}
