package xlsx

import (
	"archive/zip"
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

// book is a workbook with the given worksheet and shared strings bodies.
func book(t *testing.T, sheet, shared string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	put := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	put("xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	put("xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml" Type="x"/></Relationships>`)
	if shared != "" {
		put("xl/sharedStrings.xml", "<sst>"+shared+"</sst>")
	}
	put("xl/worksheets/sheet1.xml", "<worksheet><sheetData>"+sheet+"</sheetData></worksheet>")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Each workbook here inflates to well under the limit, but stands for far
// more memory than its bytes, so RowsLimited must count what it keeps and
// hands on, not only what it inflates.
func TestRowsLimitedCountsMemory(t *testing.T) {
	const limit = 1 << 20
	big := strings.Repeat("x", 100_000)
	cases := []struct {
		name          string
		sheet, shared string
	}{
		// 100,000 empty strings: 500 KB in the file, 1.6 MB as strings.
		{"many empty shared strings", `<row><c t="s"><v>0</v></c></row>`, strings.Repeat("<si/>", 100_000)},
		// One 100 KB string handed on 20 times: 2 MB of cells.
		{"one shared string many times", strings.Repeat(`<row><c t="s"><v>0</v></c></row>`, 20), "<si><t>" + big + "</t></si>"},
		// A cell in the last column stands for 16,383 blanks before it.
		{"cells far to the right", strings.Repeat(`<row><c r="XFD1"><v>1</v></c></row>`, 10), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := book(t, c.sheet, c.shared)
			if err := Rows(bytes.NewReader(data), int64(len(data)), func([]string) error { return nil }); err != nil {
				t.Fatalf("unlimited: %v", err)
			}
			err := RowsLimited(bytes.NewReader(data), int64(len(data)), limit, func([]string) error { return nil })
			if !errors.Is(err, ErrTooLarge) {
				t.Errorf("RowsLimited = %v; want ErrTooLarge", err)
			}
		})
	}
}

func TestColumnsPastExcel(t *testing.T) {
	for _, sheet := range []string{`<row><c r="XFE1"><v>1</v></c></row>`, `<row><c r="ZZZZZZZZZZZZZZ1"><v>1</v></c></row>`} {
		data := book(t, sheet, "")
		err := Rows(bytes.NewReader(data), int64(len(data)), func([]string) error { return nil })
		if err == nil || !strings.Contains(err.Error(), "past the last column") {
			t.Errorf("%s: %v", sheet, err)
		}
	}
	data := book(t, `<row><c r="XFD1"><v>1</v></c></row>`, "")
	var got []string
	if err := Rows(bytes.NewReader(data), int64(len(data)), func(r []string) error { got = r; return nil }); err != nil || len(got) != MaxColumns || got[MaxColumns-1] != "1" {
		t.Errorf("last column: %d cells, %v", len(got), err)
	}
}
