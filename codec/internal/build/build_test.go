package build

import (
	"errors"
	"math"
	"testing"

	"github.com/simonwistow/decant/cellar"
)

func TestBottlesLimit(t *testing.T) {
	b := New()
	wid, err := b.Wine("w", cellar.Wine{Name: "Riesling", Vintage: 2018}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bt := cellar.Bottle{WineID: wid}

	// A huge quantity fails at once, before allocating for it.
	for _, n := range []int{MaxBottles + 1, 1_000_000_000, math.MaxInt} {
		if _, err := b.Bottles(bt, n); !errors.Is(err, ErrTooManyBottles) {
			t.Errorf("Bottles(%d) = %v, want ErrTooManyBottles", n, err)
		}
	}
	if _, err := b.Bottles(bt, -1); err == nil || errors.Is(err, ErrTooManyBottles) {
		t.Errorf("Bottles(-1) = %v, want a negative-quantity error", err)
	}

	// The limit is on the total, not per call.
	if _, err := b.Bottles(bt, MaxBottles-1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Bottles(bt, 1); err != nil {
		t.Fatalf("the last bottle under the limit: %v", err)
	}
	if _, err := b.Bottles(bt, 1); !errors.Is(err, ErrTooManyBottles) {
		t.Errorf("one past the limit: %v, want ErrTooManyBottles", err)
	}
	if got := len(b.Cellar().Bottles()); got != MaxBottles {
		t.Errorf("%d bottles, want %d", got, MaxBottles)
	}
}
