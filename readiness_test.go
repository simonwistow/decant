package decant

import "testing"

func TestReadinessIn(t *testing.T) {
	w := &YearRange{From: 2020, Until: 2030}
	p := &YearRange{From: 2024, Until: 2027}
	cases := []struct {
		window, peak *YearRange
		year         int
		want         Readiness
	}{
		{nil, nil, 2025, ReadinessUnknown},
		{&YearRange{}, nil, 2025, ReadinessUnknown},
		{w, nil, 2019, Hold},
		{w, nil, 2020, Ready},
		{w, nil, 2029, Ready},
		{w, nil, 2030, DrinkSoon},
		{w, nil, 2031, PastPrime},
		{w, p, 2023, Ready},
		{w, p, 2024, Peak},
		{w, p, 2027, Peak},
		{w, p, 2028, Ready},
		{w, p, 2031, PastPrime},
		{&YearRange{Until: 2030}, nil, 1990, Ready}, // open start
		{&YearRange{From: 2020}, nil, 2100, Ready},  // open end
		{nil, p, 2025, Peak},                        // only a peak window
		{nil, p, 2030, PastPrime},
	}
	for _, c := range cases {
		if got := ReadinessIn(c.window, c.peak, c.year); got != c.want {
			t.Errorf("ReadinessIn(%v, %v, %d) = %s; want %s", c.window, c.peak, c.year, got, c.want)
		}
	}
	if (&Wine{DrinkWindow: w}).Readiness(2031) != PastPrime {
		t.Error("Wine.Readiness")
	}
}

func TestVerticals(t *testing.T) {
	c := New()
	p, _ := c.AddProducer(Producer{Name: "Château Exemple"})
	q, _ := c.AddProducer(Producer{Name: "Other"})
	add := func(pid, name string, v Vintage, lwin string, inCellar bool) *Wine {
		w := Wine{ProducerID: pid, Name: name, Vintage: v}
		if lwin != "" {
			w.ExternalIDs = map[string]string{"lwin": lwin}
		}
		got, err := c.AddWine(w)
		if err != nil {
			t.Fatal(err)
		}
		b := Bottle{WineID: got.ID}
		if !inCellar {
			b.Removal = &Removal{}
		}
		c.AddBottle(b)
		return got
	}
	add(p.ID, "Grand Vin", 2015, "", true)
	add(p.ID, "grand vin", 2010, "", true) // folded name matches
	add(p.ID, "Grand Vin", 2016, "", false)
	add(p.ID, "Grand Vin", NonVintage, "", true) // NV doesn't count
	add(q.ID, "Cuvée A", 2018, "1234567", true)
	add(q.ID, "Cuvee A (renamed)", 2019, "12345672019", true) // same LWIN-7
	add(q.ID, "Single", 2020, "", true)

	vs := c.Verticals(true)
	if len(vs) != 2 {
		t.Fatalf("verticals = %d; want 2", len(vs))
	}
	if len(vs[0].Wines) != 2 || len(vs[1].Wines) != 2 {
		t.Errorf("sizes %d %d", len(vs[0].Wines), len(vs[1].Wines))
	}
	all := c.Verticals(false)
	var grand Vertical
	for _, v := range all {
		if FoldName(v.Name) == "grand vin" {
			grand = v
		}
	}
	if len(grand.Wines) != 3 || grand.Wines[0].Vintage != 2010 || grand.Wines[2].Vintage != 2016 {
		t.Errorf("including removed: %+v", grand.Wines)
	}
	if all[0].Name != "Grand Vin" {
		t.Errorf("largest vertical not first: %s", all[0].Name)
	}
}
