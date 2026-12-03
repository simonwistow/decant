package site

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

// bigExport builds an InVintory by-bottle export of n bottles by repeating
// the fixture's rows.
func bigExport(t testing.TB, n int) []byte {
	src, err := os.ReadFile("../../codec/invintory/testdata/by-bottle.csv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(src), "\ufeff")), "\n")
	var b strings.Builder
	b.WriteString("\ufeff" + lines[0] + "\n")
	for i := range n {
		b.WriteString(lines[1+i%(len(lines)-1)] + "\n")
	}
	return []byte(b.String())
}

func convertRequest(t testing.TB, data []byte, to string) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("to", to)
	w, _ := mw.CreateFormFile("files", "by-bottle.csv")
	w.Write(data)
	mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/convert", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	New(Options{}).ServeHTTP(rec, r)
	return rec
}

func BenchmarkConvert20k(b *testing.B) {
	data := bigExport(b, 20000)
	b.ReportAllocs()
	for b.Loop() {
		if rec := convertRequest(b, data, "vinocell"); rec.Code != 200 {
			b.Fatal(rec.Code)
		}
	}
}

// TestAllocationBudget guards against per-row waste creeping back. A
// 20,000-bottle conversion allocated 87 MiB before rows were streamed,
// names folded once, date layouts chosen by shape and the type replacer
// built once; it now allocates about 43 MiB.
func TestAllocationBudget(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("allocation budget: skipped in -short and -race runs")
	}
	data := bigExport(t, 20000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rec := convertRequest(t, data, "vinocell")
	runtime.ReadMemStats(&after)
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	got := float64(after.TotalAlloc-before.TotalAlloc) / (1 << 20)
	allocs := after.Mallocs - before.Mallocs
	t.Logf("20,000 bottles from %.1f MiB: %.1f MiB in %d allocations", float64(len(data))/(1<<20), got, allocs)
	if got > 48 || allocs > 540_000 {
		t.Errorf("allocated %.1f MiB in %d allocations; budget is 48 MiB and 540,000", got, allocs)
	}
}

// TestUploadLimitFitsSmallServers ties MaxBody to memory: the largest upload
// allowed must convert within a budget that leaves room for a second one on
// a 256 MB server. At the old 20 MB limit a conversion peaked at 135-190 MiB
// of heap; raising MaxBody that far now also trips MaxBottles.
func TestUploadLimitFitsSmallServers(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("allocation budget: skipped in -short and -race runs")
	}
	sample := bigExport(t, 1000)
	n := int(float64(MaxBody-64<<10) / float64(len(sample)) * 1000)
	data := bigExport(t, n)
	if len(data) > MaxBody {
		t.Fatalf("test export is %d bytes, over MaxBody", len(data))
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rec := convertRequest(t, data, "vinocell")
	runtime.ReadMemStats(&after)
	if rec.Code != 200 {
		t.Fatalf("a %d-byte upload: status %d", len(data), rec.Code)
	}
	got := float64(after.TotalAlloc-before.TotalAlloc) / (1 << 20)
	t.Logf("%d bottles in %.1f MB: %.1f MiB allocated", n, float64(len(data))/1e6, got)
	if got > 100 {
		t.Errorf("the largest allowed upload allocated %.0f MiB; budget is 100 MiB", got)
	}
}
