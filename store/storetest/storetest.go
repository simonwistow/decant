// Package storetest checks that a store.Store implementation behaves: every
// backend runs the same suite, so they stay interchangeable.
package storetest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/internal/testcellar"
	"github.com/simonwistow/decant/store"
)

// Options describes a backend's guarantees.
type Options struct {
	// KeepsOrder is true when producers and wines come back in the order
	// they were added, not just bottles.
	KeepsOrder bool
}

// Run runs the conformance suite. open must return a store for the same
// location every time it is called within one subtest, and a fresh location
// for each subtest (use t.TempDir).
func Run(t *testing.T, opts Options, open func(t *testing.T) (first, reopen func() store.Store)) {
	ctx := context.Background()

	t.Run("EmptyLoad", func(t *testing.T) {
		first, _ := open(t)
		s := first()
		defer s.Close()
		c, err := s.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Producers())+len(c.Wines())+len(c.Bottles()) != 0 {
			t.Error("new store isn't empty")
		}
	})

	t.Run("Lossless", func(t *testing.T) {
		first, reopen := open(t)
		s := first()
		want := testcellar.Full()
		if err := s.Save(ctx, want); err != nil {
			t.Fatal(err)
		}
		s.Close()
		s = reopen()
		defer s.Close()
		got, err := s.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if w, g := testcellar.Canonical(want), testcellar.Canonical(got); w != g {
			t.Fatalf("stored cellar differs:\nwant %s\ngot  %s", w, g)
		}
		if opts.KeepsOrder {
			w, _ := json.Marshal(want)
			g, _ := json.Marshal(got)
			if string(w) != string(g) {
				t.Error("order not preserved")
			}
		}
		var ids []string
		for _, b := range got.Bottles() {
			ids = append(ids, b.ID)
		}
		var wantIDs []string
		for _, b := range want.Bottles() {
			wantIDs = append(wantIDs, b.ID)
		}
		if len(ids) != len(wantIDs) {
			t.Fatal("bottle count differs")
		}
		for i := range ids {
			if ids[i] != wantIDs[i] {
				t.Fatalf("bottle order = %v; want %v", ids, wantIDs)
			}
		}
	})

	t.Run("SaveReplaces", func(t *testing.T) {
		first, _ := open(t)
		s := first()
		defer s.Close()
		if err := s.Save(ctx, testcellar.Full()); err != nil {
			t.Fatal(err)
		}
		small := cellar.New()
		if _, err := small.AddWine(cellar.Wine{ID: "w", Name: "Only"}); err != nil {
			t.Fatal(err)
		}
		if err := s.Save(ctx, small); err != nil {
			t.Fatal(err)
		}
		got, err := s.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Wines()) != 1 || len(got.Bottles()) != 0 || len(got.Producers()) != 0 {
			t.Errorf("old contents survived: %d producers, %d wines, %d bottles", len(got.Producers()), len(got.Wines()), len(got.Bottles()))
		}
	})

	t.Run("FailedSaveKeepsOld", func(t *testing.T) {
		first, _ := open(t)
		s := first()
		defer s.Close()
		if err := s.Save(ctx, testcellar.Full()); err != nil {
			t.Fatal(err)
		}
		bad := testcellar.Full()
		bad.Bottle("b_all").WineID = "missing" // edited in place, so Add didn't catch it
		if err := s.Save(ctx, bad); err == nil {
			t.Fatal("saving an invalid cellar succeeded")
		}
		got, err := s.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if testcellar.Canonical(got) != testcellar.Canonical(testcellar.Full()) {
			t.Error("failed save changed the stored cellar")
		}
	})

	t.Run("CancelledContext", func(t *testing.T) {
		first, _ := open(t)
		s := first()
		defer s.Close()
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if err := s.Save(cctx, testcellar.Full()); err == nil {
			t.Error("Save ignored a cancelled context")
		}
	})
}
