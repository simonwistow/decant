package cellar

import "fmt"

// MergeResult counts what [Cellar.Merge] did.
type MergeResult struct {
	Producers, Wines, Bottles int // added
	SkippedBottles            int // already present
}

// Merge copies src's producers, wines and bottles into c, so that
// importing into a cellar that already has bottles adds to it rather than
// replacing it.
//
// Matching avoids duplicates:
//
//   - producers match by folded name ([FoldName])
//   - wines match by producer, folded name and vintage
//   - a bottle is skipped when it shares an external ID with a bottle
//     already in c (an InVintory bottle code, a CellarTracker barcode), so
//     re-importing the same export adds nothing
//
// Merged entities get new IDs in c. Matched producers and wines are left as
// they are. src is not modified.
func (c *Cellar) Merge(src *Cellar) (MergeResult, error) {
	var res MergeResult
	if err := src.Validate(); err != nil {
		return res, err
	}
	producers := map[string]string{} // folded name -> ID in c
	for _, p := range c.Producers() {
		producers[FoldName(p.Name)] = p.ID
	}
	producerName := func(cel *Cellar, id string) string {
		if p := cel.Producer(id); p != nil {
			return p.Name
		}
		return ""
	}
	wineKey := func(cel *Cellar, w *Wine) string {
		return FoldName(producerName(cel, w.ProducerID)) + "\x00" + FoldName(w.Name) + "\x00" + w.Vintage.String()
	}
	wines := map[string]string{}
	for _, w := range c.Wines() {
		wines[wineKey(c, w)] = w.ID
	}
	seen := map[string]bool{} // "system\x00id" of every bottle external ID in c
	for _, b := range c.Bottles() {
		for k, v := range b.ExternalIDs {
			seen[k+"\x00"+v] = true
		}
	}

	pmap := map[string]string{} // src producer ID -> c producer ID
	for _, p := range src.Producers() {
		key := FoldName(p.Name)
		if id, ok := producers[key]; ok {
			pmap[p.ID] = id
			continue
		}
		np := *p
		np.ID = ""
		added, err := c.AddProducer(np)
		if err != nil {
			return res, fmt.Errorf("merging producer %q: %w", p.Name, err)
		}
		producers[key] = added.ID
		pmap[p.ID] = added.ID
		res.Producers++
	}
	wmap := map[string]string{}
	for _, w := range src.Wines() {
		key := wineKey(src, w)
		if id, ok := wines[key]; ok {
			wmap[w.ID] = id
			continue
		}
		nw := *w
		nw.ID = ""
		nw.ProducerID = pmap[w.ProducerID]
		added, err := c.AddWine(nw)
		if err != nil {
			return res, fmt.Errorf("merging wine %q: %w", w.Name, err)
		}
		wines[key] = added.ID
		wmap[w.ID] = added.ID
		res.Wines++
	}
	for _, b := range src.Bottles() {
		dup := false
		for k, v := range b.ExternalIDs {
			if seen[k+"\x00"+v] {
				dup = true
			}
		}
		if dup {
			res.SkippedBottles++
			continue
		}
		nb := *b
		nb.ID = ""
		nb.WineID = wmap[b.WineID]
		if _, err := c.AddBottle(nb); err != nil {
			return res, fmt.Errorf("merging bottle %q: %w", b.ID, err)
		}
		for k, v := range b.ExternalIDs {
			seen[k+"\x00"+v] = true
		}
		res.Bottles++
	}
	return res, nil
}
