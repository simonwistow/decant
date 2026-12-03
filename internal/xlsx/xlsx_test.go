package xlsx

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/simonwistow/decant/internal/codectest"
	"github.com/simonwistow/decant/internal/xlsx/xlsxtest"
)

func TestRows(t *testing.T) {
	in := [][]string{{"Name", "Count", "Note"}, {"Château & Co", "1000001.0", ""}, {"", "2", "<b>"}}
	data := xlsxtest.Build(in)
	var got [][]string
	err := Rows(bytes.NewReader(data), int64(len(data)), func(r []string) error {
		got = append(got, append([]string(nil), r...))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Name", "Count", "Note"}, {"Château & Co", "1000001.0"}, {"", "2", "<b>"}}
	if len(got) != 3 {
		t.Fatalf("rows = %q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d = %q; want %q", i, got[i], want[i])
		}
	}
	wide := make([]string, 30)
	wide[27] = "AB"
	wdata := xlsxtest.Build([][]string{wide})
	Rows(bytes.NewReader(wdata), int64(len(wdata)), func(r []string) error {
		if len(r) != 28 || r[27] != "AB" {
			t.Errorf("column AB: %d cells", len(r))
		}
		return nil
	})
	stop := errors.New("stop")
	calls := 0
	if err := Rows(bytes.NewReader(data), int64(len(data)), func([]string) error { calls++; return stop }); !errors.Is(err, stop) || calls != 1 {
		t.Errorf("stop: %v after %d", err, calls)
	}
	if err := Rows(bytes.NewReader([]byte("not a zip")), 9, func([]string) error { return nil }); err == nil {
		t.Error("read a non-zip")
	}
}

// The real templates and LWIN download, when present, must read with the
// expected headers.
func TestRealWorkbooks(t *testing.T) {
	for rel, first := range map[string]string{
		"cellartracker/import.xslx":    "BottleState",
		"vinocell/import-template.csv": "Winery/Producer/Chateau",
		"lwin/lwin-database.xlsx":      "LWIN",
	} {
		p := codectest.RealData(t, rel)
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		fi, _ := f.Stat()
		var header []string
		errStop := errors.New("stop")
		err = Rows(f, fi.Size(), func(r []string) error { header = r; return errStop })
		f.Close()
		if !errors.Is(err, errStop) || len(header) == 0 || header[0] != first {
			t.Errorf("%s: header %q, err %v", rel, header, err)
		}
	}
}
