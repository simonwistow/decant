package site

import (
	"bytes"
	"encoding/base64"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/simonwistow/decant/codec"
)

func upload(t *testing.T, fields map[string]string, files ...string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := mw.CreateFormFile("files", filepath.Base(f))
		w.Write(data)
	}
	mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/convert", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return r
}

func serve(r *http.Request) *httptest.ResponseRecorder { return serveTheme("", r) }

func serveTheme(theme string, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	New(Options{Version: "test", Theme: theme}).ServeHTTP(w, r)
	return w
}

const fixtures = "../../codec"

var invintory = []string{fixtures + "/invintory/testdata/by-bottle.csv", fixtures + "/invintory/testdata/past-by-bottle.csv"}

var dataURL = regexp.MustCompile(`href="data:([^"]*?);base64,([^"]+)" download="([^"]+)"`)

func TestIndex(t *testing.T) {
	w := serve(httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `action="/convert"`) || !strings.Contains(w.Body.String(), "· test") {
		t.Fatalf("index: %d\n%s", w.Code, w.Body)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP = %q", csp)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff missing")
	}
	if css := serve(httptest.NewRequest(http.MethodGet, "/static/common.css", nil)); css.Code != 200 || !strings.Contains(css.Header().Get("Content-Type"), "text/css") {
		t.Errorf("css: %d %s", css.Code, css.Header().Get("Content-Type"))
	}
	if r := serve(httptest.NewRequest(http.MethodGet, "/readyz", nil)); r.Code != 200 {
		t.Error("readyz")
	}
	if r := serve(httptest.NewRequest(http.MethodGet, "/nope", nil)); r.Code != 404 {
		t.Errorf("unknown path: %d", r.Code)
	}
}

func TestConvert(t *testing.T) {
	w := serve(upload(t, map[string]string{"to": "cellartracker"}, invintory...))
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status %d\n%s", w.Code, body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("result page cacheable")
	}
	for _, want := range []string{"Ready for CellarTracker", "<strong>4</strong>bottles in the cellar", "<strong>3</strong>past bottles", "<strong>4</strong>wines", "Email the file to CellarTracker support", "past-by-bottle.csv"} {
		if !strings.Contains(body, want) {
			t.Errorf("result lacks %q", want)
		}
	}
	m := dataURL.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no download link:\n%s", body)
	}
	if m[1] != "text/csv;charset=utf-8" {
		t.Errorf("type %q", m[1])
	}
	data, err := base64.StdEncoding.DecodeString(html.UnescapeString(m[2])) // the template writes + as &#43;
	if err != nil {
		t.Fatal(err)
	}
	// The download is a real CellarTracker import file holding the bottles.
	ct, _ := codec.Lookup("cellartracker")
	back, _, err := ct.Decode([]codec.File{{Name: m[3], Data: data}})
	if err != nil || len(back.Bottles()) != 7 {
		t.Errorf("download decodes to %v bottles, err %v", len(back.Bottles()), err)
	}
}

// Oeni takes an Excel workbook of the bottles still in the cellar; the
// download is one, and the page says what to do with it.
func TestConvertToOeni(t *testing.T) {
	w := serve(upload(t, map[string]string{"to": "oeni"}, invintory...))
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status %d\n%s", w.Code, body)
	}
	for _, want := range []string{"Ready for Oeni", "Import a file", "<dt>Removed bottles</dt><dd>3</dd>"} {
		if !strings.Contains(body, want) {
			t.Errorf("result lacks %q", want)
		}
	}
	m := dataURL.FindStringSubmatch(body)
	if m == nil || m[1] != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || !strings.HasSuffix(m[3], ".xlsx") {
		t.Fatalf("download link = %.120q", m)
	}
	data, err := base64.StdEncoding.DecodeString(html.UnescapeString(m[2]))
	if err != nil {
		t.Fatal(err)
	}
	oeni, _ := codec.Lookup("oeni")
	back, _, err := oeni.Decode([]codec.File{{Name: m[3], Data: data}})
	if err != nil || len(back.Bottles()) != 4 {
		t.Errorf("download decodes to %v bottles, err %v", len(back.Bottles()), err)
	}
}

// Cellarion, Ploc and Ma Cave à Vins convert both ways: their exports are
// recognised and read, and each download is their own format again,
// holding every bottle. Ploc's three files come with a zip of them all.
func TestConvertNewerApps(t *testing.T) {
	sources := map[string][]string{
		"cellarion": {fixtures + "/cellarion/testdata/export.json"},
		"ploc":      {fixtures + "/ploc/testdata/Vins.csv", fixtures + "/ploc/testdata/Caves.csv", fixtures + "/ploc/testdata/Achats-Consos.csv"},
		"macave":    {fixtures + "/macave/testdata/export-de.csv", fixtures + "/macave/testdata/export-en.csv"},
	}
	for name, files := range sources {
		label := label(name)
		w := serve(upload(t, map[string]string{"to": "cellartracker"}, files...))
		if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, html.EscapeString(label)) || !strings.Contains(body, "Ready for CellarTracker") {
			t.Errorf("from %s: %d\n%.300s", name, w.Code, body)
		}

		w = serve(upload(t, map[string]string{"to": name}, invintory...))
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Ready for "+html.EscapeString(label)) {
			t.Fatalf("to %s: %d\n%.300s", name, w.Code, body)
		}
		var out []codec.File
		for _, m := range dataURL.FindAllStringSubmatch(body, -1) {
			data, err := base64.StdEncoding.DecodeString(html.UnescapeString(m[2]))
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(m[3], ".zip") {
				continue
			}
			out = append(out, codec.File{Name: m[3], Data: data})
		}
		c, _ := codec.Lookup(name)
		if m := c.Detect(out); len(m) != len(out) || len(out) == 0 {
			t.Errorf("to %s: downloads %d, recognised %d", name, len(out), len(m))
			continue
		}
		back, _, err := c.Decode(out)
		if err != nil || len(back.Bottles()) != 7 {
			t.Errorf("to %s: download decodes to %v bottles, err %v", name, back, err)
		}
		if name == "ploc" && (len(out) != 3 || !strings.Contains(body, `download="Vins.zip"`)) {
			t.Errorf("to ploc: %d files, zip offered %v", len(out), strings.Contains(body, ".zip"))
		}
	}
}

// Cave takes a CSV of the bottles still in the cellar, and its export is
// read as one with the import's columns.
func TestConvertCave(t *testing.T) {
	if w := serve(upload(t, map[string]string{"to": "cellartracker"}, fixtures+"/cave/testdata/import.csv")); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Ready for CellarTracker") || !strings.Contains(w.Body.String(), "<span>Cave</span> →") {
		t.Errorf("from Cave: %d\n%.400s", w.Code, w.Body.String())
	}
	w := serve(upload(t, map[string]string{"to": "cave"}, invintory...))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Ready for Cave") || !strings.Contains(body, "Settings, Data, Import CSV") {
		t.Fatalf("status %d\n%.300s", w.Code, body)
	}
	m := dataURL.FindStringSubmatch(body)
	if m == nil || m[3] != "cave-import.csv" {
		t.Fatalf("download link = %.120q", m)
	}
	data, err := base64.StdEncoding.DecodeString(html.UnescapeString(m[2]))
	if err != nil {
		t.Fatal(err)
	}
	cave, _ := codec.Lookup("cave")
	back, _, err := cave.Decode([]codec.File{{Name: m[3], Data: data}})
	if err != nil || len(back.Bottles()) != 4 {
		t.Errorf("download decodes to %v bottles, err %v", len(back.Bottles()), err)
	}
}

func TestConvertReportsLosses(t *testing.T) {
	body := serve(upload(t, map[string]string{"to": "vinocell"}, invintory...)).Body.String()
	if !strings.Contains(body, "What spilled") || !strings.Contains(body, "<dt>Bottle locations</dt><dd>7</dd>") {
		t.Errorf("losses missing:\n%s", body)
	}
}

func TestConvertWithExplicitSource(t *testing.T) {
	w := serve(upload(t, map[string]string{"to": "json", "from": "invintory"}, invintory...))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "decant JSON") {
		t.Errorf("explicit source: %d", w.Code)
	}
}

func TestConvertErrors(t *testing.T) {
	dir := t.TempDir()
	junk := filepath.Join(dir, "notes.txt")
	os.WriteFile(junk, []byte("hello\n"), 0o644)
	cases := []struct {
		name   string
		req    *http.Request
		status int
		msg    string
	}{
		{"unknown target", upload(t, map[string]string{"to": "excel"}, invintory...), 400, "Choose which app"},
		{"no files", upload(t, map[string]string{"to": "json"}), 400, "Choose some files"},
		{"unrecognised", upload(t, map[string]string{"to": "json"}, junk), 422, "don&#39;t look like an export"},
		{"bad source", upload(t, map[string]string{"to": "json", "from": "nope"}, invintory...), 400, "Unknown source"},
		{"not multipart", httptest.NewRequest(http.MethodPost, "/convert", strings.NewReader("x")), 400, "Choose some files"},
	}
	for _, c := range cases {
		w := serve(c.req)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.msg) || !strings.Contains(w.Body.String(), `action="/convert"`) {
			t.Errorf("%s: %d, want %d with %q", c.name, w.Code, c.status, c.msg)
		}
	}
}

func TestLimits(t *testing.T) {
	// Too many files.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("to", "json")
	for range MaxFiles + 1 {
		w, _ := mw.CreateFormFile("files", "x.csv")
		w.Write([]byte("a,b\n"))
	}
	mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/convert", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if w := serve(r); w.Code != 400 || !strings.Contains(w.Body.String(), "at most") {
		t.Errorf("too many files: %d", w.Code)
	}
	// Too big.
	pr, pw := io.Pipe()
	mw = multipart.NewWriter(pw)
	go func() {
		f, _ := mw.CreateFormFile("files", "big.csv")
		chunk := bytes.Repeat([]byte("x"), 1<<20)
		for range MaxBody>>20 + 2 {
			if _, err := f.Write(chunk); err != nil {
				break
			}
		}
		mw.Close()
		pw.Close()
	}()
	r = httptest.NewRequest(http.MethodPost, "/convert", pr)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if w := serve(r); w.Code != 413 || !strings.Contains(w.Body.String(), "MB") {
		t.Errorf("too big: %d", w.Code)
	}
}

func TestCustomLimit(t *testing.T) {
	h := New(Options{MaxBody: 1 << 20})
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	f, _ := mw.CreateFormFile("files", "big.csv")
	f.Write(bytes.Repeat([]byte("x"), 1<<20+1))
	mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/convert", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 || !strings.Contains(w.Body.String(), "more than 1 MB") {
		t.Errorf("custom limit: %d", w.Code)
	}
}

func TestNoFileNamesInLogs(t *testing.T) {
	var logs bytes.Buffer
	h := New(Options{Logger: newTestLogger(&logs)})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, upload(t, map[string]string{"to": "json"}, invintory...))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if strings.Contains(logs.String(), "by-bottle") || strings.Contains(logs.String(), "Riesling") || !strings.Contains(logs.String(), "path=/convert") {
		t.Errorf("logs: %s", logs.String())
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{`C:\Users\x\past.csv`: "past.csv", "/tmp/a/b.csv": "b.csv", "": "file-3", "plain.csv": "plain.csv"} {
		if got := cleanName(in, 2); got != want {
			t.Errorf("cleanName(%q) = %q", in, got)
		}
	}
}

// Every page of every theme must work under the page's own security policy:
// no inline styles (style-src 'self'), nothing loaded from another site
// (fonts are self-hosted), and the theme's own stylesheet.
func TestThemes(t *testing.T) {
	if !ValidTheme("") || !ValidTheme("rack") || ValidTheme("plaid") {
		t.Error("ValidTheme")
	}
	if got := strings.Join(Themes(), ","); got != "rack,spill" {
		t.Errorf("Themes = %s", got)
	}
	external := regexp.MustCompile(`(?:src|href)="(?:https?:)?//[^"]*"`)
	for _, theme := range Themes() {
		pages := map[string]*httptest.ResponseRecorder{
			"index":  serveTheme(theme, httptest.NewRequest(http.MethodGet, "/", nil)),
			"pair":   serveTheme(theme, httptest.NewRequest(http.MethodGet, "/vinocell-to-oeni", nil)),
			"result": serveTheme(theme, upload(t, map[string]string{"to": "vinocell"}, invintory...)),
			"error":  serveTheme(theme, upload(t, map[string]string{"to": "excel"}, invintory...)),
		}
		for name, w := range pages {
			body := w.Body.String()
			if strings.Contains(body, " style=") {
				t.Errorf("%s/%s: inline style attribute, which the CSP blocks", theme, name)
			}
			for _, m := range external.FindAllString(body, -1) {
				if !strings.Contains(m, "github.com/simonwistow/decant") && !strings.Contains(m, `"`+SiteURL) { // a plain link, not a resource
					t.Errorf("%s/%s: loads from another site: %s", theme, name, m)
				}
			}
			if !strings.Contains(body, `href="/static/`+theme+`.css"`) {
				t.Errorf("%s/%s: theme stylesheet missing", theme, name)
			}
			if !strings.Contains(body, `For questions please contact <a href="mailto:support@cellarport.wine">support@cellarport.wine</a>`) {
				t.Errorf("%s/%s: no contact link in the footer", theme, name)
			}
			if !strings.Contains(body, "not affiliated with CellarTracker, InVintory, VinoCell, Cellarion, Ploc, Ma Cave à Vins, Cave or Oeni.") {
				t.Errorf("%s/%s: footer doesn't name every app", theme, name)
			}
		}
		if body := pages["result"].Body.String(); !dataURL.MatchString(body) || !strings.Contains(body, "Bottle locations") || !strings.Contains(body, "Open VinoCell and choose its CSV import.") {
			t.Errorf("%s result page lacks download, losses or steps", theme)
		}
		if body := pages["error"].Body.String(); pages["error"].Code != 400 || !strings.Contains(body, "Choose which app") {
			t.Errorf("%s error page: %d", theme, pages["error"].Code)
		}
		if css := serveTheme(theme, httptest.NewRequest(http.MethodGet, "/static/"+theme+".css", nil)); css.Code != 200 {
			t.Errorf("%s.css: %d", theme, css.Code)
		}
	}
	if !strings.Contains(serveTheme("rack", httptest.NewRequest(http.MethodGet, "/", nil)).Body.String(), `class="slot r"`) {
		t.Error("rack theme has no rack")
	}
	for _, font := range []string{"fraunces-600", "fraunces-italic", "inter", "young-serif"} {
		w := serve(httptest.NewRequest(http.MethodGet, "/static/fonts/"+font+".woff2", nil))
		if w.Code != 200 || w.Body.Len() < 10000 {
			t.Errorf("font %s: %d, %d bytes", font, w.Code, w.Body.Len())
		}
	}
	if csp := serve(httptest.NewRequest(http.MethodGet, "/", nil)).Header().Get("Content-Security-Policy"); !strings.Contains(csp, "font-src 'self'") {
		t.Errorf("CSP lacks font-src: %s", csp)
	}
	defer func() {
		if recover() == nil {
			t.Error("unknown theme didn't panic")
		}
	}()
	New(Options{Theme: "plaid"})
}

func TestParseLoss(t *testing.T) {
	for in, want := range map[string]loss{
		"not exported: bottle locations (651 affected)": {What: "Bottle locations", Count: 651},
		"not exported: wine notes":                      {What: "Wine notes"},
	} {
		if got := parseLoss(in); got != want {
			t.Errorf("parseLoss(%q) = %+v", in, got)
		}
	}
}

// downloadURL's output reaches the page unescaped, as a template.URL, so it
// must never contain anything from the upload but base64.
func TestDownloadURLs(t *testing.T) {
	safe := regexp.MustCompile(`^data:(text/csv;charset=utf-8|application/json|application/zip|application/vnd\.openxmlformats-officedocument\.spreadsheetml\.sheet|application/octet-stream);base64,[A-Za-z0-9+/=]*$`)
	hostile := []byte(`"><script>alert(1)</script>` + "\x00\xff")
	for _, tc := range []struct{ name, typ string }{
		{"cellar.csv", "text/csv;charset=utf-8"},
		{"CELLAR.CSV", "text/csv;charset=utf-8"},
		{"cellar.json", "application/json"},
		{"cellar.zip", "application/zip"},
		{"cellar.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"cellar.xls", "application/octet-stream"},
		{`x" onclick="alert(1).csv`, "text/csv;charset=utf-8"},
		{"<script>", "application/octet-stream"},
	} {
		u := string(downloadURL(tc.name, hostile))
		if !safe.MatchString(u) {
			t.Errorf("downloadURL(%q) = %q: not a constant type and base64", tc.name, u)
		}
		if !strings.HasPrefix(u, "data:"+tc.typ+";base64,") {
			t.Errorf("downloadURL(%q) = %.60q, want type %s", tc.name, u, tc.typ)
		}
	}
}
