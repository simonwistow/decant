package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/simonwistow/decant/codec"
	"github.com/simonwistow/decant/internal/xlsx/xlsxtest"
)

type result struct {
	code     int
	out, err string
}

func cli(t *testing.T, cellar string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append([]string{"-cellar", cellar}, args...), &out, &errb)
	return result{code, out.String(), errb.String()}
}

func ok(t *testing.T, r result) result {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.out, r.err)
	}
	return r
}

func init() {
	now = func() time.Time { return time.Date(2026, 11, 28, 20, 0, 0, 0, time.UTC) }
}

var idPattern = regexp.MustCompile(`\b[bwp]_[0-9a-f]{16}\b`)

func TestAddListRemoveRestoreDelete(t *testing.T) {
	for _, ext := range []string{".json", ".csv", ".db"} {
		t.Run(ext, func(t *testing.T) {
			cellar := filepath.Join(t.TempDir(), "cellar"+ext)
			r := ok(t, cli(t, cellar, "add", "-producer", "Domaine Exemple", "-name", "Riesling", "-vintage", "2018",
				"-colour", "white", "-n", "2", "-location", "Cool Room / Top", "-price", "48", "-currency", "USD", "-bought", "2024-07-13"))
			if !strings.Contains(r.out, "Added 2 × Domaine Exemple Riesling 2018") {
				t.Errorf("add said %q", r.out)
			}
			ids := idPattern.FindAllString(r.out, -1)
			if len(ids) != 3 { // wine + 2 bottles
				t.Fatalf("ids = %v", ids)
			}
			wine, b1 := ids[0], ids[1]
			// Same wine again (different case) reuses producer and wine.
			r = ok(t, cli(t, cellar, "add", "-producer", "domaine exemple", "-name", "RIESLING", "-vintage", "2018", "-size", "magnum"))
			if !strings.Contains(r.out, wine) {
				t.Errorf("second add didn't reuse %s: %q", wine, r.out)
			}
			ok(t, cli(t, cellar, "add", "-name", "House Red", "-vintage", "NV"))

			r = ok(t, cli(t, cellar, "list"))
			if !strings.Contains(r.out, "Cool Room / Top ×2") || !strings.Contains(r.out, "House Red NV") || !strings.Contains(r.out, "4  ") {
				t.Errorf("list:\n%s", r.out)
			}

			r = ok(t, cli(t, cellar, "remove", "-reason", "drunk", "-note", "lovely", b1[:6]))
			if !strings.Contains(r.out, "Removed "+b1) {
				t.Errorf("remove by prefix: %q", r.out)
			}
			r = ok(t, cli(t, cellar, "show", b1))
			if !strings.Contains(r.out, `"reason": "drunk"`) || !strings.Contains(r.out, `"date": "2026-11-28"`) {
				t.Errorf("show:\n%s", r.out)
			}
			r = ok(t, cli(t, cellar, "remove", "-wine", wine, "-n", "1", "-date", "none"))
			r = ok(t, cli(t, cellar, "list", "-bottles", "-all"))
			if strings.Count(r.out, "removed") != 1 || strings.Count(r.out, "drunk 2026-11-28") != 1 {
				t.Errorf("list -bottles -all:\n%s", r.out)
			}
			if r := cli(t, cellar, "remove", "-wine", wine, "-n", "5"); r.code != 1 || !strings.Contains(r.err, "only 1 bottles") {
				t.Errorf("over-remove: %+v", r)
			}

			ok(t, cli(t, cellar, "restore", b1))
			if r := cli(t, cellar, "delete", wine); r.code != 1 || !strings.Contains(r.err, "still referenced") {
				t.Errorf("delete wine with bottles: %+v", r)
			}
			ok(t, cli(t, cellar, "delete", b1))
			if r := cli(t, cellar, "show", b1); r.code != 1 || !strings.Contains(r.err, "nothing has the ID") {
				t.Errorf("show deleted: %+v", r)
			}
		})
	}
}

func TestImportExportConvert(t *testing.T) {
	dir := t.TempDir()
	cellar := filepath.Join(dir, "cellar.db")
	inv := []string{"../../codec/invintory/testdata/by-bottle.csv", "../../codec/invintory/testdata/past-by-bottle.csv"}

	r := ok(t, cli(t, cellar, append([]string{"import"}, inv...)...))
	if !strings.Contains(r.out, "Imported 7 bottles") || !strings.Contains(r.err, "by-bottle.csv: invintory bottles") {
		t.Errorf("import:\nstdout %s\nstderr %s", r.out, r.err)
	}
	// A second import must say how to combine.
	if r := cli(t, cellar, append([]string{"import"}, inv...)...); r.code != 1 || !strings.Contains(r.err, "-merge") {
		t.Errorf("second import: %+v", r)
	}
	r = ok(t, cli(t, cellar, append([]string{"import", "-merge"}, inv...)...))
	if !strings.Contains(r.out, "0 bottles added; 7 bottles already there") {
		t.Errorf("re-import merge: %s", r.out)
	}

	out := filepath.Join(dir, "out")
	r = ok(t, cli(t, cellar, "export", "-format", "vinocell", "-out", out))
	if !strings.Contains(r.err, "not exported: bottle locations") {
		t.Errorf("export report missing: %s", r.err)
	}
	if _, err := os.Stat(filepath.Join(out, "vinocell-import.csv")); err != nil {
		t.Fatal(err)
	}
	if r := cli(t, cellar, "export", "-format", "vinocell", "-out", out); r.code != 1 || !strings.Contains(r.err, "-force") {
		t.Errorf("overwrite: %+v", r)
	}
	ok(t, cli(t, cellar, "export", "-format", "vinocell", "-out", out, "-force"))

	r = ok(t, cli(t, cellar, "export", "-format", "json", "-out", "-"))
	if !strings.HasPrefix(r.out, "{\n  \"format\": \"decant\"") {
		t.Errorf("json to stdout: %.60s", r.out)
	}

	r = ok(t, cli(t, filepath.Join(dir, "untouched.json"), append([]string{"convert", "-to", "cellartracker", "-out", "-"}, inv...)...))
	if !strings.HasPrefix(r.out, "\ufeffBottleState,Vintage,UserWine1") {
		t.Errorf("convert: %.80s", r.out)
	}
	if _, err := os.Stat(filepath.Join(dir, "untouched.json")); err == nil {
		t.Error("convert created a cellar file")
	}

	r = ok(t, cli(t, cellar, "detect", inv[0], "main.go"))
	if !strings.Contains(r.out, "invintory") || !strings.Contains(r.out, "main.go") || !strings.Contains(r.out, "(unknown)") {
		t.Errorf("detect:\n%s", r.out)
	}
	r = ok(t, cli(t, cellar, "formats"))
	for _, want := range []string{"cellartracker", "invintory", "vinocell", "json", ".sqlite", "  vaultsomm\n", "  oenari\n", "  saignee\n", "  oeni\n", "  sommo\n", "  cave\n", "  cellarion\n", "  ploc\n", "  macave\n", "vivino (read only)", "oeno (read only)"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("formats lacks %s:\n%s", want, r.out)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	cellar := filepath.Join(t.TempDir(), "c.json")
	for _, args := range [][]string{
		{},
		{"frobnicate"},
		{"add"},
		{"add", "-name", "X", "-vintage", "1001"},
		{"add", "-name", "X", "-n", "0"},
		{"remove"},
		{"export"},
		{"convert", "x.csv"},
		{"import", "-merge", "-replace", "x.csv"},
	} {
		if r := cli(t, cellar, args...); r.code != 2 {
			t.Errorf("%v: exit %d, stderr %s", args, r.code, r.err)
		}
	}
	if r := cli(t, cellar, "add", "-h"); r.code != 0 || !strings.Contains(r.err, "-producer") {
		t.Errorf("help: %+v", r)
	}
	if r := cli(t, filepath.Join(t.TempDir(), "c.xlsx"), "list"); r.code != 1 || !strings.Contains(r.err, "no backend") {
		t.Errorf("bad cellar extension: %+v", r)
	}
	if _, err := os.Stat(cellar); err == nil {
		t.Error("a failed command created the cellar file")
	}
}

func TestAmbiguousPrefix(t *testing.T) {
	cellar := filepath.Join(t.TempDir(), "c.json")
	ok(t, cli(t, cellar, "add", "-name", "X", "-n", "3"))
	if r := cli(t, cellar, "show", "b_"); r.code != 1 || !strings.Contains(r.err, "matches several") {
		t.Errorf("ambiguous: %+v", r)
	}
}

func TestDrinkAndVerticals(t *testing.T) {
	cellar := filepath.Join(t.TempDir(), "c.json")
	ok(t, cli(t, cellar, "add", "-producer", "Ch. Exemple", "-name", "Grand Vin", "-vintage", "2010", "-colour", "red", "-grapes", "Cabernet Sauvignon"))
	ok(t, cli(t, cellar, "add", "-producer", "Ch. Exemple", "-name", "Grand Vin", "-vintage", "2022", "-colour", "red", "-grapes", "Cabernet Sauvignon"))
	ok(t, cli(t, cellar, "add", "-producer", "Maison", "-name", "Brut", "-vintage", "NV", "-style", "sparkling", "-colour", "white"))
	ok(t, cli(t, cellar, "add", "-name", "Mystery"))
	r := ok(t, cli(t, cellar, "drink"))
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 5 {
		t.Fatalf("drink:\n%s", r.out)
	}
	for i, want := range []string{"STATUS", "past-prime", "ready", "ready", "unknown"} {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("line %d = %q; want %s first", i, lines[i], want)
		}
	}
	if !strings.Contains(r.out, "2014-2025 est. (grape: cabernet sauvignon)") || !strings.Contains(r.out, "2026-2037 est. (grape: cabernet sauvignon)") {
		t.Errorf("estimated window missing:\n%s", r.out)
	}
	r = ok(t, cli(t, cellar, "drink", "-status", "hold", "-year", "2025"))
	if strings.Count(r.out, "\n") != 3 || !strings.Contains(r.out, "2022") || !strings.Contains(r.out, "Brut NV") {
		t.Errorf("drink -status hold:\n%s", r.out)
	}
	r = ok(t, cli(t, cellar, "verticals"))
	if strings.TrimSpace(r.out) != "Ch. Exemple Grand Vin: 2010, 2022" {
		t.Errorf("verticals: %q", r.out)
	}
}

func TestEnrich(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "lwin.xlsx")
	header := []string{"LWIN", "STATUS", "DISPLAY_NAME", "PRODUCER_TITLE", "PRODUCER_NAME", "WINE", "COUNTRY", "REGION",
		"SUB_REGION", "SITE", "COLOUR", "TYPE", "SUB_TYPE", "DESIGNATION", "CLASSIFICATION", "FIRST_VINTAGE", "FINAL_VINTAGE"}
	os.WriteFile(db, xlsxtest.Build([][]string{header,
		{"1000001", "Live", "Domaine Exemple, Riesling", "Domaine", "Exemple", "Riesling", "France", "Alsace", "NA", "NA", "White", "Wine", "Still", "AOP", "NA", "NA", "NA"},
	}), 0o644)
	cellar := filepath.Join(dir, "c.json")
	ok(t, cli(t, cellar, "add", "-producer", "Domaine Exemple", "-name", "Riesling", "-vintage", "2018"))
	ok(t, cli(t, cellar, "add", "-producer", "Unknown Estate", "-name", "Red", "-vintage", "2018"))

	r := ok(t, cli(t, cellar, "enrich", "-lwin", db))
	if !strings.Contains(r.out, "lwin: 10000012018; country: France; region: Alsace") || !strings.Contains(r.out, "1 wines matched, 1 not") || !strings.Contains(r.out, "Nothing changed") {
		t.Errorf("dry run:\n%s", r.out)
	}
	if r := ok(t, cli(t, cellar, "export", "-format", "json", "-out", "-")); strings.Contains(r.out, "10000012018") {
		t.Error("dry run changed the cellar")
	}
	ok(t, cli(t, cellar, "enrich", "-lwin", db, "-apply"))
	if r := ok(t, cli(t, cellar, "export", "-format", "json", "-out", "-")); !strings.Contains(r.out, `"lwin": "10000012018"`) {
		t.Error("-apply didn't save")
	}
	if r := cli(t, cellar, "enrich"); r.code != 2 {
		t.Errorf("missing -lwin: %+v", r)
	}
}

func TestVersion(t *testing.T) {
	for _, tc := range []struct {
		built string
		args  []string
		want  string
	}{
		{"", []string{"version"}, "decant dev\n"}, // a test binary has no module version
		{"v1.2.3", []string{"version"}, "decant v1.2.3\n"},
		{"v1.2.3", []string{"-version"}, "decant v1.2.3\n"},
	} {
		version = tc.built
		var out, errOut strings.Builder
		if code := run(tc.args, &out, &errOut); code != 0 || out.String() != tc.want {
			t.Errorf("%q built %q: exit %d, %q (stderr %q); want %q", tc.args, tc.built, code, out.String(), errOut.String(), tc.want)
		}
	}
	version = ""
}

// Exports hold someone's collection: only they may read the files, and an
// encoder's file name cannot put one outside the directory asked for.
func TestExportsArePrivateAndStayInTheirDirectory(t *testing.T) {
	dir := t.TempDir()
	cellar := filepath.Join(dir, "cellar.json")
	ok(t, cli(t, cellar, "import", "../../codec/invintory/testdata/by-bottle.csv"))

	out := filepath.Join(dir, "out")
	ok(t, cli(t, cellar, "export", "-format", "vinocell", "-out", out))
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm&^0o750 != 0 {
		t.Errorf("export directory is %v, want 0750 or less", perm)
	}
	fi, err = os.Stat(filepath.Join(out, "vinocell-import.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm&^0o600 != 0 {
		t.Errorf("export file is %v, want 0600 or less", perm)
	}

	a := &app{out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	escape := []codec.File{{Name: "../escaped.csv", Data: []byte("x\n")}}
	if err := a.writeOutputs(escape, out, true); err == nil {
		t.Error("writeOutputs wrote a file named ../escaped.csv")
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.csv")); err == nil {
		t.Error("a file escaped the export directory")
	}
}
