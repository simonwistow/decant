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
	"sync/atomic"
	"testing"
	"time"
)

// Uploads that are small on the wire but would be huge if expanded.
// cellarport decompresses nothing but .xlsx workbooks, reads those only to
// MaxInflated (counted in memory, not bytes), and caps the bottles a
// quantity column can ask for, so each must fail fast with little memory.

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

// workbook is an .xlsx file with the given worksheet rows and shared
// strings.
func workbook(t *testing.T, rows, shared string) []byte {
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
	put("xl/worksheets/sheet1.xml", "<worksheet><sheetData>"+rows+"</sheetData></worksheet>")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// oeniHeader is the first row of Oeni's template, so that its codec claims
// the workbook.
var oeniHeader = func() string {
	var b strings.Builder
	b.WriteString("<row>")
	for _, h := range []string{"Wine name*", "Bottle size*", "Type*", "Cellar*", "Quantity*", "Appellation/Region*", "Winery*"} {
		b.WriteString(`<c t="inlineStr"><is><t>` + h + `</t></is></c>`)
	}
	return b.String() + "</row>"
}()

// peakMiB runs f and returns how far the heap grew while it ran, sampled.
func peakMiB(f func()) float64 {
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var top atomic.Uint64
	done := make(chan struct{})
	go func() {
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > top.Load() {
				top.Store(m.HeapAlloc)
			}
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	f()
	close(done)
	return float64(int64(top.Load())-int64(base.HeapAlloc)) / (1 << 20)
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

// Workbooks are read, but only to MaxInflated: each of these, a few KiB on
// the wire, stands for far more and is refused as too large, with a message
// that says so, before the heap grows much. The second runs out while
// reading shared strings, before its first row, so it also checks that a
// workbook too large to recognise is reported as too large, not unknown.
func TestWorkbookBombs(t *testing.T) {
	if raceEnabled {
		t.Skip("heap growth: skipped in -race runs")
	}
	cases := []struct {
		name string
		data []byte
	}{
		{"64 MiB of empty rows after Oeni's header", workbook(t, oeniHeader+strings.Repeat("<row/>", 64<<20/6), "")},
		{"4 million empty shared strings", workbook(t, oeniHeader, strings.Repeat("<si/>", 4<<20))},
		{"one 1 MiB shared string 1,000 times", workbook(t, oeniHeader+strings.Repeat(`<row><c t="s"><v>0</v></c></row>`, 1000), "<si><t>"+strings.Repeat("x", 1<<20)+"</t></si>")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body, ct := multipartBody("import.xlsx", c.data)
			var rec *httptest.ResponseRecorder
			mib := peakMiB(func() {
				r := httptest.NewRequest(http.MethodPost, "/convert", body)
				r.Header.Set("Content-Type", ct)
				rec = httptest.NewRecorder()
				New(Options{}).ServeHTTP(rec, r)
			})
			want := "unpacks to more than " + strconv.Itoa(MaxInflated>>20) + " MB"
			if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), want) {
				t.Errorf("status %d; want 413 saying %q", rec.Code, want)
			}
			if mib > 80 {
				t.Errorf("a %d KiB workbook grew the heap by %.0f MiB", len(c.data)>>10, mib)
			}
		})
	}
}

// A workbook within the limit converts: Oeni's own template, filled in.
func TestWorkbookConverts(t *testing.T) {
	data, err := os.ReadFile("../../codec/oeni/testdata/import.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	body, ct := multipartBody("import.xlsx", data)
	r := httptest.NewRequest(http.MethodPost, "/convert", body)
	r.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	New(Options{}).ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Errorf("status %d: %s", rec.Code, rec.Body.String())
	}
}
