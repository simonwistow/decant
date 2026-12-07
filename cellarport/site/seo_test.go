package site

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
)

// richCellar holds something of every kind any app's import can drop, so
// that encoding it makes each codec report every loss it knows.
func richCellar(t *testing.T) *cellar.Cellar {
	t.Helper()
	c := cellar.New()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p, err := c.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
	must(err)
	price, err := cellar.ParseMoney("20.00", "EUR")
	must(err)
	day := cellar.NewDate(2024, 3, 1)
	w, err := c.AddWine(cellar.Wine{
		ProducerID: p.ID, Name: "Invented red", Vintage: 2018, Colour: cellar.ColourRed,
		Origin: cellar.Origin{Country: "France", Region: "Bordeaux", Subregion: "Invented subregion",
			Appellation: "Invented appellation", Vineyard: "Invented vineyard"},
		ABV:         13.5,
		DrinkWindow: &cellar.YearRange{From: 2024, Until: 2030},
		PeakWindow:  &cellar.YearRange{From: 2026, Until: 2028},
		MarketValue: &price,
		Ratings:     []cellar.Rating{{Source: "WA", Score: 93}, {Source: "JR", Score: 17, Max: 20}, {Source: "me", Score: 17, Max: 20}},
		Notes:       "A note about the wine",
		Varietals:   []cellar.Varietal{{Grape: "Merlot"}},
	})
	must(err)
	// A non-vintage orange sparkling wine in a 70cl bottle.
	nv, err := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Invented fizz", Vintage: cellar.NonVintage,
		Colour: cellar.ColourOrange, Style: cellar.StyleSparkling, Origin: cellar.Origin{Country: "France"},
		Ratings: []cellar.Rating{{Source: "me", Score: 4, Max: 5}}})
	must(err)
	_, err = c.AddBottle(cellar.Bottle{WineID: nv.ID, SizeML: 700})
	must(err)
	_, err = c.AddBottle(cellar.Bottle{
		WineID: w.ID, SizeML: 750,
		Location: cellar.Location{Path: []string{"Invented store", "Invented shelf"}, Grid: &cellar.Grid{Row: 1, Column: 2, Depth: 2}},
		Purchase: &cellar.Purchase{Date: &day, DeliveryDate: &day, Price: &price, Source: "A shop",
			Address: "1 High Street", OrderNumber: "123", Note: "Case of six"},
		Tastings: []cellar.Tasting{
			{Note: "Young", Rating: &cellar.Rating{Source: "me", Score: 90}},
			{Note: "Better", Rating: &cellar.Rating{Source: "me", Label: "Loved"}},
		},
		Notes: "A bottle note",
		Tags:  []string{"invented-tag"},
	})
	must(err)
	_, err = c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: 750,
		Removal:  &cellar.Removal{Reason: cellar.RemovalGifted, Note: "To a friend", Recipient: "A friend"},
		Tastings: []cellar.Tasting{{Note: "Shared", Rating: &cellar.Rating{Source: "me", Score: 4, Max: 5}}}})
	must(err)
	// A rack position with no rack named, and a price in another currency
	// than the wine's market value.
	pounds, err := cellar.ParseMoney("15.00", "GBP")
	must(err)
	_, err = c.AddBottle(cellar.Bottle{WineID: w.ID, SizeML: 750, Location: cellar.Location{Grid: &cellar.Grid{Row: 2, Column: 1}},
		Purchase: &cellar.Purchase{Price: &pounds}})
	must(err)
	// No producer and no vintage; and a wine with no bottles.
	orphan, err := c.AddWine(cellar.Wine{Name: "Mystery"})
	must(err)
	_, err = c.AddBottle(cellar.Bottle{WineID: orphan.ID, SizeML: 750})
	must(err)
	_, err = c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Wished for", Vintage: 2020})
	must(err)
	return c
}

// TestDropsMatchCodecs keeps each app's Drops, which the pair pages, their
// structured data and llms.txt describe, in step with what its codec
// actually reports losing.
func TestDropsMatchCodecs(t *testing.T) {
	c := richCellar(t)
	for _, f := range formats {
		if !f.App {
			continue
		}
		enc, err := codec.Lookup(f.Codec)
		if err != nil {
			t.Fatal(err)
		}
		_, rep, err := enc.Encode(c)
		if err != nil {
			t.Fatalf("%s: %v", f.Codec, err)
		}
		var got, want []string
		for _, w := range rep.Warnings {
			if strings.HasPrefix(w.Message, "not exported: ") {
				got = append(got, strings.ToLower(parseLoss(w.Message).What))
			}
		}
		for _, d := range f.Drops {
			want = append(want, strings.ToLower(d.Loss))
		}
		sort.Strings(got)
		sort.Strings(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: codec reports losing\n  %q\nbut Drops says\n  %q", f.Codec, got, want)
		}
	}
}

var (
	ldJSON    = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)
	canonical = regexp.MustCompile(`<link rel="canonical" href="([^"]+)">`)
	titleTag  = regexp.MustCompile(`<title>([^<]*)</title>`)
	formTag   = regexp.MustCompile(`<form [^>]*action="/convert"[^>]*>`)
	// strayTemplate is template syntax that reached the page, such as a
	// {{if}} whose braces were lost.
	strayTemplate = regexp.MustCompile(`\{\{|\}\}|\{(?:if|end|else|range|with|template)\b[^}]*\}`)
	selected      = regexp.MustCompile(`<select (?:id="to" )?name="to" required>\s*(?:<option[^>]*>[^<]*</option>\s*)*?<option value="([a-z]+)" selected>`)
)

// schemaOf parses the page's JSON-LD and returns its @graph's nodes.
func schemaOf(t *testing.T, body string) []map[string]any {
	t.Helper()
	m := ldJSON.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no JSON-LD")
	}
	var doc struct {
		Context string           `json:"@context"`
		Graph   []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(m[1]), &doc); err != nil {
		t.Fatalf("JSON-LD: %v\n%s", err, m[1])
	}
	if doc.Context != "https://schema.org" {
		t.Errorf("@context = %q", doc.Context)
	}
	return doc.Graph
}

func nodeOf(t *testing.T, graph []map[string]any, typ string) map[string]any {
	t.Helper()
	for _, n := range graph {
		if n["@type"] == typ {
			return n
		}
	}
	t.Fatalf("no %s in JSON-LD", typ)
	return nil
}

// visible is the page's text without its structured data, which repeats
// much of it.
func visible(body string) string { return html.UnescapeString(ldJSON.ReplaceAllString(body, "")) }

// checkFAQ checks the page shows every question and answer its FAQPage
// structured data claims.
func checkFAQ(t *testing.T, name, body string, graph []map[string]any, want []qa) {
	t.Helper()
	text := visible(body)
	items, _ := nodeOf(t, graph, "FAQPage")["mainEntity"].([]any)
	if len(items) != len(want) {
		t.Errorf("%s: FAQPage has %d questions, want %d", name, len(items), len(want))
	}
	for _, it := range items {
		q := it.(map[string]any)
		a := q["acceptedAnswer"].(map[string]any)["text"].(string)
		if !strings.Contains(text, q["name"].(string)) || !strings.Contains(text, a) {
			t.Errorf("%s: question not shown on the page: %s", name, q["name"])
		}
	}
}

// head is a page's <head> without the theme's own stylesheet.
func head(body string) string {
	h, _, _ := strings.Cut(body, "</head>")
	var keep []string
	for _, line := range strings.Split(h, "\n") {
		if !strings.Contains(line, "/static/rack.css") && !strings.Contains(line, "/static/spill.css") {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

func TestHomeMetadata(t *testing.T) {
	heads := map[string]string{}
	for _, theme := range Themes() {
		body := serveTheme(theme, httptest.NewRequest(http.MethodGet, "/", nil)).Body.String()
		heads[theme] = head(body)
		if m := formTag.FindString(body); strings.Contains(m, "data-fixed-to") {
			t.Errorf("%s: home form claims a fixed target, so app.js ignores the remembered one: %s", theme, m)
		}
		title := html.UnescapeString(titleTag.FindStringSubmatch(body)[1])
		for _, app := range []string{"CellarTracker", "InVintory", "VinoCell"} {
			if !strings.Contains(title, app) {
				t.Errorf("%s: title %q lacks %s", theme, title, app)
			}
		}
		if m := canonical.FindStringSubmatch(body); m == nil || m[1] != "https://www.cellarport.wine/" {
			t.Errorf("%s: canonical = %v", theme, m)
		}
		for _, want := range []string{`<meta name="description" content="`, `<meta property="og:image" content="https://www.cellarport.wine/static/og.png?v=`,
			`<meta name="twitter:card" content="summary_large_image">`, `href="/static/favicon.svg"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: home lacks %s", theme, want)
			}
		}
		if strings.Contains(body, `name="robots"`) {
			t.Errorf("%s: home is noindex", theme)
		}
		graph := schemaOf(t, body)
		app := nodeOf(t, graph, "WebApplication")
		if app["isAccessibleForFree"] != true || app["description"] != summary {
			t.Errorf("%s: WebApplication = %v", theme, app)
		}
		nodeOf(t, graph, "WebSite")
		checkFAQ(t, theme+"/home", body, graph, homeFAQ())
		if !strings.Contains(visible(body), summary) {
			t.Errorf("%s: the summary isn't on the page", theme)
		}
		for _, p := range pairs() {
			if !strings.Contains(body, `href="`+p.Path()+`"`) {
				t.Errorf("%s: home doesn't link to %s", theme, p.Path())
			}
		}
	}
	// One source for the metadata: every theme's head says the same.
	if heads["spill"] != heads["rack"] {
		t.Errorf("themes' heads differ:\n%s\n---\n%s", heads["spill"], heads["rack"])
	}
}

var metaTag = regexp.MustCompile(`<meta (?:name|property)="([^"]+)" content="([^"]*)">`)

// TestMetadataLengths holds every indexed page's title and description to
// what link previews (X, LinkedIn) and Google's results show without
// cutting off, and checks the Open Graph and X (Twitter) tags repeat them.
func TestMetadataLengths(t *testing.T) {
	paths := []string{"/"}
	for _, p := range pairs() {
		paths = append(paths, p.Path())
	}
	for _, theme := range Themes() {
		for _, path := range paths {
			name := theme + path
			body := serveTheme(theme, httptest.NewRequest(http.MethodGet, path, nil)).Body.String()
			meta := map[string]string{}
			for _, m := range metaTag.FindAllStringSubmatch(body, -1) {
				meta[m[1]] = html.UnescapeString(m[2])
			}
			// Checkers count the page as served, entities and all.
			served := titleTag.FindStringSubmatch(body)[1]
			title := html.UnescapeString(served)
			desc := meta["description"]
			if n := utf8.RuneCountInString(served); n > maxTitle {
				t.Errorf("%s: title is %d characters as served, over %d: %q", name, n, maxTitle, served)
			}
			if n := utf8.RuneCountInString(html.EscapeString(desc)); n == 0 || n > maxDescription {
				t.Errorf("%s: description is %d characters as served, want 1 to %d: %q", name, n, maxDescription, desc)
			}
			for tag, want := range map[string]string{
				"og:title": title, "twitter:title": title,
				"og:description": desc, "twitter:description": desc,
				"twitter:image": shareImageURL, "twitter:image:alt": shareImageAlt,
				"og:image": shareImageURL, "og:image:alt": shareImageAlt,
			} {
				if got, ok := meta[tag]; !ok || got != want {
					t.Errorf("%s: %s = %q (present %v), want %q", name, tag, got, ok, want)
				}
			}
		}
	}
}

func TestPairPages(t *testing.T) {
	ps := pairs()
	// Three main apps each way (6), each to and from Cellarion, Ploc,
	// Ma Cave à Vins and Cave (24), and each into Oeni (3).
	if len(ps) != 33 {
		t.Fatalf("%d pairs, want 33", len(ps))
	}
	for _, p := range ps {
		if p.From.ImportOnly {
			t.Errorf("%s: a page for moving out of an app with no export", p.Path())
		}
		if !p.From.Main && !p.To.Main {
			t.Errorf("%s: a page with no main app", p.Path())
		}
	}
	for _, theme := range Themes() {
		for _, p := range ps {
			name := theme + p.Path()
			w := serveTheme(theme, httptest.NewRequest(http.MethodGet, p.Path(), nil))
			body := w.Body.String()
			if w.Code != 200 {
				t.Errorf("%s: %d", name, w.Code)
				continue
			}
			if m := canonical.FindStringSubmatch(body); m == nil || m[1] != SiteURL+p.Path() {
				t.Errorf("%s: canonical = %v", name, m)
			}
			if title := html.UnescapeString(titleTag.FindStringSubmatch(body)[1]); !strings.HasPrefix(title, p.From.Label+" to "+p.To.Label) {
				t.Errorf("%s: title %q", name, title)
			}
			h1 := html.UnescapeString(body[strings.Index(body, "<h1>"):strings.Index(body, "</h1>")])
			if !strings.Contains(h1, p.From.Label) || !strings.Contains(h1, p.To.Label) {
				t.Errorf("%s: heading %q", name, h1)
			}
			if m := selected.FindStringSubmatch(body); m == nil || m[1] != p.To.Codec {
				t.Errorf("%s: target preselected = %v, want %s", name, m, p.To.Codec)
			}
			if m := formTag.FindString(body); !strings.HasSuffix(m, `" data-fixed-to>`) {
				t.Errorf("%s: form doesn't tell app.js the target is chosen: %s", name, m)
			}
			if strings.Contains(body, `href="`+p.Path()+`"`) {
				t.Errorf("%s: links to itself", name)
			}
			text := visible(body)
			for _, d := range p.To.Drops {
				if !strings.Contains(text, d.Text) {
					t.Errorf("%s: doesn't say it drops %q", name, d.Text)
				}
			}
			graph := schemaOf(t, body)
			steps, _ := nodeOf(t, graph, "HowTo")["step"].([]any)
			if len(steps) != len(p.Steps()) {
				t.Errorf("%s: HowTo has %d steps, want %d", name, len(steps), len(p.Steps()))
			}
			for _, s := range p.Steps() {
				if !strings.Contains(text, s) {
					t.Errorf("%s: step not shown: %s", name, s)
				}
			}
			nodeOf(t, graph, "BreadcrumbList")
			checkFAQ(t, name, body, graph, p.FAQ())
		}
	}
}

func TestPrivatePagesAreNoindex(t *testing.T) {
	for _, theme := range Themes() {
		for name, w := range map[string]*httptest.ResponseRecorder{
			"result": serveTheme(theme, upload(t, map[string]string{"to": "vinocell"}, invintory...)),
			"error":  serveTheme(theme, upload(t, map[string]string{"to": "excel"}, invintory...)),
		} {
			body := w.Body.String()
			if !strings.Contains(body, `<meta name="robots" content="noindex">`) || canonical.MatchString(body) {
				t.Errorf("%s/%s: should be noindex with no canonical", theme, name)
			}
		}
	}
}

func TestCrawlerFiles(t *testing.T) {
	robots := serve(httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if robots.Code != 200 || !strings.HasPrefix(robots.Header().Get("Content-Type"), "text/plain") ||
		!strings.Contains(robots.Body.String(), "Sitemap: https://www.cellarport.wine/sitemap.xml") ||
		strings.Contains(robots.Body.String(), "Disallow: /\n") {
		t.Errorf("robots.txt: %d %s\n%s", robots.Code, robots.Header().Get("Content-Type"), robots.Body)
	}

	sm := serve(httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	var set struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(sm.Body.Bytes(), &set); err != nil || !strings.HasPrefix(sm.Header().Get("Content-Type"), "application/xml") {
		t.Fatalf("sitemap.xml: %v %s", err, sm.Header().Get("Content-Type"))
	}
	if len(set.URLs) != 1+len(pairs()) {
		t.Errorf("sitemap lists %d pages, want %d", len(set.URLs), 1+len(pairs()))
	}
	for _, u := range set.URLs {
		path, ok := strings.CutPrefix(u.Loc, SiteURL)
		if !ok {
			t.Errorf("sitemap URL %s isn't canonical", u.Loc)
			continue
		}
		if w := serve(httptest.NewRequest(http.MethodGet, path, nil)); w.Code != 200 {
			t.Errorf("sitemap URL %s: %d", u.Loc, w.Code)
		}
	}

	llms := serve(httptest.NewRequest(http.MethodGet, "/llms.txt", nil))
	body := llms.Body.String()
	if llms.Code != 200 || !strings.HasPrefix(body, "# cellarport\n\n> "+summary+"\n") {
		t.Errorf("llms.txt doesn't open with its title and summary:\n%.300s", body)
	}
	for _, p := range pairs() {
		if !strings.Contains(body, "]("+SiteURL+p.Path()+")") {
			t.Errorf("llms.txt lacks %s", p.Path())
		}
	}
	for _, q := range homeFAQ() {
		if !strings.Contains(body, q.A) {
			t.Errorf("llms.txt lacks the answer to %q", q.Q)
		}
	}

	if w := serve(httptest.NewRequest(http.MethodGet, "/favicon.ico", nil)); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "\x00\x00\x01\x00") {
		t.Errorf("/favicon.ico: %d, not an icon", w.Code)
	}
	for _, f := range []string{"og.png", "apple-touch-icon.png", "favicon.svg"} {
		if w := serve(httptest.NewRequest(http.MethodGet, "/static/"+f, nil)); w.Code != 200 || w.Body.Len() < 200 {
			t.Errorf("%s: %d, %d bytes", f, w.Code, w.Body.Len())
		}
	}
}

// TestNoStrayTemplateSyntax renders every page and looks for template
// syntax that escaped into the HTML.
func TestNoStrayTemplateSyntax(t *testing.T) {
	paths := []string{"/"}
	for _, p := range pairs() {
		paths = append(paths, p.Path())
	}
	for _, theme := range Themes() {
		pages := map[string]string{
			"result": serveTheme(theme, upload(t, map[string]string{"to": "vinocell"}, invintory...)).Body.String(),
			"error":  serveTheme(theme, upload(t, map[string]string{"to": "excel"}, invintory...)).Body.String(),
		}
		for _, p := range paths {
			pages[p] = serveTheme(theme, httptest.NewRequest(http.MethodGet, p, nil)).Body.String()
		}
		for name, body := range pages {
			if m := strayTemplate.FindString(ldJSON.ReplaceAllString(body, "")); m != "" {
				t.Errorf("%s %s: template syntax in the page: %q", theme, name, m)
			}
		}
	}
}

// TestShareImageURL checks the share image's address changes with the
// picture, so link previews that cache it by URL see a new one, and that
// the address serves the picture.
func TestShareImageURL(t *testing.T) {
	b, err := staticFS.ReadFile("static/og.png")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if want := SiteURL + "/static/og.png?v=" + hex.EncodeToString(sum[:4]); shareImageURL != want {
		t.Errorf("shareImageURL = %s, want %s", shareImageURL, want)
	}
	w := serve(httptest.NewRequest(http.MethodGet, strings.TrimPrefix(shareImageURL, SiteURL), nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), b) {
		t.Errorf("GET %s: %d %s, %d bytes", shareImageURL, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
}
