// Package file stores a cellar in a single file, using one of decant's
// lossless formats: native JSON (.json) or native CSV (.csv).
//
// Saving writes a temporary file beside the target, syncs it, and renames
// it over the target. The rename is atomic, so readers see either the old
// cellar or the new one, never half a file.
package file

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec/native"
	"github.com/simonwistow/decant/store"
)

func init() {
	store.Register(".json", func(loc string) (store.Store, error) { return New(loc, JSON) })
	store.Register(".csv", func(loc string) (store.Store, error) { return New(loc, CSV) })
}

// Format is a file layout.
type Format int

const (
	JSON Format = iota
	CSV
)

// Store is a file-backed [store.Store].
type Store struct {
	path   string
	format Format
	closed bool
}

// New returns a store for the file at path. The file need not exist yet.
func New(path string, format Format) (*Store, error) {
	if format != JSON && format != CSV {
		return nil, fmt.Errorf("file store: unknown format %d", format)
	}
	path = strings.TrimPrefix(path, "file://")
	return &Store{path: path, format: format}, nil
}

// Path returns the file the store reads and writes.
func (s *Store) Path() string { return s.path }

// Load implements [store.Store]. A missing file loads as an empty cellar.
func (s *Store) Load(ctx context.Context) (*cellar.Cellar, error) {
	if s.closed {
		return nil, errors.New("file store: closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return cellar.New(), nil
	}
	if err != nil {
		return nil, err
	}
	switch s.format {
	case CSV:
		c, warnings, err := native.DecodeCSV(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		if len(warnings) > 0 {
			// A store must not silently drop or rewrite data on the next save.
			return nil, fmt.Errorf("%s: %s (fix the file, or import it instead of opening it as a store)", s.path, warnings[0])
		}
		return c, nil
	default:
		c, err := native.DecodeJSON(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		return c, nil
	}
}

// Save implements [store.Store].
func (s *Store) Save(ctx context.Context, c *cellar.Cellar) error {
	if s.closed {
		return errors.New("file store: closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var data []byte
	var err error
	if s.format == CSV {
		data, err = native.EncodeCSV(c)
	} else {
		data, err = native.EncodeJSON(c)
	}
	if err != nil {
		return err
	}
	return WriteAtomic(s.path, data)
}

// Close implements [store.Store].
func (s *Store) Close() error {
	s.closed = true
	return nil
}

// WriteAtomic writes data to path by way of a synced temporary file in the
// same directory and a rename. An existing file keeps its permissions; a new
// one gets 0644.
func WriteAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	// Sync the directory so the rename itself survives a crash. Not every
	// platform supports this, so failure here isn't fatal.
	if d, derr := os.Open(filepath.Clean(dir)); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
