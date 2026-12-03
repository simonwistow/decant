// Package sqlite stores a cellar in a SQLite database, using the pure-Go
// modernc.org/sqlite driver (no cgo).
//
// Each entity is stored as its full JSON document in a `data` column, which
// is what Load reads, so storage is lossless by construction. Alongside it
// sit plain columns (name, vintage, colour, location, removal date, …)
// derived from the document so that the database is easy to query with
// ordinary SQL. Those columns are a read-only projection: editing them
// directly has no effect on what decant loads. SQLite's JSON functions can
// reach anything else, e.g. json_extract(data, '$.purchase.price.amount').
//
// Save replaces the whole cellar in one transaction.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/store"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// SchemaVersion is the schema this package writes, stored in PRAGMA
// user_version.
const SchemaVersion = 1

func init() {
	open := func(loc string) (store.Store, error) { return Open(loc) }
	for _, ext := range []string{".db", ".sqlite", ".sqlite3"} {
		store.Register(ext, open)
	}
	store.Register("sqlite:", open)
}

const schema = `
CREATE TABLE producers (
	seq          INTEGER PRIMARY KEY,
	id           TEXT NOT NULL UNIQUE,
	name         TEXT NOT NULL,
	country      TEXT,
	data         TEXT NOT NULL CHECK (json_valid(data))
);
CREATE TABLE wines (
	seq          INTEGER PRIMARY KEY,
	id           TEXT NOT NULL UNIQUE,
	producer_id  TEXT REFERENCES producers(id),
	name         TEXT NOT NULL,
	vintage      TEXT,  -- "2018", "NV", or NULL when unknown
	colour       TEXT,
	style        TEXT,
	country      TEXT,
	region       TEXT,
	appellation  TEXT,
	drink_from   INTEGER,
	drink_until  INTEGER,
	data         TEXT NOT NULL CHECK (json_valid(data))
);
CREATE TABLE bottles (
	seq            INTEGER PRIMARY KEY,
	id             TEXT NOT NULL UNIQUE,
	wine_id        TEXT NOT NULL REFERENCES wines(id),
	size_ml        INTEGER NOT NULL,
	location       TEXT,     -- path joined with " / "
	in_cellar      INTEGER NOT NULL,
	removal_date   TEXT,
	removal_reason TEXT,
	data           TEXT NOT NULL CHECK (json_valid(data))
);
CREATE INDEX wines_producer ON wines(producer_id);
CREATE INDEX bottles_wine ON bottles(wine_id);
`

// Store is a SQLite-backed [store.Store].
type Store struct {
	db *sql.DB
}

// Open opens or creates the database at location, which is a file path or
// a "sqlite://" URL ("sqlite:///abs/path.db", "sqlite://relative.db").
func Open(location string) (*Store, error) {
	path := location
	if rest, ok := strings.CutPrefix(location, "sqlite://"); ok {
		path = rest
	}
	if path == "" {
		return nil, errors.New("sqlite store: empty path")
	}
	// The pragmas apply to every pooled connection: enforce foreign keys,
	// wait rather than fail when another process holds the lock.
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: SQLite serialises writes anyway, and ":memory:" would
	// otherwise give each pooled connection its own empty database.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite store: %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	switch {
	case v == SchemaVersion:
		return nil
	case v > SchemaVersion:
		return fmt.Errorf("schema version %d is newer than this build supports (%d)", v, SchemaVersion)
	case v == 0:
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table'").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return errors.New("database has tables but no decant schema version; refusing to touch it")
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit; nothing to undo
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
			return err
		}
		return tx.Commit()
	default:
		return fmt.Errorf("no migration from schema version %d", v)
	}
}

// DB returns the underlying database, for read-only queries.
func (s *Store) DB() *sql.DB { return s.db }

// Load implements [store.Store].
func (s *Store) Load(ctx context.Context) (*cellar.Cellar, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit; nothing to undo

	c := cellar.New()
	// Producers before wines before bottles, as each refers to the last.
	for _, t := range []struct{ table, query string }{
		{"producers", "SELECT data FROM producers ORDER BY seq"},
		{"wines", "SELECT data FROM wines ORDER BY seq"},
		{"bottles", "SELECT data FROM bottles ORDER BY seq"},
	} {
		if err := loadTable(ctx, tx, c, t.table, t.query); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// loadTable adds every row query returns from table to c, in the order they
// were saved.
func loadTable(ctx context.Context, tx *sql.Tx, c *cellar.Cellar, table, query string) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		if err := add(c, table, data); err != nil {
			return fmt.Errorf("sqlite store: %s: %w", table, err)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return rows.Close()
}

func add(c *cellar.Cellar, table, data string) error {
	strict := func(v any) error {
		dec := json.NewDecoder(strings.NewReader(data))
		dec.DisallowUnknownFields()
		return dec.Decode(v)
	}
	switch table {
	case "producers":
		var p cellar.Producer
		if err := strict(&p); err != nil {
			return err
		}
		_, err := c.AddProducer(p)
		return err
	case "wines":
		var w cellar.Wine
		if err := strict(&w); err != nil {
			return err
		}
		_, err := c.AddWine(w)
		return err
	default:
		var b cellar.Bottle
		if err := strict(&b); err != nil {
			return err
		}
		if b.SizeML == 0 {
			return fmt.Errorf("bottle %q has no size", b.ID)
		}
		_, err := c.AddBottle(b)
		return err
	}
}

// Save implements [store.Store].
func (s *Store) Save(ctx context.Context, c *cellar.Cellar) error {
	if err := c.Validate(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit; nothing to undo
	// Bottles before wines before producers, as each refers to the next.
	for _, query := range []string{"DELETE FROM bottles", "DELETE FROM wines", "DELETE FROM producers"} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	for _, p := range c.Producers() {
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO producers (id, name, country, data) VALUES (?, ?, ?, ?)",
			p.ID, p.Name, null(p.Country), string(data)); err != nil {
			return err
		}
	}
	for _, w := range c.Wines() {
		data, err := json.Marshal(w)
		if err != nil {
			return err
		}
		var from, until any
		if w.DrinkWindow != nil {
			from, until = nullInt(w.DrinkWindow.From), nullInt(w.DrinkWindow.Until)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO wines (id, producer_id, name, vintage, colour, style, country, region, appellation, drink_from, drink_until, data)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			w.ID, null(w.ProducerID), w.Name, null(w.Vintage.String()), null(string(w.Colour)), null(string(w.Style)),
			null(w.Origin.Country), null(w.Origin.Region), null(w.Origin.Appellation), from, until, string(data)); err != nil {
			return err
		}
	}
	for _, b := range c.Bottles() {
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		var rdate, rreason any
		if b.Removal != nil {
			if b.Removal.Date != nil {
				rdate = b.Removal.Date.String()
			}
			rreason = null(string(b.Removal.Reason))
		}
		inCellar := 0
		if b.InCellar() {
			inCellar = 1
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO bottles (id, wine_id, size_ml, location, in_cellar, removal_date, removal_reason, data)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			b.ID, b.WineID, b.SizeML, null(strings.Join(b.Location.Path, " / ")), inCellar, rdate, rreason, string(data)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Close implements [store.Store].
func (s *Store) Close() error { return s.db.Close() }

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}
