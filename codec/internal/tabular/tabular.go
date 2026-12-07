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
	"iter"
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

// Table is a decoded delimited file: a header, and records read one at a
// time by [Table.Rows]. Records are parsed as they are reached rather than
// all at once, so a large export never has every row in memory together.
type Table struct {
	Name      string
	Encoding  Encoding
	Delimiter rune
	Header    []string
	text      string         // the decoded file, re-read by each call to Rows
	index     map[string]int // normalised header -> position
	lookup    map[string]int // column name as codecs ask for it -> position (-1 = absent)
	err       error
}

// Row is one record of a Table. Get records which columns were read, so
// that Unused can return the rest. A Row is only valid until the loop that
// produced it moves on: Rows reuses it.
type Row struct {
	t    *Table
	Line int
	rec  []string
	used []bool
}

// ErrNoHeader is returned for a file with no header line.
var ErrNoHeader = errors.New("tabular: no header")

func sniffDelimiter(text string) rune {
	first, _, _ := strings.Cut(text, "\n")
	delim := ','
	best := strings.Count(first, ",")
	for _, d := range []rune{'\t', ';'} {
		if n := strings.Count(first, string(d)); n > best {
			delim, best = d, n
		}
	}
	return delim
}

func (t *Table) reader() *csv.Reader {
	r := csv.NewReader(strings.NewReader(t.text))
	r.Comma = t.Delimiter
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = true
	return r
}

// Read decodes f and reads its header. The delimiter is whichever of comma,
// tab and semicolon appears most in the header line.
func Read(f codec.File) (*Table, error) {
	text, enc, err := Decode(f.Data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	t := &Table{Name: f.Name, Encoding: enc, Delimiter: sniffDelimiter(text), text: text,
		index: map[string]int{}, lookup: map[string]int{}}
	header, err := t.reader().Read()
	if errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", f.Name, ErrNoHeader)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	t.Header = append([]string(nil), header...) // ReuseRecord: copy before the next read
	for i, h := range t.Header {
		h = strings.TrimSpace(h)
		t.Header[i] = h
		k := Normalise(h)
		if _, dup := t.index[k]; !dup { // first of a repeated name wins (VinoCell repeats "Pro Ratings")
			t.index[k] = i
		}
	}
	return t, nil
}

// Rows returns the records after the header, skipping blank lines. Each
// call reads the file again from the start. A parse error ends the
// sequence; check [Table.Err] after the loop.
func (t *Table) Rows() iter.Seq[*Row] {
	return func(yield func(*Row) bool) {
		r := t.reader()
		if _, err := r.Read(); err != nil { // the header
			return
		}
		row := &Row{t: t}
		for {
			rec, err := r.Read()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.err = fmt.Errorf("%s: %w", t.Name, err)
				return
			}
			blank := true
			for _, v := range rec {
				if strings.TrimSpace(v) != "" {
					blank = false
					break
				}
			}
			if blank {
				continue
			}
			row.Line, _ = r.FieldPos(0)
			row.rec = rec
			if cap(row.used) < len(rec) {
				row.used = make([]bool, len(rec))
			}
			row.used = row.used[:len(rec)]
			clear(row.used)
			if !yield(row) {
				return
			}
		}
	}
}

// Err returns the error that ended the last iteration of Rows, if any.
func (t *Table) Err() error { return t.err }

// col returns the position of a column, caching the normalised lookup so
// each row's Get calls don't normalise the name again.
func (t *Table) col(name string) (int, bool) {
	if i, ok := t.lookup[name]; ok {
		return i, i >= 0
	}
	i, ok := t.index[Normalise(name)]
	if !ok {
		i = -1
	}
	t.lookup[name] = i
	return i, ok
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
	r := csv.NewReader(strings.NewReader(first))
	r.Comma = sniffDelimiter(first)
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

// Get returns the trimmed value of col, or "" if the table lacks it. Values
// that are only whitespace come back empty.
func (r *Row) Get(col string) string {
	i, ok := r.t.col(col)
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
func NewWriter(header []string, bom bool) *Writer { return NewWriterSep(header, bom, ',') }

// NewWriterSep is [NewWriter] with another separator, such as ';'.
func NewWriterSep(header []string, bom bool, sep rune) *Writer {
	wr := &Writer{}
	if bom {
		wr.buf.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	wr.w = csv.NewWriter(&wr.buf)
	wr.w.Comma = sep
	wr.Write(header)
	return wr
}

// Write adds a record. A csv.Writer keeps its first error, and [Writer.Bytes]
// returns it, so Write's own result can be ignored.
func (wr *Writer) Write(rec []string) { _ = wr.w.Write(rec) }

// Bytes finishes the file and returns it.
func (wr *Writer) Bytes() ([]byte, error) {
	wr.w.Flush()
	return wr.buf.Bytes(), wr.w.Error()
}
