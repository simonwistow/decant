package site

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"golang.org/x/text/encoding/unicode"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec/native"
)

func detectReq(t *testing.T, files map[string][]byte) (int, detectResponse) {
	t.Helper()
	var req struct {
		Files []map[string]any `json:"files"`
	}
	for name, head := range files {
		req.Files = append(req.Files, map[string]any{"name": name, "head": head})
	}
	body, _ := json.Marshal(req)
	w := serve(httptest.NewRequest(http.MethodPost, "/detect", bytes.NewReader(body)))
	var res detectResponse
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return w.Code, res
}

// firstLine returns a fixture's header line, as the page's script sends it.
func firstLine(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return data[:i]
	}
	return data
}

func TestDetectFromHeadersOnly(t *testing.T) {
	code, res := detectReq(t, map[string][]byte{
		"by-bottle.csv":      firstLine(t, invintory[0]),
		"past-by-bottle.csv": firstLine(t, invintory[1]),
	})
	if code != 200 || res.Codec != "invintory" || res.Label != "InVintory" || len(res.Files) != 2 {
		t.Fatalf("%d %+v", code, res)
	}
	kinds := map[string]string{}
	for _, f := range res.Files {
		kinds[f.Name] = f.Kind
	}
	if kinds["past-by-bottle.csv"] != "past bottles" || kinds["by-bottle.csv"] != "bottles" {
		t.Errorf("kinds = %v", kinds)
	}

	// A UTF-16 header line (VinoCell), cut where the script cuts it.
	vc, _ := os.ReadFile(fixtures + "/vinocell/testdata/export-wines.csv")
	cut := len(vc)
	for i := 2; i+1 < len(vc); i += 2 {
		if vc[i] == '\n' && vc[i+1] == 0 {
			cut = i
			break
		}
	}
	if _, res := detectReq(t, map[string][]byte{"export-wines.csv": vc[:cut]}); res.Codec != "vinocell" {
		t.Errorf("UTF-16 header: %+v", res)
	}
	utf16, _ := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte("Wine Name,Vintage"))
	if _, res := detectReq(t, map[string][]byte{"x.csv": utf16}); res.Error == "" {
		t.Errorf("unknown UTF-16 header detected: %+v", res)
	}
}

func TestDetectErrors(t *testing.T) {
	if _, res := detectReq(t, map[string][]byte{"notes.txt": []byte("hello")}); !strings.Contains(res.Error, "notes.txt isn't a format") {
		t.Errorf("unknown: %+v", res)
	}
	mixed := map[string][]byte{"a.csv": firstLine(t, invintory[0]), "b.csv": firstLine(t, fixtures+"/cellartracker/testdata/bottle-level.csv")}
	if _, res := detectReq(t, mixed); !strings.Contains(res.Error, "separately") {
		t.Errorf("mixed: %+v", res)
	}
	if code, _ := detectReq(t, map[string][]byte{"big.csv": bytes.Repeat([]byte("x"), MaxHeader+1)}); code != 413 {
		t.Errorf("oversized head: %d", code)
	}
	if code, _ := detectReq(t, map[string][]byte{}); code != 400 {
		t.Errorf("no files: %d", code)
	}
	w := serve(httptest.NewRequest(http.MethodPost, "/detect", strings.NewReader("not json")))
	if w.Code != 400 || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("bad json: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestScriptAndPolicy(t *testing.T) {
	for _, theme := range Themes() {
		body := serveTheme(theme, httptest.NewRequest(http.MethodGet, "/", nil)).Body.String()
		for _, want := range []string{`<script src="/static/app.js" defer></script>`, `class="detected"`, `class="btn-label"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: lacks %s", theme, want)
			}
		}
	}
	csp := serve(httptest.NewRequest(http.MethodGet, "/", nil)).Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "connect-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe") {
		t.Errorf("CSP allows unsafe sources: %s", csp)
	}
	js := serve(httptest.NewRequest(http.MethodGet, "/static/app.js", nil))
	if js.Code != 200 || !strings.Contains(js.Header().Get("Content-Type"), "javascript") {
		t.Errorf("app.js: %d %s", js.Code, js.Header().Get("Content-Type"))
	}
}

// A cellar too big for one VinoCell file comes back as several files and
// a zip of them all, offered first.
func TestZipOfSplitOutput(t *testing.T) {
	c := cellar.New()
	for i := range 501 {
		w, _ := c.AddWine(cellar.Wine{Name: fmt.Sprintf("Wine %d", i), Vintage: 2020})
		c.AddBottle(cellar.Bottle{WineID: w.ID})
	}
	data, err := native.EncodeJSON(c)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/cellar.json"
	os.WriteFile(path, data, 0o644)
	body := serve(upload(t, map[string]string{"to": "vinocell"}, path)).Body.String()
	links := dataURL.FindAllStringSubmatch(body, -1)
	if len(links) != 3 || links[0][3] != "vinocell-import.zip" || links[1][3] != "vinocell-import-1.csv" {
		names := []string{}
		for _, l := range links {
			names = append(names, l[3])
		}
		t.Fatalf("downloads = %v", names)
	}
	raw, err := base64.StdEncoding.DecodeString(html.UnescapeString(links[0][2])) // the template writes + as &#43;
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 2 || zr.File[0].Name != "vinocell-import-1.csv" || zr.File[1].Name != "vinocell-import-2.csv" {
		t.Errorf("zip holds %v", zr.File)
	}
	if !strings.Contains(body, "every file, in one") || !strings.Contains(body, "split into 2 files") {
		t.Error("zip caption or split note missing")
	}
}
