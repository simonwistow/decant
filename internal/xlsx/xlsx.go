// Package xlsx reads rows from the first worksheet of an .xlsx file, and
// writes simple one-sheet workbooks. It streams, so a large file such as the
// LWIN database doesn't need to fit in memory as a document tree, and it
// supports only what reading cell values needs: shared strings, inline
// strings and numbers.
package xlsx

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// ErrTooLarge is returned by [RowsLimited] when a workbook expands past
// its limit.
var ErrTooLarge = errors.New("xlsx: workbook too large once decompressed")

// MaxColumns is the most columns a worksheet may have, as in Excel (XFD).
const MaxColumns = 16384

// Rows calls fn with each row of the first worksheet, as a slice of cell
// values with blanks filled in. fn returning an error stops the read.
func Rows(r io.ReaderAt, size int64, fn func(row []string) error) error {
	return RowsLimited(r, size, -1, fn)
}

// RowsLimited is [Rows] for untrusted files: it stops with [ErrTooLarge]
// once the workbook has expanded past limit bytes, so a small zip can't
// expand without bound. Everything counts against the one limit: each
// part inflated (workbook, shared strings, worksheet), each shared string
// kept, and every cell handed to fn (16 bytes and its text), blanks
// included, since one shared string or a cell far to the right can stand
// for much more memory than it takes up in the file. Peak memory is then
// a small multiple of limit. A negative limit means no limit.
func RowsLimited(r io.ReaderAt, size, limit int64, fn func(row []string) error) error {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return fmt.Errorf("xlsx: %w", err)
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	b := &budget{left: limit}
	open := func(f *zip.File) (io.ReadCloser, error) {
		rc, err := f.Open()
		if err != nil || limit < 0 {
			return rc, err
		}
		return &capped{rc: rc, b: b}, nil
	}
	sheet, err := firstSheet(files, open)
	if err != nil {
		return err
	}
	var shared []string
	if f, ok := files["xl/sharedStrings.xml"]; ok {
		if shared, err = sharedStrings(f, open, b); err != nil {
			return err
		}
	}
	f, ok := files[sheet]
	if !ok {
		return fmt.Errorf("xlsx: worksheet %s missing", sheet)
	}
	rc, err := open(f)
	if err != nil {
		return err
	}
	defer rc.Close()
	return readSheet(rc, shared, b, fn)
}

type opener func(*zip.File) (io.ReadCloser, error)

// budget is what is left of a workbook's limit; left < 0 means no limit.
type budget struct{ left int64 }

// spend takes n bytes from the budget, failing once it is used up.
func (b *budget) spend(n int64) error {
	if b.left < 0 {
		return nil
	}
	if n > b.left {
		b.left = 0
		return ErrTooLarge
	}
	b.left -= n
	return nil
}

// capped reads a part, spending its budget, and fails with ErrTooLarge once
// the budget is gone.
type capped struct {
	rc io.ReadCloser
	b  *budget
}

func (c *capped) Read(p []byte) (int, error) {
	if c.b.left <= 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > c.b.left {
		p = p[:c.b.left]
	}
	n, err := c.rc.Read(p)
	c.b.left -= int64(n)
	return n, err
}

func (c *capped) Close() error { return c.rc.Close() }

func firstSheet(files map[string]*zip.File, open opener) (string, error) {
	wb, ok := files["xl/workbook.xml"]
	if !ok {
		return "", errors.New("xlsx: not a workbook")
	}
	var book struct {
		Sheets []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decodeFile(wb, open, &book); err != nil {
		return "", err
	}
	if len(book.Sheets) == 0 {
		return "", errors.New("xlsx: no worksheets")
	}
	var rels struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if f, ok := files["xl/_rels/workbook.xml.rels"]; ok {
		if err := decodeFile(f, open, &rels); err != nil {
			return "", err
		}
	}
	for _, r := range rels.Rel {
		if r.ID == book.Sheets[0].ID {
			t := strings.TrimPrefix(r.Target, "/")
			if !strings.HasPrefix(t, "xl/") {
				t = path.Join("xl", t)
			}
			return t, nil
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

func decodeFile(f *zip.File, open opener, v any) error {
	rc, err := open(f)
	if err != nil {
		return err
	}
	defer rc.Close()
	return xml.NewDecoder(rc).Decode(v)
}

// sharedStrings reads the shared strings table. Each string costs its
// length plus 48 bytes, the 16 Go keeps for it and room for the table to
// grow, since a table of empty strings takes far more memory than the few
// bytes each takes in the file.
func sharedStrings(f *zip.File, open opener, b *budget) ([]string, error) {
	rc, err := open(f)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	d := xml.NewDecoder(rc)
	var out []string
	var cur strings.Builder
	inSI, inT := false, false
	for {
		// RawToken, not Token: only local names matter here, and skipping
		// namespace work halves what a large part allocates.
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("xlsx: shared strings: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = inSI
			case "rPh": // phonetic hints aren't part of the value
				if err := skip(d); err != nil {
					return nil, fmt.Errorf("xlsx: shared strings: %w", err)
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				if err := b.spend(int64(cur.Len()) + 48); err != nil {
					return nil, err
				}
				out = append(out, cur.String())
				inSI = false
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT {
				cur.Write(t)
			}
		}
	}
}

// skip reads past the end of the element just started. Decoder.Skip
// can't be used with RawToken, which keeps no stack of open elements.
func skip(d *xml.Decoder) error {
	for depth := 1; depth > 0; {
		tok, err := d.RawToken()
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}

// column turns a cell reference such as "AB12" into a 0-based column, or
// -1 past [MaxColumns].
func column(ref string) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		if n = n*26 + int(r-'A'+1); n > MaxColumns {
			return -1
		}
	}
	return n - 1
}

func readSheet(r io.Reader, shared []string, b *budget, fn func([]string) error) error {
	d := xml.NewDecoder(r)
	var row []string
	var cellType, ref string
	var val strings.Builder
	inValue := false
	next := 0
	for {
		tok, err := d.RawToken() // as in sharedStrings
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("xlsx: worksheet: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row, next = nil, 0
			case "c":
				cellType, ref = "", ""
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "t":
						cellType = a.Value
					case "r":
						ref = a.Value
					}
				}
				val.Reset()
			case "v", "t":
				inValue = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				inValue = false
			case "c":
				col := next
				if ref != "" {
					if col = column(ref); col < 0 {
						return fmt.Errorf("xlsx: cell %.20q is past the last column", ref)
					}
				}
				if col >= MaxColumns {
					return errors.New("xlsx: row has too many cells")
				}
				// Each cell costs what Go keeps for it: 16 bytes and its text.
				if err := b.spend(16 * int64(max(col-len(row), 0))); err != nil {
					return err
				}
				for len(row) < col {
					row = append(row, "")
				}
				v := val.String()
				if cellType == "s" {
					var i int
					if _, err := fmt.Sscan(v, &i); err != nil || i < 0 || i >= len(shared) {
						return fmt.Errorf("xlsx: bad shared string index %q", v)
					}
					v = shared[i]
				}
				if err := b.spend(int64(len(v)) + 16); err != nil {
					return err
				}
				row = append(row, v)
				next = col + 1
			case "row":
				if err := fn(row); err != nil {
					return err
				}
			}
		case xml.CharData:
			if inValue {
				val.Write(t)
			}
		}
	}
}
