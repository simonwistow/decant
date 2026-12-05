package xlsx

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestWriteThenRead(t *testing.T) {
	rows := [][]Cell{
		{{Text: "Name"}, {Text: "Qty"}, {Text: "Note"}},
		{{Text: `Château "Ñ" <&>`}, {Text: "12", Number: true}, {Text: "two\nlines"}},
		{{Text: "gap"}, {}, {Text: "  spaced  \x01"}},
	}
	data, err := Write("Cellar & co", rows)
	if err != nil {
		t.Fatal(err)
	}
	var got [][]string
	err = Rows(bytes.NewReader(data), int64(len(data)), func(r []string) error {
		got = append(got, append([]string(nil), r...))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Name", "Qty", "Note"}, {`Château "Ñ" <&>`, "12", "two\nlines"}, {"gap", "", "  spaced  "}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read back %q; want %q", got, want)
	}
}

func TestRowsLimited(t *testing.T) {
	big := [][]Cell{{{Text: strings.Repeat("x", 100_000)}}}
	data, err := Write("S", big)
	if err != nil {
		t.Fatal(err)
	}
	err = RowsLimited(bytes.NewReader(data), int64(len(data)), 10_000, func([]string) error { return nil })
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
	if err := RowsLimited(bytes.NewReader(data), int64(len(data)), 1<<20, func([]string) error { return nil }); err != nil {
		t.Errorf("under the limit: %v", err)
	}
}

func TestColumnName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA"} {
		if got := ColumnName(i); got != want {
			t.Errorf("ColumnName(%d) = %s; want %s", i, got, want)
		}
	}
}
