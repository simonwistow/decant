// Package tabular reads and writes the delimited text files that wine apps
// export, coping with their different encodings and delimiters.
package tabular

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"html"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"github.com/simonwistow/decant/codec"
)

// Encoding names a text encoding found in an input file.
type Encoding string

const (
	UTF8        Encoding = "utf-8"
	UTF8BOM     Encoding = "utf-8 with BOM"
	UTF16LE     Encoding = "utf-16le"
	UTF16BE     Encoding = "utf-16be"
	Windows1252 Encoding = "windows-1252"
)

// Decode turns raw bytes into text, removing any byte-order mark.
//
// A BOM decides the encoding. Without one, valid UTF-8 is taken as UTF-8;
// text full of zero bytes as UTF-16 (little-endian unless it looks
// big-endian); anything else as Windows-1252, which is what CellarTracker's
// browser export uses.
func Decode(b []byte) (string, Encoding, error) {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return string(b[3:]), UTF8BOM, nil
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		return utf16(b, unicode.LittleEndian, UTF16LE)
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		return utf16(b, unicode.BigEndian, UTF16BE)
	}
	if utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 {
		return string(b), UTF8, nil
	}
	if zeros := bytes.Count(b, []byte{0}); len(b) >= 2 && zeros*3 > len(b) {
		// ASCII text in UTF-16 has a zero in every other byte. Which half
		// holds the zeros gives the byte order.
		if b[0] == 0 {
			return utf16(b, unicode.BigEndian, UTF16BE)
		}
		return utf16(b, unicode.LittleEndian, UTF16LE)
	}
	s, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil {
		return "", "", err
	}
	return string(s), Windows1252, nil
}

func utf16(b []byte, order unicode.Endianness, name Encoding) (string, Encoding, error) {
	s, err := unicode.UTF16(order, unicode.UseBOM).NewDecoder().Bytes(b)
	if err != nil {
		return "", "", err
	}
	return string(s), name, nil
}

// Table is a decoded delimited file: a header and its records.
type Table struct {
	Name      string
	Encoding  Encoding
	Delimiter rune
	Header    []string
	rows      []Row
	index     map[string]int // normalised header -> position
}

// Row is one record of a Table. Get records which columns were read, so
// that Unused can return the rest.
type Row struct {
	t    *Table
	Line int
	rec  []string
	used []bool
}

// ErrNoHeader is returned for a file with no header line.
var ErrNoHeader = errors.New("tabular: no header")

// Read decodes f and parses it as delimited text. The delimiter is
// whichever of comma, tab and semicolon appears most in the header line.
func Read(f codec.File) (*Table, error) {
	text, enc, err := Decode(f.Data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	first, _, _ := strings.Cut(text, "\n")
	delim := ','
	best := strings.Count(first, ",")
	for _, d := range []rune{'\t', ';'} {
		if n := strings.Count(first, string(d)); n > best {
			delim, best = d, n
		}
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err == io.EOF {
		return nil, fmt.Errorf("%s: %w", f.Name, ErrNoHeader)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	t := &Table{Name: f.Name, Encoding: enc, Delimiter: delim, Header: header, index: map[string]int{}}
	for i, h := range header {
		h = strings.TrimSpace(h)
		header[i] = h
		k := Normalise(h)
		if _, dup := t.index[k]; !dup { // first of a repeated name wins (VinoCell repeats "Pro Ratings")
			t.index[k] = i
		}
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		line, _ := r.FieldPos(0)
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		t.rows = append(t.rows, Row{t: t, Line: line, rec: rec, used: make([]bool, len(rec))})
	}
	return t, nil
}

// Peek reads only the header of f, cheaply enough for format detection. It
// returns nil if f has no readable header.
func Peek(f codec.File) []string {
	data := f.Data
	if len(data) > 64<<10 {
		data = data[:64<<10]
	}
	text, _, err := Decode(data)
	if err != nil {
		return nil
	}
	first, _, _ := strings.Cut(text, "\n")
	first = strings.TrimRight(first, "\r")
	delim := ','
	best := strings.Count(first, ",")
	for _, d := range []rune{'\t', ';'} {
		if n := strings.Count(first, string(d)); n > best {
			delim, best = d, n
		}
	}
	r := csv.NewReader(strings.NewReader(first))
	r.Comma = delim
	r.LazyQuotes = true
	h, err := r.Read()
	if err != nil {
		return nil
	}
	for i := range h {
		h[i] = strings.TrimSpace(h[i])
	}
	return h
}

// HasAll reports whether header contains every column in cols, compared
// after [Normalise].
func HasAll(header []string, cols ...string) bool {
	have := map[string]bool{}
	for _, h := range header {
		have[Normalise(h)] = true
	}
	for _, c := range cols {
		if !have[Normalise(c)] {
			return false
		}
	}
	return true
}

// Normalise folds a header for comparison: lower case, with spaces,
// underscores and punctuation removed.
func Normalise(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r == ' ' || r == '_' || r == '-' || r == '.' || r == '(' || r == ')' || r == '/' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Has reports whether the table has every one of cols.
func (t *Table) Has(cols ...string) bool { return HasAll(t.Header, cols...) }

// Rows returns the table's records, without blank lines.
func (t *Table) Rows() []*Row {
	out := make([]*Row, len(t.rows))
	for i := range t.rows {
		out[i] = &t.rows[i]
	}
	return out
}

// Get returns the trimmed value of col, or "" if the table lacks it. Values
// that are only whitespace come back empty.
func (r *Row) Get(col string) string {
	i, ok := r.t.index[Normalise(col)]
	if !ok || i >= len(r.rec) {
		return ""
	}
	r.used[i] = true
	return strings.TrimSpace(r.rec[i])
}

// GetHTML is Get with HTML entities decoded (CellarTracker's WebQuery writes
// characters outside Latin-1 as &#259;).
func (r *Row) GetHTML(col string) string {
	v := r.Get(col)
	if strings.Contains(v, "&") {
		v = html.UnescapeString(v)
	}
	return v
}

// Skip marks columns as deliberately ignored, so they don't show up in
// Unused.
func (r *Row) Skip(cols ...string) {
	for _, c := range cols {
		r.Get(c)
	}
}

// Unused returns the non-empty cells that haven't been read, keyed by
// header, so a codec can keep them as extras rather than lose them.
func (r *Row) Unused() map[string]string {
	var out map[string]string
	for i, v := range r.rec {
		if i < len(r.used) && r.used[i] {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" || i >= len(r.t.Header) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		name := r.t.Header[i]
		if _, dup := out[name]; dup {
			name = fmt.Sprintf("%s #%d", name, i+1)
		}
		out[name] = v
	}
	return out
}

// Warnf adds a warning about this row to rep.
func (r *Row) Warnf(rep *codec.Report, field, format string, args ...any) {
	rep.Warnf(r.t.Name, r.Line, field, format, args...)
}

// Extras prefixes the keys of Unused with "<codec>:" and merges them into
// dst, allocating it if needed.
func Extras(dst map[string]string, codecName string, unused map[string]string) map[string]string {
	if len(unused) == 0 {
		return dst
	}
	if dst == nil {
		dst = map[string]string{}
	}
	keys := make([]string, 0, len(unused))
	for k := range unused {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		dst[codecName+":"+k] = unused[k]
	}
	return dst
}

// Writer builds a delimited file.
type Writer struct {
	buf bytes.Buffer
	w   *csv.Writer
}

// NewWriter starts a file with the given header. bom adds a UTF-8
// byte-order mark, which Excel needs to detect UTF-8.
func NewWriter(header []string, bom bool) *Writer {
	wr := &Writer{}
	if bom {
		wr.buf.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	wr.w = csv.NewWriter(&wr.buf)
	wr.w.Write(header)
	return wr
}

// Write adds a record.
func (wr *Writer) Write(rec []string) { wr.w.Write(rec) }

// Bytes finishes the file and returns it.
func (wr *Writer) Bytes() ([]byte, error) {
	wr.w.Flush()
	return wr.buf.Bytes(), wr.w.Error()
}
