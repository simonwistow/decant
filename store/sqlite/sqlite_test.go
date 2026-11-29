package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simonwistow/decant/internal/testcellar"
	"github.com/simonwistow/decant/store"
	"github.com/simonwistow/decant/store/sqlite"
	"github.com/simonwistow/decant/store/storetest"

	_ "modernc.org/sqlite"
)

func TestConformance(t *testing.T) {
	storetest.Run(t, storetest.Options{KeepsOrder: true}, func(t *testing.T) (func() store.Store, func() store.Store) {
		path := filepath.Join(t.TempDir(), "cellar.db")
		o := func() store.Store {
			s, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		return o, o
	})
}

func TestURLAndQueryableColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.sqlite")
	s, err := store.Open("sqlite://" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Save(context.Background(), testcellar.Full()); err != nil {
		t.Fatal(err)
	}
	db := s.(*sqlite.Store).DB()
	var n int
	db.QueryRow(`SELECT count(*) FROM bottles b JOIN wines w ON w.id = b.wine_id WHERE b.in_cellar = 1 AND w.vintage = 'NV'`).Scan(&n)
	if n != 2 {
		t.Errorf("NV bottles in cellar = %d; want 2", n)
	}
	var price string
	db.QueryRow(`SELECT json_extract(data, '$.purchase.price.amount') FROM bottles WHERE id = 'b_all'`).Scan(&price)
	if price != "99.99" {
		t.Errorf("json_extract price = %q", price)
	}
	var loc, reason string
	db.QueryRow(`SELECT location, removal_reason FROM bottles WHERE id = 'b_all'`).Scan(&loc, &reason)
	if !strings.HasPrefix(loc, "Cool Room / Rack; 2 / ") || reason != "sold" {
		t.Errorf("location %q reason %q", loc, reason)
	}
}

func TestRefusesForeignDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.db")
	db, _ := sql.Open("sqlite", path)
	db.Exec("CREATE TABLE things (x)")
	db.Close()
	if _, err := sqlite.Open(path); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Errorf("err = %v", err)
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	db, _ := sql.Open("sqlite", path)
	db.Exec("PRAGMA user_version = 99")
	db.Close()
	if _, err := sqlite.Open(path); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("err = %v", err)
	}
}

func TestRejectsTamperedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	s, _ := sqlite.Open(path)
	defer s.Close()
	s.Save(context.Background(), testcellar.Full())
	s.DB().Exec(`UPDATE bottles SET data = json_set(data, '$.surprise', 1) WHERE id = 'b_all'`)
	if _, err := s.Load(context.Background()); err == nil || !strings.Contains(err.Error(), "surprise") {
		t.Errorf("err = %v", err)
	}
}

func TestMemory(t *testing.T) {
	s, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Save(context.Background(), testcellar.Full()); err != nil {
		t.Fatal(err)
	}
	c, err := s.Load(context.Background())
	if err != nil || len(c.Bottles()) != 5 {
		t.Errorf("memory db: %v", err)
	}
}

// Other tools may write to the database; the schema itself must refuse a
// bottle whose wine doesn't exist.
func TestForeignKeysEnforced(t *testing.T) {
	s, err := sqlite.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.DB().Exec(`INSERT INTO bottles (id, wine_id, size_ml, in_cellar, data) VALUES ('b', 'nope', 750, 1, '{}')`)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
		t.Errorf("err = %v", err)
	}
}
