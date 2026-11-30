package cellar

import "testing"

func TestMerge(t *testing.T) {
	src := sample(t)
	dst := New()
	res, err := dst.Merge(src)
	if err != nil {
		t.Fatal(err)
	}
	if res != (MergeResult{Producers: 2, Wines: 2, Bottles: 5}) {
		t.Errorf("first merge = %+v", res)
	}
	// Merging again: producers and wines match; only the bottle with an
	// external ID is recognised as already present.
	res, err = dst.Merge(src)
	if err != nil {
		t.Fatal(err)
	}
	if res != (MergeResult{Bottles: 4, SkippedBottles: 1}) {
		t.Errorf("second merge = %+v", res)
	}
	if len(dst.Producers()) != 2 || len(dst.Wines()) != 2 || len(dst.Bottles()) != 9 {
		t.Errorf("dst has %d producers, %d wines, %d bottles", len(dst.Producers()), len(dst.Wines()), len(dst.Bottles()))
	}
	// Names match despite accents and punctuation.
	other := New()
	p, _ := other.AddProducer(Producer{Name: "MAISON-FICTIVE"})
	w, _ := other.AddWine(Wine{ProducerID: p.ID, Name: "brut reserve speciale", Vintage: NonVintage})
	other.AddBottle(Bottle{WineID: w.ID})
	res, _ = dst.Merge(other)
	if res != (MergeResult{Bottles: 1}) {
		t.Errorf("folded-name merge = %+v", res)
	}
	if err := dst.Validate(); err != nil {
		t.Error(err)
	}
	// src is untouched.
	if len(src.Bottles()) != 5 || src.Bottle("b_1") == nil {
		t.Error("src modified")
	}
}

func TestMergeRejectsInvalidSource(t *testing.T) {
	src := sample(t)
	src.Bottle("b_1").WineID = "gone"
	dst := New()
	if _, err := dst.Merge(src); err == nil {
		t.Error("merged an invalid cellar")
	}
	if len(dst.Bottles()) != 0 {
		t.Error("partial merge")
	}
}

func TestFoldName(t *testing.T) {
	for in, want := range map[string]string{
		"Château d'Exemple": "chateau d exemple", "chateau d’exemple": "chateau d exemple",
		"  Ca' di  Prova ": "ca di prova", "Črnič": "crnic", "": "",
	} {
		if got := FoldName(in); got != want {
			t.Errorf("FoldName(%q) = %q; want %q", in, got, want)
		}
	}
}
