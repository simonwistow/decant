package tabular

import (
	"testing"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"github.com/simonwistow/decant/codec"
)

// Rows reuses its Row and record buffers; values a codec has kept from an
// earlier row must not change as later rows are read.
func TestKeptValuesSurviveLaterRows(t *testing.T) {
	tab, err := Read(codec.File{Name: "x.csv", Data: []byte("Name,Note\nfirst,a\n,\nsecond,b\nthird,c\n")})
	if err != nil {
		t.Fatal(err)
	}
	var names, lines []string
	var unused []map[string]string
	for r := range tab.Rows() {
		names = append(names, r.Get("name")) // header lookup is case- and punctuation-insensitive
		lines = append(lines, string(rune('0'+r.Line)))
		unused = append(unused, r.Unused())
	}
	if err := tab.Err(); err != nil {
		t.Fatal(err)
	}
	if len(names) != 3 || names[0] != "first" || names[1] != "second" || names[2] != "third" {
		t.Errorf("names = %q (blank line skipped, values intact)", names)
	}
	if lines[1] != "4" {
		t.Errorf("line numbers = %q", lines)
	}
	if unused[0]["Note"] != "a" || unused[2]["Note"] != "c" {
		t.Errorf("unused = %v", unused)
	}
	// A second pass reads from the start again.
	n := 0
	for range tab.Rows() {
		n++
	}
	if n != 3 {
		t.Errorf("second pass saw %d rows", n)
	}
}

func TestEncodingsAndDelimiters(t *testing.T) {
	utf16, _ := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte("A\tB\nChâteau\t1\n"))
	cp1252, _ := charmap.Windows1252.NewEncoder().Bytes([]byte("A;B\nChâteau;1\n"))
	cases := []struct {
		name  string
		data  []byte
		enc   Encoding
		delim rune
	}{
		{"utf8", []byte("A,B\nChâteau,1\n"), UTF8, ','},
		{"utf8 bom", append([]byte{0xEF, 0xBB, 0xBF}, "A,B\nChâteau,1\n"...), UTF8BOM, ','},
		{"utf16 tab", utf16, UTF16LE, '\t'},
		{"cp1252 semicolon", cp1252, Windows1252, ';'},
	}
	for _, c := range cases {
		tab, err := Read(codec.File{Name: c.name, Data: c.data})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if tab.Encoding != c.enc || tab.Delimiter != c.delim {
			t.Errorf("%s: %s %q", c.name, tab.Encoding, tab.Delimiter)
		}
		for r := range tab.Rows() {
			if r.Get("A") != "Château" || r.Get("B") != "1" {
				t.Errorf("%s: row %q %q", c.name, r.Get("A"), r.Get("B"))
			}
		}
	}
	if _, err := Read(codec.File{Name: "empty"}); err == nil {
		t.Error("read an empty file")
	}
}
