package site

// Everything search engines, answer engines and LLMs read about cellarport
// lives here, shared by every theme: page titles and descriptions, the
// pages for each pair of apps, the questions and answers, structured data
// (JSON-LD), robots.txt, sitemap.xml and llms.txt. Change the wording here
// and every theme, the structured data and llms.txt follow.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// SiteURL is cellarport's canonical address. Every page names its URL
// under it, whichever host served the page.
const SiteURL = "https://www.cellarport.wine"

// SupportEmail is where the footer of every page sends questions.
const SupportEmail = "support@cellarport.wine"

const (
	siteName = "cellarport"
	repoURL  = "https://github.com/simonwistow/decant"
	// shareImage is the picture shown when a page is shared (Open Graph).
	shareImage    = "/static/og.png"
	shareImageAlt = "A wine bottle pouring into a pool of wine, beside the words: move your wine cellar between CellarTracker, InVintory and VinoCell. Convert wine cellars for free at www.cellarport.wine."
)

// summary is the one-paragraph definition of cellarport. It is written to
// be quoted as it stands.
var summary = "cellarport is a free, open-source tool that converts wine cellar exports " + coverage() + ". " +
	"It converts in memory, keeps nothing you upload, and lists anything the new app can't hold. " +
	"It is independent and not affiliated with any of these apps."

// Lengths that link previews and search results show without cutting
// off: TestMetadataLengths holds every indexed page to them, counted as
// served, so an & (sent as &amp;) counts five.
const (
	maxTitle       = 60
	maxDescription = 125
)

// page is what the shared head (templates/shared/meta.html) says about one
// page.
type page struct {
	Path        string // "/" or "/cellartracker-to-invintory"
	Title       string
	Description string
	NoIndex     bool // results and errors: not for search engines
	Schema      any  // JSON-LD, or nil
}

// shareImageURL is the share image's address, versioned by its contents:
// link previews (X, LinkedIn, checkers) cache an image by its URL, so a
// new picture needs a new address to be seen.
var shareImageURL = func() string {
	b, err := staticFS.ReadFile(strings.TrimPrefix(shareImage, "/"))
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return SiteURL + shareImage + "?v=" + hex.EncodeToString(sum[:4])
}()

// URL is the page's canonical URL.
func (p page) URL() string { return SiteURL + p.Path }

// Image is the absolute URL of the share image.
func (p page) Image() string    { return shareImageURL }
func (p page) ImageAlt() string { return shareImageAlt }

// drop is one kind of data an app's import has no place for. Loss is the
// codec's own words in its "not exported" warning (TestDropsMatchCodecs
// keeps the two in step); Text says it for people.
type drop struct {
	Loss string
	Text string
}

// appNames is "CellarTracker, InVintory, VinoCell, …": the apps cellarport
// moves cellars between, which have exports. mainNames is the main ones,
// "CellarTracker, InVintory and VinoCell". importOnlyNames is the apps it
// converts into only, such as "Oeni"; allAppNames is both, as
// "CellarTracker, …, Ma Cave à Vins or Oeni" with "or".
func appNames() string { return joinAnd(apps(false)) }

func mainNames() string { return joinAnd(mainApps()) }

func mainApps() []string {
	var names []string
	for _, f := range formats {
		if f.Main {
			names = append(names, f.Label)
		}
	}
	return names
}

// assumedNames is the apps whose import is assumed to take their export's
// files, as "Ploc and Ma Cave à Vins".
func assumedNames() string {
	var names []string
	for _, f := range formats {
		if f.Assumed {
			names = append(names, f.Label)
		}
	}
	return joinAnd(names)
}

func importOnlyNames() string { return joinAnd(apps(true)) }

func allAppNames(conj string) string {
	return joinWith(append(apps(false), apps(true)...), conj)
}

func apps(importOnly bool) []string {
	var names []string
	for _, f := range formats {
		if f.App && f.ImportOnly == importOnly {
			names = append(names, f.Label)
		}
	}
	return names
}

// coverage is "between CellarTracker, InVintory and VinoCell, and into
// Oeni".
func coverage() string {
	s := "between " + appNames()
	if into := importOnlyNames(); into != "" {
		s += ", and into " + into
	}
	return s
}

func joinAnd(items []string) string { return joinWith(items, "and") }

func joinWith(items []string, conj string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " " + conj + " " + items[len(items)-1]
}

// pair is a move from one app to another, with a page of its own.
type pair struct {
	From, To format
}

// pairs lists every move between two different apps with a main app at
// one end or both, but none out of an app with no export.
func pairs() []pair {
	var out []pair
	for _, from := range formats {
		for _, to := range formats {
			if from.App && !from.ImportOnly && to.App && from.Codec != to.Codec && (from.Main || to.Main) {
				out = append(out, pair{From: from, To: to})
			}
		}
	}
	return out
}

func (p pair) Path() string { return "/" + p.From.Codec + "-to-" + p.To.Codec }
func (p pair) Name() string { return p.From.Label + " to " + p.To.Label }

// Lede introduces the pair's page, under the theme's heading.
func (p pair) Lede() string {
	return fmt.Sprintf("Upload your %s export and download a file ready for %s's importer, with a list of anything %s can't hold. Free, and nothing you upload is kept.",
		p.From.Label, p.To.Label, p.To.Label)
}

// Steps are the whole move, from exporting to importing.
func (p pair) Steps() []string {
	steps := []string{
		"Export from " + p.From.Label + ": " + p.From.Export,
		"Upload every file " + p.From.Label + " gave you here, choose " + p.To.Label + ", and convert.",
	}
	return append(steps, p.To.Steps...)
}

// Drops lists, for people, what the target's import can't hold.
func (p pair) Drops() []string {
	var out []string
	for _, d := range p.To.Drops {
		out = append(out, d.Text)
	}
	return out
}

func (p pair) Title() string { return p.Name() + " converter · " + siteName }

func (p pair) Page() page {
	return page{
		Path:  p.Path(),
		Title: p.Title(),
		Description: fmt.Sprintf("Convert your %s export into a file %s can import. Free, open source, and nothing you upload is kept.",
			p.From.Label, p.To.Label),
		Schema: p.schema(),
	}
}

// qa is one question and its answer, shown on the page and repeated in its
// structured data and in llms.txt.
type qa struct {
	Q, A string
}

// FAQ is the pair page's questions.
func (p pair) FAQ() []qa {
	lower := make([]string, len(p.To.Drops))
	for i, d := range p.To.Drops {
		lower[i] = strings.ToLower(d.Text[:1]) + d.Text[1:]
	}
	return []qa{
		{"Can I move my wine collection from " + p.From.Label + " to " + p.To.Label + "?",
			"Yes. Export your collection from " + p.From.Label + ", upload every file it gives you and choose " + p.To.Label + ". cellarport writes a file in " + p.To.Label + "'s import format and tells you how to import it."},
		{"What doesn't carry over from " + p.From.Label + " to " + p.To.Label + "?",
			p.To.Label + "'s import has no place for " + strings.Join(lower, "; ") + ". After converting, cellarport lists which of these your cellar had and how many bottles or wines each affects."},
		{"How do I export my collection from " + p.From.Label + "?", p.From.Export},
		{"How do I import the converted file into " + p.To.Label + "?", strings.Join(p.To.Steps, " ")},
		freeQA, keptQA,
	}
}

var (
	freeQA = qa{"Is cellarport free?",
		"Yes. There's no account and no charge, and the code is open source under the MIT licence."}
	keptQA = qa{"Is my cellar data stored?",
		"No. Your files are read into memory, converted, and sent back to you in the same page. Nothing is written to disk or kept between requests, and the logs record only the address requested, the status and how long it took."}
)

// homeFAQ is the home page's questions.
func homeFAQ() []qa {
	return []qa{
		{"What is cellarport?", summary},
		{"How do I move my wine cellar to a different app?",
			"Export your collection from the app you use now, upload every file it gives you, and choose the app you're moving to. cellarport writes a file in that app's import format and tells you how to import it."},
		{"Which apps does cellarport work with?",
			appNames() + ", in any direction, and into " + importOnlyNames() + ", which has no export of its own. " +
				assumedNames() + " don't document an import, so cellarport writes the files their own exports write; nobody has tried importing them yet. " +
				"It also reads and writes decant's own JSON and CSV files, which hold everything as a backup."},
		{"Will I lose anything when I switch apps?",
			"Each app keeps different details, so some may not fit. InVintory's import has no place for tasting notes or ratings, VinoCell's has none for bottle locations, Oeni's has none for grapes or drinking windows, and CellarTracker keeps only the latest tasting note on each bottle. After converting, cellarport lists what didn't fit and how many bottles or wines it affects."},
		{"Do bottles I've drunk come across?",
			"Yes, when they're in the export. InVintory exports past bottles separately, and VinoCell exports bottles gone as a file of their own: upload those files too. Cave's and Oeni's imports take only the bottles still in your cellar."},
		freeQA, keptQA,
		{"How large a cellar can I convert?",
			fmt.Sprintf("Up to %d MB of files at once, at most %d files, which is about 30,000 bottles.", MaxBody>>20, MaxFiles)},
		{"Is cellarport affiliated with " + allAppNames("or") + "?",
			"No. cellarport is independent. It reads the export files these apps produce and writes the files their importers accept."},
	}
}

func homePage() page {
	return page{
		Path:        "/",
		Title:       mainNames() + " converter · " + siteName,
		Description: "Free, open-source converter for wine cellar exports: " + strings.Join(mainApps(), ", ") + " and more. Nothing you upload is kept.",
		Schema:      homeSchema(),
	}
}

func resultPage() page {
	return page{Path: "/convert", Title: "Your converted cellar · " + siteName,
		Description: "Your cellar, converted.", NoIndex: true}
}

// --- structured data (schema.org JSON-LD) --------------------------------

type obj = map[string]any

func appSchema() obj {
	return obj{
		"@type":               "WebApplication",
		"@id":                 SiteURL + "/#app",
		"name":                siteName,
		"url":                 SiteURL + "/",
		"description":         summary,
		"applicationCategory": "UtilitiesApplication",
		"operatingSystem":     "Any (runs in a web browser)",
		"browserRequirements": "Works without JavaScript",
		"isAccessibleForFree": true,
		"offers":              obj{"@type": "Offer", "price": "0", "priceCurrency": "USD"},
		"license":             "https://opensource.org/licenses/MIT",
		"isBasedOn":           repoURL,
		"image":               shareImageURL,
		"featureList": []string{
			"Converts wine cellar exports " + coverage(),
			"Detects which app made the files",
			"Lists anything the new app's import can't hold",
			"Keeps nothing you upload",
		},
	}
}

func websiteSchema() obj {
	return obj{"@type": "WebSite", "@id": SiteURL + "/#site", "name": siteName, "url": SiteURL + "/",
		"description": summary, "inLanguage": "en"}
}

func faqSchema(questions []qa) obj {
	var items []obj
	for _, q := range questions {
		items = append(items, obj{"@type": "Question", "name": q.Q,
			"acceptedAnswer": obj{"@type": "Answer", "text": q.A}})
	}
	return obj{"@type": "FAQPage", "mainEntity": items}
}

func homeSchema() obj {
	return obj{"@context": "https://schema.org", "@graph": []obj{websiteSchema(), appSchema(), faqSchema(homeFAQ())}}
}

func (p pair) schema() obj {
	var steps []obj
	for i, s := range p.Steps() {
		steps = append(steps, obj{"@type": "HowToStep", "position": i + 1, "text": s})
	}
	return obj{"@context": "https://schema.org", "@graph": []obj{
		{"@type": "WebPage", "@id": SiteURL + p.Path(), "url": SiteURL + p.Path(), "name": p.Title(),
			"isPartOf": obj{"@id": SiteURL + "/#site"}, "about": obj{"@id": SiteURL + "/#app"}},
		{"@type": "HowTo", "name": "How to move your wine cellar from " + p.Name(),
			"tool": obj{"@id": SiteURL + "/#app"}, "step": steps},
		faqSchema(p.FAQ()),
		{"@type": "BreadcrumbList", "itemListElement": []obj{
			{"@type": "ListItem", "position": 1, "name": siteName, "item": SiteURL + "/"},
			{"@type": "ListItem", "position": 2, "name": p.Name(), "item": SiteURL + p.Path()},
		}},
	}}
}

// --- robots.txt, sitemap.xml, llms.txt -------------------------------------

func robotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "# cellarport welcomes search engines and AI crawlers alike.\nUser-agent: *\nAllow: /\n\nSitemap: %s/sitemap.xml\n", SiteURL)
}

func sitemapXML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`+"\n")
	fmt.Fprintf(w, "  <url><loc>%s/</loc></url>\n", SiteURL)
	for _, p := range pairs() {
		fmt.Fprintf(w, "  <url><loc>%s%s</loc></url>\n", SiteURL, p.Path())
	}
	_, _ = io.WriteString(w, "</urlset>\n")
}

// llmsTxt follows the llms.txt proposal (https://llmstxt.org): a Markdown
// summary of the site for language models, with links to its pages. The
// site is small, so the facts are all here, not only links.
func llmsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n> %s\n\n", siteName, summary)
	fmt.Fprintf(&b, "cellarport is a web page at %s/. Upload the files an app exported, choose the app you're moving to, and download a file in that app's import format, with steps for importing it. It works without JavaScript and needs no account. Its code is part of decant (%s), an MIT-licensed Go library and command-line tool for wine collections.\n\n", SiteURL, repoURL)

	b.WriteString("## Moving between apps\n\n")
	for _, p := range pairs() {
		fmt.Fprintf(&b, "- [%s](%s%s): how to move a wine cellar from %s to %s, and what %s can't hold.\n", p.Name(), SiteURL, p.Path(), p.From.Label, p.To.Label, p.To.Label)
	}

	b.WriteString("\n## What to export from each app\n\n")
	for _, f := range formats {
		if f.App {
			fmt.Fprintf(&b, "- %s: %s\n", f.Label, f.Export)
		}
	}

	b.WriteString("\n## Importing the converted file\n\n")
	for _, f := range formats {
		if f.App {
			fmt.Fprintf(&b, "- %s: %s\n", f.Label, strings.Join(f.Steps, " "))
		}
	}

	b.WriteString("\n## What each app's import can't hold\n\n")
	for _, f := range formats {
		if f.App {
			fmt.Fprintf(&b, "### %s\n\n", f.Label)
			for _, d := range f.Drops {
				fmt.Fprintf(&b, "- %s\n", d.Text)
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("## Questions\n\n")
	for _, q := range homeFAQ() {
		fmt.Fprintf(&b, "### %s\n\n%s\n\n", q.Q, q.A)
	}

	b.WriteString("## Optional\n\n")
	fmt.Fprintf(&b, "- [Source code](%s): decant and cellarport on GitHub.\n", repoURL)
	_, _ = io.WriteString(w, b.String())
}
