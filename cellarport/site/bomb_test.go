package site

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Uploads that are small on the wire but would be huge if expanded. cellarport
// never decompresses anything it is sent, and caps the bottles a quantity
// column can ask for, so each must fail fast with little memory.

// zeros compresses n zero bytes, as a zip entry or a gzip stream.
func zipBomb(t *testing.T, n int64) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create("by-bottle.csv")
	if err != nil {
		t.Fatal(err)
	}
	io.CopyN(w, zeroReader{}, n)
	zw.Close()
	return b.Bytes()
}

func gzipBomb(n int64) []byte {
	var b bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	io.CopyN(gw, zeroReader{}, n)
	gw.Close()
	return b.Bytes()
}

// xlsxBomb is a workbook whose first row is Oeni's template header, so a
// codec that inflated it would claim it, followed by n bytes of empty
// rows.
func xlsxBomb(t *testing.T, n int64) []byte {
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
	w, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(`<worksheet><sheetData><row>`))
	for _, h := range []string{"Wine name*", "Bottle size*", "Type*", "Cellar*", "Quantity*", "Appellation/Region*", "Winery*"} {
		w.Write([]byte(`<c t="inlineStr"><is><t>` + h + `</t></is></c>`))
	}
	w.Write([]byte(`</row>`))
	row := bytes.Repeat([]byte(`<row/>`), 1<<10)
	for written := int64(0); written < n; written += int64(len(row)) {
		w.Write(row)
	}
	w.Write([]byte(`</sheetData></worksheet>`))
	zw.Close()
	return b.Bytes()
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func multipartBody(name string, data []byte) (*bytes.Buffer, string) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("to", "vinocell")
	w, _ := mw.CreateFormFile("files", name)
	w.Write(data)
	mw.Close()
	return &body, mw.FormDataContentType()
}

// allocMiB runs f and returns the MiB it allocated.
func allocMiB(f func()) float64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc-before.TotalAlloc) / (1 << 20)
}

func TestCompressedUploadsAreNotExpanded(t *testing.T) {
	const expanded = 64 << 20 // what each bomb would become: 64 MiB, four times the allowance
	cases := []struct {
		name, file string
		data       []byte
	}{
		{"zip bomb", "export.zip", zipBomb(t, expanded)},
		{"zip bomb named as a CSV", "by-bottle.csv", zipBomb(t, expanded)},
		{"gzip bomb", "by-bottle.csv.gz", gzipBomb(expanded)},
		{"gzip bomb named as a CSV", "by-bottle.csv", gzipBomb(expanded)},
		{"xlsx bomb with Oeni's header", "import.xlsx", xlsxBomb(t, expanded)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body, ct := multipartBody(c.file, c.data)
			var rec *httptest.ResponseRecorder
			mib := allocMiB(func() {
				r := httptest.NewRequest(http.MethodPost, "/convert", body)
				r.Header.Set("Content-Type", ct)
				rec = httptest.NewRecorder()
				New(Options{}).ServeHTTP(rec, r)
			})
			if rec.Code != 422 || !strings.Contains(rec.Body.String(), "look like an export") {
				t.Errorf("status %d; want 422, not recognised as an export", rec.Code)
			}
			if mib > 16 {
				t.Errorf("a %d KiB upload allocated %.0f MiB: was it decompressed?", len(c.data)>>10, mib)
			}
		})
	}
}

// A request body sent with Content-Encoding: gzip is not decoded: neither
// net/http nor Fastly's SDK decompresses request bodies, and nor does
// cellarport.
func TestGzipRequestBodyIsNotDecoded(t *testing.T) {
	var inner bytes.Buffer
	mw := multipart.NewWriter(&inner)
	mw.WriteField("to", "vinocell")
	w, _ := mw.CreateFormFile("files", "by-bottle.csv")
	io.CopyN(w, zeroReader{}, 64<<20)
	mw.Close()
	var body bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&body, gzip.BestCompression)
	gw.Write(inner.Bytes())
	gw.Close()
	inner.Reset()

	var rec *httptest.ResponseRecorder
	mib := allocMiB(func() {
		r := httptest.NewRequest(http.MethodPost, "/convert", &body)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Content-Encoding", "gzip")
		rec = httptest.NewRecorder()
		New(Options{}).ServeHTTP(rec, r)
	})
	if rec.Code < 400 || rec.Code >= 500 {
		t.Errorf("status %d; want a 4xx for an unreadable body", rec.Code)
	}
	if mib > 16 {
		t.Errorf("allocated %.0f MiB: was the body decompressed?", mib)
	}
}

// One row asking for a billion bottles is refused before any are made, and so
// is one asking for more than cellarport's own lower limit.
func TestQuantityBomb(t *testing.T) {
	src, err := os.ReadFile("../../codec/invintory/testdata/by-label.csv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(src), "\n", 3)
	header, row := lines[0], lines[1]
	cols := strings.Split(strings.TrimPrefix(header, "\ufeff"), ",")
	q := -1
	for i, c := range cols {
		if c == "Quantity" {
			q = i
		}
	}
	for _, qty := range []string{"1000000000", strconv.Itoa(MaxBottles + 10_000)} {
		// The fixture's first row has no quoted commas before Quantity.
		cells := strings.Split(row, ",")
		cells[q] = qty
		data := []byte(header + "\n" + strings.Join(cells, ",") + "\n")

		body, ct := multipartBody("by-label.csv", data)
		var rec *httptest.ResponseRecorder
		mib := allocMiB(func() {
			r := httptest.NewRequest(http.MethodPost, "/convert", body)
			r.Header.Set("Content-Type", ct)
			rec = httptest.NewRecorder()
			New(Options{}).ServeHTTP(rec, r)
		})
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "too many bottles") {
			t.Errorf("quantity %s: status %d; want 422 saying too many bottles", qty, rec.Code)
		}
		if mib > 16 {
			t.Errorf("quantity %s: a %d-byte file allocated %.0f MiB", qty, len(data), mib)
		}
	}
}
