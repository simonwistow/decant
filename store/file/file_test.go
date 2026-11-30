package file_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/store"
	"github.com/simonwistow/decant/store/file"
	"github.com/simonwistow/decant/store/storetest"
)

func opener(ext string) func(t *testing.T) (func() store.Store, func() store.Store) {
	return func(t *testing.T) (func() store.Store, func() store.Store) {
		path := filepath.Join(t.TempDir(), "cellar"+ext)
		o := func() store.Store {
			s, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		return o, o
	}
}

func TestJSONConformance(t *testing.T) {
	storetest.Run(t, storetest.Options{KeepsOrder: true}, opener(".json"))
}

func TestCSVConformance(t *testing.T) {
	storetest.Run(t, storetest.Options{}, opener(".csv"))
}

func TestAtomicWriteLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cellar.json")
	s, _ := store.Open(path)
	c := cellar.New()
	c.AddWine(cellar.Wine{Name: "X"})
	for range 3 {
		if err := s.Save(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory holds %v", names)
	}
}

func TestKeepsPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cellar.json")
	if err := file.WriteAtomic(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, 0o600)
	if err := file.WriteAtomic(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}

func TestWriteFailureKeepsOld(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cellar.json")
	file.WriteAtomic(path, []byte("old"))
	os.Chmod(dir, 0o500) // can't create the temp file
	defer os.Chmod(dir, 0o700)
	if err := file.WriteAtomic(path, []byte("new")); err == nil {
		t.Skip("directory permissions not enforced (running as root?)")
	}
	if b, _ := os.ReadFile(path); string(b) != "old" {
		t.Errorf("file = %q", b)
	}
}

func TestCSVWithWarningsRefusesToLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cellar.csv")
	os.WriteFile(path, []byte("producer_id,wine_id,bottle_id,wine_name,mystery\n,w,,W,x\n"), 0o644)
	s, _ := store.Open(path)
	_, err := s.Load(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unknown column") {
		t.Errorf("err = %v", err)
	}
}

func TestCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cellar.json")
	os.WriteFile(path, []byte("{not json"), 0o644)
	s, _ := store.Open(path)
	if _, err := s.Load(context.Background()); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("err = %v", err)
	}
}

func TestClosed(t *testing.T) {
	s, _ := file.New(filepath.Join(t.TempDir(), "c.json"), file.JSON)
	s.Close()
	if _, err := s.Load(context.Background()); err == nil {
		t.Error("Load after Close")
	}
	if err := s.Save(context.Background(), cellar.New()); err == nil {
		t.Error("Save after Close")
	}
}

func TestOpenUnsupported(t *testing.T) {
	if _, err := store.Open("cellar.xlsx"); err == nil || !strings.Contains(err.Error(), ".json") {
		t.Errorf("err = %v", err)
	}
}
