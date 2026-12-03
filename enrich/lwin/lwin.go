// Package lwin matches wines against the LWIN database, Liv-ex's free list
// of wine identifiers, and fills in what it knows.
//
// LWIN-7 identifies a wine regardless of vintage; LWIN-11 adds the vintage.
// The database is published by Liv-ex under CC BY 4.0. decant doesn't ship
// it: download it from https://www.liv-ex.com/lwin/ and pass the file to
// [LoadFile]. Data derived from it should credit "LWIN © Liv-ex, CC BY 4.0".
//
// LWIN covers fine wine best; everyday wines often aren't in it. Matching
// is deliberately cautious: a wine is matched only when the producer and
// name agree well and no other candidate comes close.
package lwin

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/internal/xlsx"
)

// Attribution is the credit LWIN's licence asks for.
const Attribution = "LWIN © Liv-ex, CC BY 4.0"

// Record is one live wine from the LWIN database.
type Record struct {
	LWIN           string // LWIN-7
	DisplayName    string
	Producer       string // title and name, e.g. "Château Margaux"
	Wine           string
	Country        string
	Region         string
	SubRegion      string
	Site           string
	Colour         string // Red, White, Rose, Mixed
	Type           string // Wine, Fortified Wine, Spirit, …
	SubType        string // Still, Sparkling, Port, …
	Designation    string // AOP, AVA, DOCG, …
	Classification string
	FirstVintage   int
	FinalVintage   int
}

// DB is a loaded, indexed LWIN database.
type DB struct {
	records []*Record
	byToken map[string][]*Record // producer token -> records
}

// Len reports how many live records the database holds.
func (db *DB) Len() int { return len(db.records) }

var required = []string{"LWIN", "STATUS", "DISPLAY_NAME", "PRODUCER_TITLE", "PRODUCER_NAME", "WINE", "COUNTRY",
	"REGION", "SUB_REGION", "SITE", "COLOUR", "TYPE", "SUB_TYPE", "DESIGNATION", "CLASSIFICATION",
	"FIRST_VINTAGE", "FINAL_VINTAGE"}

// LoadFile reads the LWIN database from Liv-ex's XLSX download.
func LoadFile(path string) (*DB, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return Load(f, fi.Size())
}

// Load reads the LWIN database from an XLSX file. Only records with STATUS
// "Live" are kept.
func Load(r io.ReaderAt, size int64) (*DB, error) {
	db := &DB{byToken: map[string][]*Record{}}
	var idx map[string]int
	err := xlsx.Rows(r, size, func(row []string) error {
		if idx == nil {
			idx = map[string]int{}
			for i, h := range row {
				idx[strings.TrimSpace(h)] = i
			}
			for _, c := range required {
				if _, ok := idx[c]; !ok {
					return fmt.Errorf("lwin: column %s missing; is this the LWIN database?", c)
				}
			}
			return nil
		}
		get := func(col string) string {
			i := idx[col]
			if i >= len(row) {
				return ""
			}
			v := strings.TrimSpace(row[i])
			if v == "NA" {
				return ""
			}
			return v
		}
		if get("STATUS") != "Live" {
			return nil
		}
		rec := &Record{
			LWIN:           strings.TrimSuffix(get("LWIN"), ".0"),
			DisplayName:    get("DISPLAY_NAME"),
			Producer:       strings.TrimSpace(get("PRODUCER_TITLE") + " " + get("PRODUCER_NAME")),
			Wine:           get("WINE"),
			Country:        get("COUNTRY"),
			Region:         get("REGION"),
			SubRegion:      get("SUB_REGION"),
			Site:           get("SITE"),
			Colour:         get("COLOUR"),
			Type:           get("TYPE"),
			SubType:        get("SUB_TYPE"),
			Designation:    get("DESIGNATION"),
			Classification: get("CLASSIFICATION"),
			FirstVintage:   year(get("FIRST_VINTAGE")),
			FinalVintage:   year(get("FINAL_VINTAGE")),
		}
		if len(rec.LWIN) != 7 {
			return nil
		}
		db.add(rec)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if idx == nil {
		return nil, errors.New("lwin: empty file")
	}
	return db, nil
}

func year(s string) int {
	n, err := strconv.Atoi(strings.TrimSuffix(s, ".0"))
	if err != nil {
		return 0
	}
	return n
}

// New builds a DB from records, for tests and for callers with their own
// copy of the data.
func New(records []Record) *DB {
	db := &DB{byToken: map[string][]*Record{}}
	for i := range records {
		db.add(&records[i])
	}
	return db
}

func (db *DB) add(r *Record) {
	db.records = append(db.records, r)
	seen := map[string]bool{}
	for _, t := range producerTokens(r.Producer) {
		if !seen[t] {
			db.byToken[t] = append(db.byToken[t], r)
			seen[t] = true
		}
	}
}

// producerStop are words that say what kind of business a producer is
// rather than which one: "Château", "Bodegas", "Winery".
var producerStop = set("chateau", "domaine", "domaines", "bodegas", "bodega", "azienda", "agricola", "cantina",
	"cantine", "winery", "vineyards", "vineyard", "cellars", "cellar", "family", "estate", "estates", "wines",
	"wine", "maison", "weingut", "tenuta", "the", "de", "du", "des", "la", "le", "les", "and", "et", "fils",
	"company", "co", "spa", "sa", "srl", "st", "saint", "ste", "sainte", "di", "del", "della", "dei", "vina",
	"vinos", "vinhos", "quinta", "cave", "caves", "clos", "mas", "castello", "fattoria", "weinbau", "y", "e")

// nameStop are words too common in wine names to tell wines apart.
var nameStop = set("the", "de", "du", "des", "la", "le", "les", "di", "del", "della", "y", "e", "and", "et",
	"vineyard", "vineyards", "vigna", "vigneto", "vina", "wine", "estate", "cuvee", "red", "white", "rouge", "blanc", "rosso", "bianco", "tinto", "branco")

func set(words ...string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words {
		m[w] = true
	}
	return m
}

// synonyms map spellings that mean the same thing to one token.
var synonyms = map[string]string{"porto": "port", "rosado": "rose", "rosato": "rose"}

func tokens(s string, stop map[string]bool) []string {
	var out []string
	for _, t := range strings.Fields(cellar.FoldName(s)) {
		if v, ok := synonyms[t]; ok {
			t = v
		}
		if !stop[t] {
			out = append(out, t)
		}
	}
	return out
}

func producerTokens(s string) []string { return tokens(s, producerStop) }

// dice is the Dice coefficient of two token lists treated as sets.
func dice(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	as, bs := set(a...), set(b...)
	common := 0
	for t := range as {
		if bs[t] {
			common++
		}
	}
	return 2 * float64(common) / float64(len(as)+len(bs))
}

// Candidate is a possible match and its score from 0 to 1.
type Candidate struct {
	*Record
	Score float64
}

// Thresholds for accepting a match.
const (
	MinScore  = 0.75 // the best candidate must score at least this
	MinMargin = 0.10 // and beat the runner-up by at least this
)

// Candidates returns the records that could be w, best first. producer is
// the wine's producer name.
func (db *DB) Candidates(producer string, w *cellar.Wine) []Candidate {
	pt := producerTokens(producer)
	if len(pt) == 0 {
		return nil
	}
	seen := map[*Record]bool{}
	var out []Candidate
	for _, t := range pt {
		for _, r := range db.byToken[t] {
			if seen[r] {
				continue
			}
			seen[r] = true
			if c, ok := score(pt, producer, w, r); ok {
				out = append(out, c)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].LWIN < out[j].LWIN
	})
	return out
}

func score(pt []string, producer string, w *cellar.Wine, r *Record) (Candidate, bool) {
	ps := dice(pt, producerTokens(r.Producer))
	// 0.6 accepts "Mario Rossi" for "Rossi" (0.67) but not "River Bend
	// Crossing" for "River Winery" (0.5).
	if ps < 0.6 {
		return Candidate{}, false
	}
	// Producers that share only part of a name ("Harbour Grove", "The Grove")
	// are often on different continents.
	if w.Origin.Country != "" && r.Country != "" && cellar.FoldName(w.Origin.Country) != cellar.FoldName(r.Country) {
		return Candidate{}, false
	}
	// Compare names with the producer's words removed from both sides,
	// since apps and LWIN differ about whether the name repeats them.
	drop := set(pt...)
	for _, t := range producerTokens(r.Producer) {
		drop[t] = true
	}
	strip := func(s string) []string {
		var out []string
		for _, t := range tokens(s, nameStop) {
			if !drop[t] {
				out = append(out, t)
			}
		}
		return out
	}
	ours := strip(w.Name)
	theirs := set(strip(r.Wine + " " + r.SubRegion + " " + r.Site + " " + r.Region)...)
	theirsShort := strip(r.Wine)
	ns, ok := nameScore(ours, theirs, theirsShort)
	if !ok {
		return Candidate{}, false
	}
	s := 0.35*ps + 0.65*ns
	// Colour and style disagreements are strong evidence against.
	if c := colour(r.Colour); c != "" && w.Colour != "" && c != w.Colour {
		s -= 0.3
	}
	if (r.SubType == "Sparkling") != (w.Style == cellar.StyleSparkling) && w.Style != "" {
		s -= 0.2
	}
	if y, ok := w.Vintage.Year(); ok {
		// LWIN's first and final vintages, when given, bound the wine's life.
		if (r.FirstVintage != 0 && y < r.FirstVintage) || (r.FinalVintage != 0 && y > r.FinalVintage) {
			return Candidate{}, false
		}
	}
	return Candidate{Record: r, Score: s}, true
}

// soft are words that may be missing from LWIN's name without making it a
// different wine: grapes (LWIN often leaves them out of a named cuvée) and
// "brut". They count against a candidate only when LWIN's name uses words
// of the same kind that differ, i.e. a different grape.
var soft = set("cabernet", "sauvignon", "pinot", "noir", "chardonnay", "riesling", "merlot", "syrah", "shiraz",
	"zinfandel", "grenache", "garnacha", "malbec", "tempranillo", "sangiovese", "nebbiolo", "blanc", "gris", "grigio",
	"franc", "meunier", "chenin", "gamay", "viognier", "carignan", "semillon", "mourvedre", "barbera", "petite",
	"verdot", "albarino", "gruner", "veltliner", "gewurztraminer", "meritage", "blend", "claret", "brut")

// nameScore compares our name's tokens with a record's. ok is false when
// our name has a distinctive word the record doesn't explain, which keeps a
// named cuvée or single-vineyard wine from matching the producer's generic
// bottling. Soft words (grapes, "brut") only count when the record names a
// grape too, and then at least half of ours must match.
func nameScore(ours []string, theirs map[string]bool, theirsShort []string) (float64, bool) {
	if len(ours) == 0 && len(theirsShort) == 0 {
		return 1, true // both are the producer's eponymous wine
	}
	theirsSoft := false
	for t := range theirs {
		if soft[t] {
			theirsSoft = true
		}
	}
	softCounted, softCovered := 0, 0
	for t := range set(ours...) {
		switch {
		case !soft[t]:
			if !theirs[t] {
				return 0, false
			}
		case theirsSoft:
			softCounted++
			if theirs[t] {
				softCovered++
			}
		}
	}
	if softCounted > 0 && 2*softCovered < softCounted {
		return 0, false
	}
	recall := 1.0
	if softCounted > 0 {
		recall = (1 + float64(softCovered)/float64(softCounted)) / 2
	}
	// Precision: how much of LWIN's own wine name we have. A shorter
	// record name that we fully contain beats a longer one we only overlap.
	precision := 1.0
	if len(theirsShort) > 0 {
		have := set(ours...)
		n := 0
		for t := range set(theirsShort...) {
			if have[t] {
				n++
			}
		}
		precision = float64(n) / float64(len(set(theirsShort...)))
	}
	return 2 * recall * precision / (recall + precision + 1e-9), true
}

func colour(s string) cellar.Colour {
	switch strings.ToLower(s) {
	case "red":
		return cellar.ColourRed
	case "white":
		return cellar.ColourWhite
	case "rose":
		return cellar.ColourRose
	}
	return ""
}

// Match returns the record w confidently matches, if any.
func (db *DB) Match(producer string, w *cellar.Wine) (Candidate, bool) {
	cs := db.Candidates(producer, w)
	if len(cs) == 0 || cs[0].Score < MinScore {
		return Candidate{}, false
	}
	if len(cs) > 1 && cs[0].Score-cs[1].Score < MinMargin {
		return Candidate{}, false
	}
	return cs[0], true
}

// Proposal is a suggested change to one wine.
type Proposal struct {
	WineID  string
	Match   Candidate
	LWIN    string   // LWIN-11 for a vintage wine, LWIN-7 otherwise
	Changes []string // human-readable, e.g. "region: Bordeaux"
	apply   func(w *cellar.Wine)
}

// Propose matches every wine in c that doesn't already have an LWIN and
// describes what applying the match would change. It changes nothing.
func (db *DB) Propose(c *cellar.Cellar) []Proposal {
	var out []Proposal
	for _, w := range c.Wines() {
		if w.ExternalIDs["lwin"] != "" {
			continue
		}
		producer := ""
		if p := c.Producer(w.ProducerID); p != nil {
			producer = p.Name
		}
		m, ok := db.Match(producer, w)
		if !ok {
			continue
		}
		p := Proposal{WineID: w.ID, Match: m, LWIN: m.LWIN}
		if y, ok := w.Vintage.Year(); ok {
			p.LWIN = fmt.Sprintf("%s%04d", m.LWIN, y)
		}
		p.Changes = append(p.Changes, "lwin: "+p.LWIN)
		var setters []func(*cellar.Wine)
		fill := func(name string, get func(*cellar.Wine) *string, val string) {
			if val != "" && *get(w) == "" {
				p.Changes = append(p.Changes, name+": "+val)
				setters = append(setters, func(x *cellar.Wine) { *get(x) = val })
			}
		}
		fill("country", func(x *cellar.Wine) *string { return &x.Origin.Country }, m.Country)
		fill("region", func(x *cellar.Wine) *string { return &x.Origin.Region }, m.Region)
		fill("subregion", func(x *cellar.Wine) *string { return &x.Origin.Subregion }, m.SubRegion)
		fill("vineyard", func(x *cellar.Wine) *string { return &x.Origin.Vineyard }, m.Site)
		fill("classification", func(x *cellar.Wine) *string { return &x.Origin.Classification }, m.Classification)
		if c := colour(m.Colour); c != "" && w.Colour == "" {
			p.Changes = append(p.Changes, "colour: "+string(c))
			setters = append(setters, func(x *cellar.Wine) { x.Colour = c })
		}
		if s := style(m.Record); s != "" && w.Style == "" {
			p.Changes = append(p.Changes, "style: "+string(s))
			setters = append(setters, func(x *cellar.Wine) { x.Style = s })
		}
		lwin := p.LWIN
		p.apply = func(x *cellar.Wine) {
			if x.ExternalIDs == nil {
				x.ExternalIDs = map[string]string{}
			}
			x.ExternalIDs["lwin"] = lwin
			for _, set := range setters {
				set(x)
			}
		}
		out = append(out, p)
	}
	return out
}

func style(r *Record) cellar.Style {
	switch {
	case r.SubType == "Sparkling":
		return cellar.StyleSparkling
	case r.Type == "Fortified Wine":
		return cellar.StyleFortified
	case r.Type == "Spirit":
		return cellar.StyleSpirit
	case r.SubType == "Sake":
		return cellar.StyleSake
	case r.Type == "Wine" && r.SubType == "Still":
		return cellar.StyleStill
	}
	return ""
}

// Apply makes the proposed changes to c's wines.
func Apply(c *cellar.Cellar, proposals []Proposal) error {
	for _, p := range proposals {
		w := c.Wine(p.WineID)
		if w == nil {
			return fmt.Errorf("lwin: wine %s no longer exists", p.WineID)
		}
		p.apply(w)
	}
	return c.Validate()
}
