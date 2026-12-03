// Package codectest has helpers for codec tests: loading fixture files,
// comparing against golden files, and finding the real (git-ignored)
// sample exports in data/ when they are present.
package codectest

import (
	"bytes"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
)

// Update rewrites golden files instead of comparing against them:
// go test ./codec/... -update
var Update = flag.Bool("update", false, "rewrite golden files")

// Files reads the named files from dir. A name may not leave dir.
func Files(t *testing.T, dir string, names ...string) []codec.File {
	t.Helper()
	fsys := os.DirFS(dir)
	var out []codec.File
	for _, n := range names {
		data, err := fs.ReadFile(fsys, n)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, codec.File{Name: n, Data: data})
	}
	return out
}

// Golden compares got with the file at path, or rewrites the file when
// -update is set.
func Golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *Update {
		if err := os.WriteFile(filepath.Clean(path), got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs; run with -update and review the diff.\ngot:\n%s", path, got)
	}
}

// JSON renders a cellar as indented JSON for golden comparison.
func JSON(t *testing.T, c *cellar.Cellar) []byte {
	t.Helper()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// Warnings renders a report one warning per line.
func Warnings(rep *codec.Report) []byte {
	var b strings.Builder
	for _, w := range rep.Warnings {
		b.WriteString(w.String() + "\n")
	}
	return []byte(b.String())
}

// RealData returns the path of a file under the repository's data/
// directory, or skips the test when it isn't there. data/ holds real
// personal exports and is never committed, so these tests only run on a
// machine that has them.
func RealData(t *testing.T, rel string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Skip("repository root not found")
		}
		dir = parent
	}
	p := filepath.Join(dir, "data", rel)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("real sample %s not present", rel)
	}
	return p
}

// RealFiles loads several files from data/, skipping the test if any is
// missing.
func RealFiles(t *testing.T, rels ...string) []codec.File {
	t.Helper()
	var out []codec.File
	for _, r := range rels {
		p := RealData(t, r)
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, codec.File{Name: filepath.Base(p), Data: data})
	}
	return out
}
