package build

import (
	"errors"
	"math"
	"testing"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
)

func TestBottlesLimit(t *testing.T) {
	defer func(n int) { codec.MaxBottles = n }(codec.MaxBottles)
	const limit = 1000 // small, so the test is quick
	codec.MaxBottles = limit
	b := New()
	wid, err := b.Wine("w", cellar.Wine{Name: "Riesling", Vintage: 2018}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bt := cellar.Bottle{WineID: wid}

	// A huge quantity fails at once, before allocating for it.
	for _, n := range []int{limit + 1, 1_000_000_000, math.MaxInt} {
		if _, err := b.Bottles(bt, n); !errors.Is(err, codec.ErrTooManyBottles) {
			t.Errorf("Bottles(%d) = %v, want codec.ErrTooManyBottles", n, err)
		}
	}
	if _, err := b.Bottles(bt, -1); err == nil || errors.Is(err, codec.ErrTooManyBottles) {
		t.Errorf("Bottles(-1) = %v, want a negative-quantity error", err)
	}

	// The limit is on the total, not per call.
	if _, err := b.Bottles(bt, limit-1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Bottles(bt, 1); err != nil {
		t.Fatalf("the last bottle under the limit: %v", err)
	}
	if _, err := b.Bottles(bt, 1); !errors.Is(err, codec.ErrTooManyBottles) {
		t.Errorf("one past the limit: %v, want codec.ErrTooManyBottles", err)
	}
	if got := len(b.Cellar().Bottles()); got != limit {
		t.Errorf("%d bottles, want %d", got, limit)
	}
}
