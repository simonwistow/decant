package lwin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/internal/codectest"
	"github.com/simonwistow/decant/internal/xlsx/xlsxtest"
)

// records are invented, but their shapes copy real LWIN entries, including
// the near misses that matching must reject.
var records = []Record{
	{LWIN: "1000001", Producer: "Domaine Exemple", Wine: "Riesling", Country: "France", Region: "Alsace", Colour: "White", Type: "Wine", SubType: "Still"},
	{LWIN: "1000002", Producer: "Domaine Exemple", Wine: "Riesling Grand Cru", Country: "France", Region: "Alsace", SubRegion: "Schlossberg", Colour: "White", Type: "Wine", SubType: "Still", Classification: "Grand Cru"},
	{LWIN: "1000003", Producer: "Coastal Ridge", Wine: "Pinot Noir", Country: "United States", Region: "California", SubRegion: "Russian River Valley", Colour: "Red", Type: "Wine", SubType: "Still"},
	{LWIN: "1000004", Producer: "Coastal Ridge", Wine: "Bobcat Ridge Pinot Noir", Country: "United States", Region: "California", SubRegion: "Sonoma Coast", Colour: "Red", Type: "Wine", SubType: "Still"},
	{LWIN: "1000005", Producer: "Bollicine", Wine: "Il", Country: "Italy", Region: "Piedmont", SubRegion: "Moscato d'Asti", Colour: "White", Type: "Wine", SubType: "Sparkling"},
	{LWIN: "1000006", Producer: "The Grove", Wine: "Pinot Grigio", Country: "Australia", Region: "South Australia", SubRegion: "Adelaide Hills", Colour: "White", Type: "Wine", SubType: "Still"},
	{LWIN: "1000007", Producer: "River Winery", Wine: "Riesling", Country: "United States", Region: "Washington", Colour: "White", Type: "Wine", SubType: "Still"},
	{LWIN: "1000008", Producer: "Granite Hill", Wine: "Cellar Selection Meritage", Country: "United States", Region: "California", Colour: "Red", Type: "Wine", SubType: "Still"},
	{LWIN: "1000009", Producer: "Rossi", Wine: "Barbera d'Alba", Country: "Italy", Region: "Piedmont", Site: "Santa Chiara", Colour: "Red", Type: "Wine", SubType: "Still"},
	{LWIN: "1000010", Producer: "Chateau Fictif", Wine: "Pomerol", Country: "France", Region: "Bordeaux", Colour: "Red", Type: "Wine", SubType: "Still", FirstVintage: 2000},
	{LWIN: "1000012", Producer: "Weingut Doppelt", Wine: "Riesling", Country: "Germany", Region: "Mosel", Site: "Sonnenuhr", Colour: "White", Type: "Wine", SubType: "Still"},
	{LWIN: "1000013", Producer: "Weingut Doppelt", Wine: "Riesling", Country: "Germany", Region: "Mosel", Site: "Himmelreich", Colour: "White", Type: "Wine", SubType: "Still"},
	{LWIN: "1000011", Producer: "Porto Velho", Wine: "Fine Tawny Port", Country: "Portugal", Region: "Douro", Type: "Fortified Wine", SubType: "Port"},
}

func wine(name string, v cellar.Vintage, country string, c cellar.Colour) *cellar.Wine {
	return &cellar.Wine{Name: name, Vintage: v, Colour: c, Origin: cellar.Origin{Country: country}}
}

func TestMatch(t *testing.T) {
	db := New(records)
	cases := []struct {
		producer string
		w        *cellar.Wine
		want     string // "" = no match
	}{
		// Matches.
		{"Domaine Exemple", wine("Riesling", 2018, "France", cellar.ColourWhite), "1000001"},
		{"Coastal Ridge Winery", wine("Bobcat Ridge Vineyard Pinot Noir", 2019, "United States", cellar.ColourRed), "1000004"},
		{"Mario Rossi", wine("Rossi Vigna Santa Chiara Barbera d’Alba", 2018, "Italy", ""), "1000009"},
		{"Château Fictif", wine("Pomerol", 2019, "", ""), "1000010"},
		{"Porto Velho", wine("Fine Tawny Porto", cellar.NonVintage, "", ""), "1000011"},
		// Single-vineyard or named cuvée must not match the generic wine.
		{"Coastal Ridge", wine("Heron Creek Pinot Noir", 2016, "United States", cellar.ColourRed), ""},
		{"Coastal Ridge", wine("The Captain Pinot Noir", 2016, "United States", cellar.ColourRed), ""},
		// A different appellation's wine with the same cuvée word.
		{"Bollicine", wine("Il Frizzante", cellar.NonVintage, "Italy", ""), ""},
		// A shared word in the producer name, on another continent.
		{"Harbour Grove", wine("Pinot Grigio", 2017, "United States", ""), ""},
		// A shared word in the producer name, too little agreement.
		{"River Bend Crossing", wine("Riesling", 2013, "United States", ""), ""},
		// LWIN names a blend; ours names a grape.
		{"Granite Hill", wine("Cellar Selection Pinot Noir", 2018, "United States", cellar.ColourRed), ""},
		// Wrong colour.
		{"Domaine Exemple", wine("Riesling", 2018, "France", cellar.ColourRed), ""},
		// Vintage before the wine existed.
		{"Chateau Fictif", wine("Pomerol", 1990, "France", ""), ""},
		// Two records fit equally well: too ambiguous to pick one.
		{"Weingut Doppelt", wine("Riesling", 2020, "Germany", ""), ""},
		// …but naming the site settles it.
		{"Weingut Doppelt", wine("Himmelreich Riesling", 2020, "Germany", ""), "1000013"},
		// Unknown producer.
		{"Nobody", wine("Riesling", 2018, "", ""), ""},
	}
	for _, c := range cases {
		m, ok := db.Match(c.producer, c.w)
		got := ""
		if ok {
			got = m.LWIN
		}
		if got != c.want {
			cs := db.Candidates(c.producer, c.w)
			t.Errorf("%s %s: matched %q; want %q (candidates %v)", c.producer, c.w.Name, got, c.want, describe(cs))
		}
	}
}

func describe(cs []Candidate) string {
	var parts []string
	for _, c := range cs {
		parts = append(parts, fmt.Sprintf("%s=%.2f", c.LWIN, c.Score))
	}
	return strings.Join(parts, ", ")
}

func TestProposeAndApply(t *testing.T) {
	db := New(records)
	c := cellar.New()
	p, _ := c.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
	w, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Riesling", Vintage: 2018})
	nv, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Riesling", Vintage: cellar.NonVintage})
	done, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Riesling", Vintage: 2019, ExternalIDs: map[string]string{"lwin": "9999999"}})
	before := codectest.JSON(t, c)

	ps := db.Propose(c)
	if len(ps) != 2 {
		t.Fatalf("proposals = %d; want 2 (the wine with an LWIN is skipped)", len(ps))
	}
	if !bytes.Equal(before, codectest.JSON(t, c)) {
		t.Fatal("Propose changed the cellar")
	}
	if ps[0].LWIN != "10000012018" || ps[1].LWIN != "1000001" {
		t.Errorf("LWINs %s %s; want LWIN-11 for the vintage, LWIN-7 for NV", ps[0].LWIN, ps[1].LWIN)
	}
	if strings.Join(ps[0].Changes, "; ") != "lwin: 10000012018; country: France; region: Alsace; colour: white; style: still" {
		t.Errorf("changes = %q", ps[0].Changes)
	}
	if err := Apply(c, ps); err != nil {
		t.Fatal(err)
	}
	if got := c.Wine(w.ID); got.ExternalIDs["lwin"] != "10000012018" || got.Origin.Region != "Alsace" || got.Colour != cellar.ColourWhite {
		t.Errorf("applied = %+v", got)
	}
	if c.Wine(nv.ID).ExternalIDs["lwin"] != "1000001" || c.Wine(done.ID).ExternalIDs["lwin"] != "9999999" {
		t.Error("NV or pre-existing LWIN wrong")
	}
	// Apply doesn't overwrite values the wine already had.
	c2 := cellar.New()
	p2, _ := c2.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
	w2, _ := c2.AddWine(cellar.Wine{ProducerID: p2.ID, Name: "Riesling", Vintage: 2018, Origin: cellar.Origin{Region: "Elsass"}})
	Apply(c2, db.Propose(c2))
	if c2.Wine(w2.ID).Origin.Region != "Elsass" {
		t.Error("existing region overwritten")
	}
}

func TestLoad(t *testing.T) {
	header := []string{"LWIN", "STATUS", "DISPLAY_NAME", "PRODUCER_TITLE", "PRODUCER_NAME", "WINE", "COUNTRY", "REGION",
		"SUB_REGION", "SITE", "PARCEL", "COLOUR", "TYPE", "SUB_TYPE", "DESIGNATION", "CLASSIFICATION", "VINTAGE_CONFIG",
		"FIRST_VINTAGE", "FINAL_VINTAGE", "DATE_ADDED", "DATE_UPDATED", "REFERENCE"}
	data := xlsxtest.Build([][]string{
		header,
		{"1000001.0", "Live", "Domaine Exemple, Riesling", "Domaine", "Exemple", "Riesling", "France", "Alsace", "NA", "NA", "NA", "White", "Wine", "Still", "AOP", "NA", "sequential", "NA", "NA", "40702.0", "45849.4", ""},
		{"1000002.0", "Deleted", "Gone", "NA", "Gone", "X", "France", "Alsace", "NA", "NA", "NA", "White", "Wine", "Still", "AOP", "NA", "sequential", "NA", "NA", "40702.0", "45849.4", ""},
		{"1000003.0", "Live", "Chateau Fictif, Pomerol", "Chateau", "Fictif", "Pomerol", "France", "Bordeaux", "NA", "NA", "NA", "Red", "Wine", "Still", "AOP", "NA", "sequential", "2000.0", "NA", "40702.0", "45849.4", ""},
	})
	db, err := Load(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if db.Len() != 2 {
		t.Fatalf("live records = %d; want 2", db.Len())
	}
	r := db.records[0]
	if r.LWIN != "1000001" || r.Producer != "Domaine Exemple" || r.SubRegion != "" || r.Classification != "" {
		t.Errorf("record = %+v", r)
	}
	if db.records[1].FirstVintage != 2000 {
		t.Errorf("first vintage = %d", db.records[1].FirstVintage)
	}
	bad := xlsxtest.Build([][]string{{"LWIN", "NAME"}})
	if _, err := Load(bytes.NewReader(bad), int64(len(bad))); err == nil || !strings.Contains(err.Error(), "STATUS") {
		t.Errorf("wrong columns: %v", err)
	}
}

// TestRealDatabase checks the real download. Cases from the real cellar
// that review found matching wrongly (or that must keep matching) live in
// data/lwin/regressions.json, which is git-ignored with the rest of data/
// because it names wines from a personal collection.
func TestRealDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("loading the real LWIN database takes several seconds")
	}
	db, err := LoadFile(codectest.RealData(t, "lwin/lwin-database.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	if db.Len() < 200000 {
		t.Errorf("only %d live records", db.Len())
	}
	raw, err := os.ReadFile(codectest.RealData(t, "lwin/regressions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Producer, Name, Country string
		Match                   bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		_, ok := db.Match(c.Producer, wine(c.Name, 2018, c.Country, ""))
		if ok != c.Match {
			t.Errorf("%s %s: matched %v; want %v", c.Producer, c.Name, ok, c.Match)
		}
	}
}
