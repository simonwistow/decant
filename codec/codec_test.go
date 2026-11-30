package codec

import (
	"errors"
	"testing"

	"github.com/simonwistow/decant/cellar"
)

type fake struct{ name string }

func (f fake) Name() string                                 { return f.name }
func (fake) Detect([]File) []Match                          { return nil }
func (fake) Decode([]File) (*cellar.Cellar, *Report, error) { return nil, nil, nil }
func (fake) Encode(*cellar.Cellar) ([]File, *Report, error) { return nil, nil, nil }

func TestRegistry(t *testing.T) {
	Register(fake{"zz-test"})
	if c, err := Lookup("zz-test"); err != nil || c.Name() != "zz-test" {
		t.Errorf("Lookup = %v, %v", c, err)
	}
	if _, err := Lookup("nope"); !errors.Is(err, ErrUnknownCodec) {
		t.Errorf("Lookup(nope) = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("duplicate Register didn't panic")
		}
	}()
	Register(fake{"zz-test"})
}

func TestWarningString(t *testing.T) {
	for w, want := range map[Warning]string{
		{File: "a.csv", Line: 3, Field: "Size", Message: "bad"}: "a.csv:3: Size: bad",
		{File: "a.csv", Message: "bad"}:                         "a.csv: bad",
		{Line: 3, Message: "bad"}:                               "line 3: bad",
		{Message: "bad"}:                                        "bad",
	} {
		if got := w.String(); got != want {
			t.Errorf("%+v = %q; want %q", w, got, want)
		}
	}
	var r *Report
	r.Warnf("", 0, "", "ignored") // must not panic
	r = &Report{}
	r.Warnf("f", 1, "c", "n=%d", 2)
	if r.Warnings[0].String() != "f:1: c: n=2" {
		t.Error(r.Warnings[0])
	}
}
