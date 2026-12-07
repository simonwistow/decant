// Package smoke checks a running cellarport over HTTP, as a visitor, a
// browser's script and a search engine would see it. cmd/smoke runs it
// against every deployed site; smoke_test.go runs it against the handler
// itself, so the checks can't drift from the site.
//
// It uploads only the invented test fixtures in codec/invintory/testdata,
// never real exports, and keeps nothing.
package smoke

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/simonwistow/decant/cellarport/site"
)

// Site is one address cellarport is served at.
type Site struct {
	Name string
	URL  string
}

// Sites lists every deployment, each by its platform's own address and by
// its cellarport.wine name. DEPLOYING.md has the same table.
var Sites = []Site{
	{"Fastly", "https://violently-humorous-seahorse.edgecompute.app"},
	{"Fastly (www)", "https://www.cellarport.wine"},
	{"Fly", "https://cellarport.fly.dev"},
	{"Fly (domain)", "https://fly.cellarport.wine"},
	{"exe.dev", "https://cellarport.exe.xyz"},
	{"exe.dev (domain)", "https://exe.cellarport.wine"},
	{"Railway", "https://cellarport-production.up.railway.app"},
	{"Railway (domain)", "https://railway.cellarport.wine"},
	{"Render", "https://cellarport.onrender.com"},
	{"Render (domain)", "https://render.cellarport.wine"},
}

// Options configure a run.
type Options struct {
	Client *http.Client // nil means a client with a 90-second timeout
	// Fixtures is the directory holding InVintory's invented test exports
	// (by-bottle.csv, past-by-bottle.csv, by-label.csv).
	Fixtures string
	// Version, if set, is the version every page footer must show.
	Version string
	// MinCertDays fails an HTTPS site whose certificate expires sooner.
	MinCertDays int
}

// Check is the outcome of one check.
type Check struct {
	Name string
	Err  error // nil if it passed
}

// Report is what one site gave.
type Report struct {
	Version  string // from the home page's footer
	CertDays int    // days until the certificate expires; -1 for plain HTTP
	Checks   []Check
}

// Failed counts the checks that failed.
func (r Report) Failed() int {
	n := 0
	for _, c := range r.Checks {
		if c.Err != nil {
			n++
		}
	}
	return n
}

type run struct {
	ctx  context.Context
	base string
	o    Options
	rep  *Report
}

// Run checks the cellarport at base, such as https://www.cellarport.wine.
func Run(ctx context.Context, base string, o Options) Report {
	if o.Client == nil {
		// Render's free plan can take most of a minute to wake.
		o.Client = &http.Client{Timeout: 90 * time.Second}
	}
	rep := &Report{CertDays: -1}
	r := &run{ctx: ctx, base: strings.TrimRight(base, "/"), o: o, rep: rep}
	for _, c := range []struct {
		name string
		fn   func() error
	}{
		{"ready", r.ready},
		{"home page", r.home},
		{"pair page", r.pair},
		{"robots.txt", r.robots},
		{"sitemap.xml", r.sitemap},
		{"llms.txt", r.llms},
		{"icons and share image", r.images},
		{"script and styles", r.static},
		{"detect", r.detect},
		{"convert", r.convert},
		{"convert to an Excel workbook (Oeni)", r.convertOeni},
		{"bad target refused", r.badTarget},
		{"quantity bomb refused", r.bomb},
		{"oversized upload refused", r.oversized},
		{"unknown path is 404", r.notFound},
	} {
		rep.Checks = append(rep.Checks, Check{c.name, c.fn()})
	}
	return *rep
}

type response struct {
	status int
	header http.Header
	body   string
}

func (r *run) do(method, path, contentType string, body io.Reader) (response, error) {
	req, err := http.NewRequestWithContext(r.ctx, method, r.base+path, body)
	if err != nil {
		return response{}, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := r.o.Client.Do(req)
	if err != nil {
		return response{}, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		r.rep.CertDays = int(time.Until(res.TLS.PeerCertificates[0].NotAfter).Hours() / 24)
	}
	return response{res.StatusCode, res.Header, string(b)}, err
}

func (r *run) get(path string) (response, error) { return r.do("GET", path, "", nil) }

// want fails unless res has the status and, if contentType is set, a
// Content-Type starting with it.
func want(res response, status int, contentType string) error {
	if res.status != status {
		return fmt.Errorf("status %d, want %d", res.status, status)
	}
	if ct := res.header.Get("Content-Type"); contentType != "" && !strings.HasPrefix(ct, contentType) {
		return fmt.Errorf("Content-Type %q, want %s", ct, contentType)
	}
	return nil
}

func (r *run) ready() error {
	res, err := r.get("/readyz")
	if err != nil {
		return err
	}
	if err := want(res, 200, ""); err != nil {
		return err
	}
	if strings.TrimSpace(res.body) != "ok" {
		return fmt.Errorf("body %q, want ok", res.body)
	}
	if r.o.MinCertDays > 0 && r.rep.CertDays >= 0 && r.rep.CertDays < r.o.MinCertDays {
		return fmt.Errorf("certificate expires in %d days", r.rep.CertDays)
	}
	return nil
}

var (
	canonical = regexp.MustCompile(`<link rel="canonical" href="([^"]+)">`)
	footer    = regexp.MustCompile(`MIT licence · ([^<\s]+)`)
	selected  = regexp.MustCompile(`<option value="([a-z]+)" selected>`)
)

// security checks the headers every page carries.
func security(res response) error {
	if csp := res.header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		return fmt.Errorf("Content-Security-Policy %q", csp)
	}
	if res.header.Get("X-Content-Type-Options") != "nosniff" {
		return fmt.Errorf("no X-Content-Type-Options: nosniff")
	}
	return nil
}

// page checks an indexable page: status, headers, canonical URL, version.
func (r *run) page(path string) (response, error) {
	res, err := r.get(path)
	if err != nil {
		return res, err
	}
	if err := want(res, 200, "text/html"); err != nil {
		return res, err
	}
	if err := security(res); err != nil {
		return res, err
	}
	if m := canonical.FindStringSubmatch(res.body); m == nil || m[1] != site.SiteURL+path {
		return res, fmt.Errorf("canonical %v, want %s", m, site.SiteURL+path)
	}
	if !strings.Contains(res.body, `<script type="application/ld+json">`) {
		return res, fmt.Errorf("no structured data")
	}
	m := footer.FindStringSubmatch(res.body)
	if m == nil {
		return res, fmt.Errorf("no version in the footer")
	}
	if r.o.Version != "" && !sameVersion(m[1], r.o.Version) {
		return res, fmt.Errorf("serves version %s, want %s", m[1], r.o.Version)
	}
	return res, nil
}

// sameVersion reports whether a site serving version got is serving want.
// Past a tag, git describe gives v0.1.0-1-g7b5d49b where Render, which
// shows the commit it deployed, gives 7b5d49b: either form of the same
// commit matches the other.
func sameVersion(got, want string) bool {
	return got == want || strings.HasSuffix(got, "-g"+want) || strings.HasSuffix(want, "-g"+got)
}

func (r *run) home() error {
	res, err := r.get("/")
	if err == nil {
		if m := footer.FindStringSubmatch(res.body); m != nil {
			r.rep.Version = m[1]
		}
	}
	res, err = r.page("/")
	if err != nil {
		return err
	}
	for _, app := range []string{"CellarTracker", "InVintory", "VinoCell"} {
		if t, _, _ := strings.Cut(res.body, "</title>"); !strings.Contains(t, app) {
			return fmt.Errorf("title lacks %s", app)
		}
	}
	if !strings.Contains(res.body, `action="/convert"`) {
		return fmt.Errorf("no upload form")
	}
	return nil
}

func (r *run) pair() error {
	res, err := r.page("/cellartracker-to-invintory")
	if err != nil {
		return err
	}
	if m := selected.FindStringSubmatch(res.body); m == nil || m[1] != "invintory" {
		return fmt.Errorf("target preselected %v, want invintory", m)
	}
	if !strings.Contains(res.body, `" data-fixed-to>`) {
		return fmt.Errorf("form doesn't mark its target as chosen")
	}
	return nil
}

func (r *run) robots() error {
	res, err := r.get("/robots.txt")
	if err != nil {
		return err
	}
	if err := want(res, 200, "text/plain"); err != nil {
		return err
	}
	if !strings.Contains(res.body, "Sitemap: "+site.SiteURL+"/sitemap.xml") || strings.Contains(res.body, "Disallow: /\n") {
		return fmt.Errorf("unexpected robots.txt:\n%s", res.body)
	}
	return nil
}

func (r *run) sitemap() error {
	res, err := r.get("/sitemap.xml")
	if err != nil {
		return err
	}
	if err := want(res, 200, "application/xml"); err != nil {
		return err
	}
	// The home page, six moves between CellarTracker, InVintory and
	// VinoCell, twenty-four to and from Cellarion, Ploc, Ma Cave à Vins
	// and Cave, and three into Oeni.
	if n := strings.Count(res.body, "<loc>"+site.SiteURL+"/"); n != 34 {
		return fmt.Errorf("lists %d canonical pages, want 34", n)
	}
	return nil
}

func (r *run) llms() error {
	res, err := r.get("/llms.txt")
	if err != nil {
		return err
	}
	if err := want(res, 200, "text/plain"); err != nil {
		return err
	}
	if !strings.HasPrefix(res.body, "# cellarport\n\n> ") || !strings.Contains(res.body, site.SiteURL+"/cellartracker-to-invintory") {
		return fmt.Errorf("unexpected llms.txt: %.80q", res.body)
	}
	return nil
}

func (r *run) images() error {
	for _, img := range []struct{ path, ctype, magic string }{
		{"/favicon.ico", "image/", "\x00\x00\x01\x00"},
		{"/static/favicon.svg", "image/svg+xml", "<svg"},
		{"/static/apple-touch-icon.png", "image/png", "\x89PNG"},
		{"/static/og.png", "image/png", "\x89PNG"},
	} {
		res, err := r.get(img.path)
		if err != nil {
			return err
		}
		if err := want(res, 200, img.ctype); err != nil {
			return fmt.Errorf("%s: %w", img.path, err)
		}
		if !strings.HasPrefix(res.body, img.magic) {
			return fmt.Errorf("%s isn't the image it claims", img.path)
		}
	}
	return nil
}

func (r *run) static() error {
	for _, f := range []struct{ path, ctype string }{
		{"/static/app.js", "text/javascript"},
		{"/static/common.css", "text/css"},
		{"/static/fonts/inter.woff2", "font/woff2"},
	} {
		res, err := r.get(f.path)
		if err != nil {
			return err
		}
		if err := want(res, 200, f.ctype); err != nil {
			return fmt.Errorf("%s: %w", f.path, err)
		}
	}
	return nil
}

func (r *run) fixture(name string) ([]byte, error) {
	return fs.ReadFile(os.DirFS(r.o.Fixtures), name)
}

var exports = []string{"by-bottle.csv", "past-by-bottle.csv"}

// detect sends only the files' first lines, as app.js does.
func (r *run) detect() error {
	type file struct {
		Name string `json:"name"`
		Head []byte `json:"head"`
	}
	var req struct {
		Files []file `json:"files"`
	}
	for _, name := range exports {
		data, err := r.fixture(name)
		if err != nil {
			return err
		}
		head, _, _ := bytes.Cut(data, []byte("\n"))
		req.Files = append(req.Files, file{name, head})
	}
	body, _ := json.Marshal(req)
	res, err := r.do("POST", "/detect", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	if err := want(res, 200, "application/json"); err != nil {
		return err
	}
	var got struct{ Codec string }
	if err := json.Unmarshal([]byte(res.body), &got); err != nil || got.Codec != "invintory" {
		return fmt.Errorf("detected %q, want invintory: %w", got.Codec, err)
	}
	return nil
}

// upload posts files to /convert with the given target.
func (r *run) upload(to string, files map[string][]byte) (response, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	// Writes to a bytes.Buffer can't fail.
	_ = mw.WriteField("to", to)
	for name, data := range files {
		w, _ := mw.CreateFormFile("files", name)
		_, _ = w.Write(data)
	}
	_ = mw.Close()
	return r.do("POST", "/convert", mw.FormDataContentType(), &body)
}

func (r *run) exportFiles() (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, name := range exports {
		data, err := r.fixture(name)
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	return files, nil
}

func (r *run) convert() error {
	files, err := r.exportFiles()
	if err != nil {
		return err
	}
	res, err := r.upload("cellartracker", files)
	if err != nil {
		return err
	}
	if err := want(res, 200, "text/html"); err != nil {
		return err
	}
	if !strings.Contains(res.header.Get("Cache-Control"), "no-store") {
		return fmt.Errorf("result may be cached: Cache-Control %q", res.header.Get("Cache-Control"))
	}
	if !strings.Contains(res.body, `download="cellartracker-import.csv"`) {
		return fmt.Errorf("no cellartracker-import.csv download")
	}
	if !strings.Contains(res.body, `<meta name="robots" content="noindex">`) {
		return fmt.Errorf("result page isn't noindex")
	}
	return nil
}

// convertOeni converts to Oeni, whose import is an Excel workbook.
func (r *run) convertOeni() error {
	files, err := r.exportFiles()
	if err != nil {
		return err
	}
	res, err := r.upload("oeni", files)
	if err != nil {
		return err
	}
	if err := want(res, 200, "text/html"); err != nil {
		return err
	}
	if !strings.Contains(res.body, `href="data:application/vnd.openxmlformats-officedocument.spreadsheetml.sheet;base64,UEsD`) || !strings.Contains(res.body, `download="oeni-import.xlsx"`) {
		return fmt.Errorf("no oeni-import.xlsx workbook download")
	}
	return nil
}

func (r *run) badTarget() error {
	files, err := r.exportFiles()
	if err != nil {
		return err
	}
	res, err := r.upload("excel", files)
	if err != nil {
		return err
	}
	return want(res, 400, "text/html")
}

// bomb asks for a billion bottles in one short row.
func (r *run) bomb() error {
	src, err := r.fixture("by-label.csv")
	if err != nil {
		return err
	}
	lines := strings.SplitN(string(src), "\n", 3)
	header, row := lines[0], lines[1]
	q := -1
	for i, c := range strings.Split(strings.TrimPrefix(header, "\ufeff"), ",") {
		if c == "Quantity" {
			q = i
		}
	}
	cells := strings.Split(row, ",") // the fixture's first row has no quoted commas before Quantity
	if q < 0 || q >= len(cells) {
		return fmt.Errorf("by-label.csv has no Quantity column")
	}
	cells[q] = "1000000000"
	res, err := r.upload("vinocell", map[string][]byte{"by-label.csv": []byte(header + "\n" + strings.Join(cells, ",") + "\n")})
	if err != nil {
		return err
	}
	if res.status != 422 || !strings.Contains(res.body, "too many bottles") {
		return fmt.Errorf("status %d; want 422 saying too many bottles", res.status)
	}
	return nil
}

func (r *run) oversized() error {
	junk := make([]byte, site.MaxBody+64<<10)
	rand.Read(junk) // incompressible, in case anything on the way compresses
	res, err := r.upload("vinocell", map[string][]byte{"big.csv": junk})
	if err != nil {
		return err
	}
	if res.status != 413 {
		return fmt.Errorf("status %d for %s bytes; want 413", res.status, strconv.Itoa(len(junk)))
	}
	return nil
}

func (r *run) notFound() error {
	res, err := r.get("/no-such-page")
	if err != nil {
		return err
	}
	return want(res, 404, "")
}
