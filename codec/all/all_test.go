package all

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/codectest"
)

// fixtures lists every fixture file with the codec and kind it must be
// detected as. No other codec may claim it.
var fixtures = map[string][2]string{
	"../invintory/testdata/by-bottle.csv":            {"invintory", "bottles"},
	"../invintory/testdata/by-label.csv":             {"invintory", "labels"},
	"../invintory/testdata/past-by-bottle.csv":       {"invintory", "past-bottles"},
	"../invintory/testdata/past-by-label.csv":        {"invintory", "past-labels"},
	"../invintory/testdata/encoded.golden.csv":       {"invintory", "import"},
	"../cellartracker/testdata/bottle-level.csv":     {"cellartracker", "bottles"},
	"../cellartracker/testdata/list.csv":             {"cellartracker", "list"},
	"../cellartracker/testdata/encoded.golden.csv":   {"cellartracker", "import"},
	"../vinocell/testdata/export-wines.csv":          {"vinocell", "wines"},
	"../vinocell/testdata/export-bottles-stored.csv": {"vinocell", "bottles-stored"},
	"../vinocell/testdata/export-bottles-gone.csv":   {"vinocell", "bottles-gone"},
	"../vinocell/testdata/export-ratings.csv":        {"vinocell", "ratings"},
	"../vinocell/testdata/encoded.golden.csv":        {"vinocell", "import"},
	"../vaultsomm/testdata/import.csv":               {"vaultsomm", "import"},
	"../vaultsomm/testdata/export.csv":               {"vaultsomm", "export"},
	"../oenari/testdata/import.csv":                  {"oenari", "import"},
	"../saignee/testdata/inventory.csv":              {"saignee", "inventory"},
	"../oeni/testdata/import.xlsx":                   {"oeni", "import"},
	"../sommo/testdata/inventory.csv":                {"sommo", "inventory"},
	"../oeno/testdata/bare.csv":                      {"oeno", "export"},
	"../oeno/testdata/quoted.csv":                    {"oeno", "export"},
	"../cellarion/testdata/export.json":              {"cellarion", "export"},
	"../cellarion/testdata/array.json":               {"cellarion", "export"},
	"../cellarion/testdata/bottles.csv":              {"cellarion", "csv"},
	"../cellarion/testdata/encoded.golden.json":      {"cellarion", "export"},
	"../macave/testdata/export-de.csv":               {"macave", "export"},
	"../macave/testdata/export-en.csv":               {"macave", "export"},
	"../macave/testdata/export-fr.csv":               {"macave", "export"},
	"../macave/testdata/encoded.golden.csv":          {"macave", "export"},
	"../ploc/testdata/Vins.csv":                      {"ploc", "wines"},
	"../ploc/testdata/Caves.csv":                     {"ploc", "cellars"},
	"../ploc/testdata/Achats-Consos.csv":             {"ploc", "history"},
	"../ploc/testdata/encoded.Vins.csv":              {"ploc", "wines"},
	"../ploc/testdata/encoded.Caves.csv":             {"ploc", "cellars"},
	"../ploc/testdata/encoded.Achats-Consos.csv":     {"ploc", "history"},
	"../cave/testdata/import.csv":                    {"cave", "import"},
	"../cave/testdata/wine.csv":                      {"cave", "import"},
	"../cave/testdata/encoded.golden.csv":            {"cave", "import"},
	"../sommo/testdata/encoded.golden.csv":           {"sommo", "inventory"},
	"../oeni/testdata/encoded.golden.xlsx":           {"oeni", "import"},
	"../saignee/testdata/simple.csv":                 {"saignee", "simple"},
	"../saignee/testdata/encoded.golden.csv":         {"saignee", "inventory"},
	"../vivino/testdata/full_wine_list.csv":          {"vivino", "wine-list"},
	"../vivino/testdata/cellar.csv":                  {"vivino", "cellar"},
	"../vivino/testdata/Vivino cellar export.csv":    {"vivino", "cellar-export"},
	"../vivino/testdata/user_prices.csv":             {"vivino", "prices"},
	"../oenari/testdata/consumed.csv":                {"oenari", "consumed"},
	"../oenari/testdata/backup.csv":                  {"oenari", "backup"},
	"../oenari/testdata/encoded.golden.csv":          {"oenari", "import"},
	"../oenari/testdata/encoded-consumed.golden.csv": {"oenari", "consumed"},
	"../vaultsomm/testdata/encoded.golden.csv":       {"vaultsomm", "import"},
}

func TestEveryFixtureHasExactlyOneOwner(t *testing.T) {
	for path, want := range fixtures {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f := codec.File{Name: filepath.Base(path), Data: data}
		matches := codec.Detect([]codec.File{f})
		if len(matches) != 1 || matches[0].Codec != want[0] || matches[0].Kind != want[1] {
			t.Errorf("%s: detected as %+v; want %s/%s only", path, matches, want[0], want[1])
		}
	}
}

func TestRealExportsHaveExactlyOneOwner(t *testing.T) {
	real := map[string]string{
		"invintory/by-bottle.csv": "invintory", "invintory/by-label.csv": "invintory",
		"invintory/past-bottles-by-bottle.csv": "invintory", "invintory/past-bottles-by-label.csv": "invintory",
		"invintory/import-template.csv": "invintory",
		"cellartracker/bottles.csv":     "cellartracker", "cellartracker/bottle-level.csv": "cellartracker",
		"vinocell/export-wines.csv": "vinocell", "vinocell/export-bottles-stored.csv": "vinocell",
		"vinocell/export-bottles-gone.csv": "vinocell", "vinocell/export-ratings.csv": "vinocell",
		"vaultsomm/import.csv":            "vaultsomm",
		"oenari/oenari-import-sample.csv": "oenari", "oenari/oenari-import-sample-consumed.csv": "oenari",
		"saignee/wine-inventory-template.csv": "saignee", "saignee/wine-cellar-inventory.csv": "saignee",
		"oeni/import.xlsx": "oeni",
	}
	for rel, want := range real {
		files := codectest.RealFiles(t, rel)
		matches := codec.Detect(files)
		if len(matches) != 1 || matches[0].Codec != want {
			t.Errorf("%s: detected as %+v; want %s only", rel, matches, want)
		}
	}
}

func TestResolve(t *testing.T) {
	inv := codectest.Files(t, "../invintory/testdata", "by-bottle.csv", "past-by-bottle.csv")
	c, matches, err := codec.Resolve(inv)
	if err != nil || c.Name() != "invintory" || len(matches) != 2 {
		t.Fatalf("Resolve = %v %v %v", c, matches, err)
	}
	mixed := append(inv, codectest.Files(t, "../vinocell/testdata", "export-wines.csv")...)
	if _, _, err := codec.Resolve(mixed); !errors.Is(err, codec.ErrUndetected) || !strings.Contains(err.Error(), "separately") {
		t.Errorf("mixed: %v", err)
	}
	junk := []codec.File{{Name: "notes.txt", Data: []byte("hello\n")}}
	if _, _, err := codec.Resolve(junk); !errors.Is(err, codec.ErrUndetected) {
		t.Errorf("junk: %v", err)
	}
	if _, _, err := codec.Resolve(nil); !errors.Is(err, codec.ErrUndetected) {
		t.Errorf("none: %v", err)
	}
}

// holdingsOnly lists the codecs whose files hold only the bottles still in
// the cellar, such as valuation apps.
var holdingsOnly = map[string]bool{"vaultsomm": true, "saignee": true, "oeni": true, "sommo": true, "cave": true}

// TestConvertBetweenApps decodes each app's fixtures and encodes them for
// every other app: nothing may fail, and the bottle counts must survive
// wherever the target can express them.
func TestConvertBetweenApps(t *testing.T) {
	sources := map[string][]codec.File{
		"invintory":     codectest.Files(t, "../invintory/testdata", "by-bottle.csv", "by-label.csv", "past-by-bottle.csv", "past-by-label.csv"),
		"cellartracker": codectest.Files(t, "../cellartracker/testdata", "bottle-level.csv", "list.csv"),
		"vinocell":      codectest.Files(t, "../vinocell/testdata", "export-wines.csv", "export-bottles-stored.csv", "export-bottles-gone.csv", "export-ratings.csv"),
		"vivino":        codectest.Files(t, "../vivino/testdata", "full_wine_list.csv", "cellar.csv", "Vivino cellar export.csv", "user_prices.csv"),
		"oeno":          codectest.Files(t, "../oeno/testdata", "bare.csv", "quoted.csv"),
		"cellarion":     codectest.Files(t, "../cellarion/testdata", "export.json", "bottles.csv", "array.json"),
		"ploc":          codectest.Files(t, "../ploc/testdata", "Vins.csv", "Caves.csv", "Achats-Consos.csv"),
		"macave":        codectest.Files(t, "../macave/testdata", "export-de.csv", "export-en.csv", "export-fr.csv"),
	}
	for from, files := range sources {
		src, _, err := codec.Resolve(files)
		if err != nil {
			t.Fatal(err)
		}
		cellar, _, err := src.Decode(files)
		if err != nil {
			t.Fatal(err)
		}
		for _, to := range codec.All() {
			out, _, err := to.Encode(cellar)
			if errors.Is(err, codec.ErrNoEncode) {
				continue // a format decant only reads
			}
			if err != nil {
				t.Errorf("%s -> %s: %v", from, to.Name(), err)
				continue
			}
			back, _, err := to.Decode(out)
			if err != nil {
				t.Errorf("%s -> %s -> decode: %v", from, to.Name(), err)
				continue
			}
			wantAll := len(cellar.Bottles())
			if holdingsOnly[to.Name()] {
				wantAll = len(cellar.InCellar())
			}
			if len(back.InCellar()) != len(cellar.InCellar()) || len(back.Bottles()) != wantAll {
				t.Errorf("%s -> %s: %d/%d bottles, %d/%d in cellar", from, to.Name(),
					len(back.Bottles()), len(cellar.Bottles()), len(back.InCellar()), len(cellar.InCellar()))
			}
		}
	}
}
