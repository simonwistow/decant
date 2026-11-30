// Package store persists cellars.
//
// A Store loads a whole cellar and saves a whole cellar. That fits how decant
// is used: load, change, save. Saves are atomic, so a failed save leaves the
// previous contents intact.
//
// Backends register themselves by file extension or URL scheme. Import the
// ones you need for their side effects:
//
//	import _ "github.com/simonwistow/decant/store/file"   // .json, .csv
//	import _ "github.com/simonwistow/decant/store/sqlite" // .db, .sqlite, sqlite://
//
// Then open a store by location:
//
//	s, err := store.Open("cellar.db")
package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/simonwistow/decant/cellar"
)

// Store loads and saves one cellar.
type Store interface {
	// Load returns the stored cellar. A store that doesn't exist yet loads
	// as an empty cellar.
	Load(ctx context.Context) (*cellar.Cellar, error)
	// Save replaces the stored cellar with c, atomically.
	Save(ctx context.Context, c *cellar.Cellar) error
	// Close releases any resources. The store can't be used afterwards.
	Close() error
}

// Opener opens a store at a location.
type Opener func(location string) (Store, error)

// ErrUnsupported is returned by [Open] when no backend handles a location.
var ErrUnsupported = errors.New("store: no backend for this location")

var (
	mu       sync.RWMutex
	backends = map[string]Opener{} // ".json" or "sqlite:" -> opener
)

// Register makes a backend available for a file extension (".json") or a
// URL scheme ("sqlite:"). It panics if the key is taken.
func Register(key string, open Opener) {
	key = strings.ToLower(key)
	if !strings.HasPrefix(key, ".") && !strings.HasSuffix(key, ":") {
		panic("store: Register key must be an extension (.x) or a scheme (x:): " + key)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, dup := backends[key]; dup {
		panic("store: Register called twice for " + key)
	}
	backends[key] = open
}

// Open opens the store at location. A location with a URL scheme
// ("sqlite:///path/cellar.db", "postgres://…") is handled by the backend
// registered for that scheme; otherwise the file extension decides.
func Open(location string) (Store, error) {
	key := ""
	if scheme, _, ok := strings.Cut(location, "://"); ok && scheme != "" && !strings.ContainsAny(scheme, `/\`) {
		key = strings.ToLower(scheme) + ":"
	} else {
		key = strings.ToLower(filepath.Ext(location))
	}
	mu.RLock()
	open, ok := backends[key]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %q (supported: %s)", ErrUnsupported, location, strings.Join(Supported(), ", "))
	}
	return open(location)
}

// Supported lists the registered extensions and schemes, sorted.
func Supported() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(backends))
	for k := range backends {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
