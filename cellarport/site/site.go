// Package site is cellarport: a web page that converts a wine collection
// exported from one cellar app into another app's import format.
//
// It stores nothing. Uploaded files are read into memory, converted, and
// the results are returned inside the response page as download links
// (data: URLs), so no file is ever written to disk or kept between
// requests. Logs record only the request line, status and timing.
//
// The same handler runs as a normal server (cmd/server) and on Fastly
// Compute (cmd/edge). It has two looks, chosen with [Options.Theme]: "spill"
// (the default), a bottle pouring into a pool of wine, and "rack", a wine
// rack at night with the form as a label.
package site

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/simonwistow/decant/codec"
	_ "github.com/simonwistow/decant/codec/all"
)

// lowerBottleLimit lowers codec.MaxBottles and codec.MaxInflated, once,
// before any decode.
var lowerBottleLimit sync.Once

// Limits on what one conversion may upload.
const (
	// MaxBody is the whole request, about 30,000 bottles. Memory sets it:
	// a 4 MB upload peaks at about 36 MiB more heap, and a 20 MB one at
	// 135-190 MiB, too much for two at once on a 256 MB server. On Fastly
	// Compute, under Viceroy, a Go program starts at about 37 MiB of
	// WebAssembly heap and a 2.7 MB export (20,000 bottles) peaks at 71.5 MiB.
	MaxBody  = 4 << 20
	MaxFiles = 20
	// MaxBottles is what any upload may ask for, however large its quantity
	// columns; about 25 MiB of bottles. A 4 MB upload holds no more than
	// about 30,000 bottles one per row. [New] lowers [codec.MaxBottles] to it.
	MaxBottles = 50_000
	// MaxInflated is how far a compressed upload, such as an .xlsx
	// workbook (a zip), may expand while it is read; past it the upload is
	// refused as too large. [New] lowers [codec.MaxInflated] to it. Memory
	// sets it: decant counts what a workbook costs in memory, not only its
	// bytes. At this limit a 30,000-row workbook as decant writes Oeni's
	// (about 1 MB) peaks at about 35 MiB more heap, as a 4 MB CSV does, and
	// no workbook built to expand has gone past about 60 MiB (measured
	// natively, not under Viceroy).
	MaxInflated = 32 << 20
)

//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// DefaultTheme is the look used when [Options.Theme] is empty.
const DefaultTheme = "spill"

// themes maps each theme's name to its parsed pages. A theme is a folder
// under templates/ holding layout.html, index.html and result.html, plus
// static/<name>.css. Every theme also gets templates/shared: the head's
// metadata and the sections whose words come from seo.go.
var themes = func() map[string]*template.Template {
	funcs := template.FuncMap{"label": label, "rack": rackSlots,
		"apps":    func() string { return allAppNames("or") },
		"sources": func() string { return joinWith(apps(false), "or") },
		"into":    importOnlyNames, "support": func() string { return SupportEmail }}
	out := map[string]*template.Template{}
	for _, name := range []string{"spill", "rack"} {
		out[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(templateFS, "templates/shared/*.html", "templates/"+name+"/*.html"))
	}
	return out
}()

// Themes lists the available themes, sorted.
func Themes() []string {
	names := make([]string, 0, len(themes))
	for n := range themes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ValidTheme reports whether name is a theme ("" counts, as the default).
func ValidTheme(name string) bool {
	_, ok := themes[name]
	return ok || name == ""
}

// rackSlots is the pattern of the rack theme's bottle ends, row by row:
// r red, g white (gold), p rosé, e an empty slot.
func rackSlots() []string {
	const pattern = "rrgerp" + "gerrge" + "erprgr" + "rgeerg" + "prrger" + "egrpre"
	out := make([]string, len(pattern))
	for i, c := range pattern {
		out[i] = string(c)
	}
	return out
}

// formats describes each codec for people: its name, how to get an export
// out of the app, and what to do with a converted file.
type format struct {
	Codec string
	Label string
	App   bool // a cellar app, as opposed to decant's own formats
	// Main marks the most used apps: the home page's title names them,
	// and every page for a move between two apps has one at one end.
	Main bool
	// ImportOnly marks an app with no export: cellarport converts into it
	// but offers no pages for moving out of it.
	ImportOnly bool
	// Assumed marks an app whose import isn't documented: cellarport
	// writes what its export writes, and its steps say so.
	Assumed bool
	Export  string   // how to export from the app
	Steps   []string // how to import a converted file into the app
	Drops   []drop   // what the app's import has no place for (seo.go)
	Default bool
}

var formats = []format{
	{Codec: "cellartracker", Label: "CellarTracker", App: true, Main: true,
		Export: "On the desktop site, open a bottle-level view (or use WebQuery with Table=Bottles) and choose Export, CSV. A My Cellar list works too, without locations.",
		Steps: []string{
			"Email the file to CellarTracker support with your username and ask for a bulk import.",
			"Their staff match each wine by hand, which takes a day or two.",
			"Check the matches they send back, then import.",
		},
		Drops: []drop{
			{"all but the latest tasting note", "All but the latest tasting note on each bottle"},
			{"ratings other than WA, WS and WE", "Critic scores other than Wine Advocate, Wine Spectator and Wine Enthusiast"},
			{"ratings without a numeric score", "Your ratings that have no numeric score, such as \u201cLoved\u201d"},
			{"peak windows", "Peak drinking windows (the drinking window itself comes across)"},
			{"tags", "Bottle tags"},
			{"purchase addresses and order numbers", "Purchase addresses and order numbers"},
			{"vintages (unknown; CellarTracker requires one)", "Unknown vintages (CellarTracker requires one)"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		},
		Default: true},
	{Codec: "invintory", Label: "InVintory", App: true, Main: true,
		Export: "Collection, Download CSV, grouped by bottle. Do the same from Past bottles to include what you've drunk.",
		Steps: []string{
			"On app.invintory.com open Bottles, Import, Import spreadsheet.",
			"Upload this file and submit it.",
			"InVintory's team matches the wines, which can take up to a week.",
		},
		Drops: []drop{
			{"tasting notes and ratings", "Tasting notes and your ratings of them"},
			{"wine ratings", "Critic and community ratings"},
			{"wine notes", "Notes about a wine"},
			{"drinking windows (InVintory supplies its own)", "Drinking windows (InVintory supplies its own)"},
			{"country, region and appellation (InVintory matches wines itself)", "Country, region and appellation (InVintory matches each wine itself)"},
			{"removal reasons and notes", "Why a bottle left the cellar, and notes about it"},
			{"purchase addresses, notes, order numbers and delivery dates", "Purchase addresses, notes, order numbers and delivery dates"},
			{"tags", "Bottle tags"},
			{"removed bottles with no removal date (dated today, because InVintory needs a date)", "Removal dates that were never recorded (InVintory needs one, so those bottles are dated the day you convert)"},
			{"wines with no producer (InVintory requires one)", "Wines with no producer (InVintory requires one)"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		}},
	{Codec: "vinocell", Label: "VinoCell", App: true, Main: true,
		Export: "Use VinoCell's CSV export and upload all the files it produces: wines, bottles stored, bottles gone and ratings.",
		Steps: []string{
			"Open VinoCell and choose its CSV import.",
			"Pick the downloaded file.",
			"VinoCell takes up to 500 wines per file; a larger cellar comes as several files, so import each one.",
		},
		Drops: []drop{
			{"bottle locations", "Bottle locations"},
			{"purchase details", "Purchase details"},
			{"removal dates, reasons and notes", "When and why a bottle left the cellar, and notes about it"},
			{"bottle notes and tags", "Bottle notes and tags"},
			{"tasting ratings", "Your ratings on tasting notes"},
			{"all but one tasting note per wine", "All but one tasting note per wine"},
			{"wine ratings", "Critic and community ratings"},
			{"price currencies (VinoCell assumes its own)", "Price currencies (VinoCell assumes its own)"},
		}},
	{Codec: "cellarion", Label: "Cellarion", App: true,
		Export: "In Settings, choose Take your cellars with you and export all your cellars. Upload the data.json file; if you downloaded the zip, upload the data.json inside it.",
		Steps: []string{
			"In Cellarion, open the cellar the bottles go into, and choose ⋮, Import Bottles.",
			"Upload the downloaded JSON file.",
			"Check the list, then press Import at the bottom.",
		},
		Drops: []drop{
			{"orange wines (Cellarion has no orange)", "Orange as a colour (Cellarion has no orange wine)"},
			{"ratings other than your own out of 5, 20 or 100", "Critic ratings, and your ratings out of anything but 5, 20 or 100"},
			{"tastings and reviews", "Tasting notes (the rating given when a bottle was drunk comes across)"},
			{"wine notes", "Notes about a wine (bottle notes come across)"},
			{"market values", "Market values"},
			{"peak windows", "Peak drinking windows (the drinking window itself comes across)"},
			{"alcohol levels", "Alcohol levels"},
			{"subregions (Cellarion has one of appellation and subregion)", "Subregions, when there's an appellation too"},
			{"vineyards, designations and classifications", "Vineyards, designations and classifications"},
			{"purchase addresses, order numbers, notes and delivery dates", "Purchase addresses, order numbers, notes and delivery dates"},
			{"rack depths", "How deep in a rack a bottle sits"},
			{"rack positions without a rack", "Rack positions with no rack named"},
			{"recipients and sale prices", "Who a bottle went to, and what it sold for"},
			{"tags", "Bottle tags"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		}},
	{Codec: "ploc", Label: "Ploc", App: true, Assumed: true,
		Export: "Use Ploc's export and upload every file it gives you together: the wines file, the cellars file and the purchases and consumptions file.",
		Steps: []string{
			"Ploc's import isn't documented, so cellarport writes the same three files Ploc's own export does and assumes Ploc imports them. Nobody has tried it yet.",
			"Import the three files with Ploc's import, if your version has one.",
		},
		Drops: []drop{
			{"colours and styles Ploc doesn't have", "Colours and styles Ploc doesn't have, such as orange wine"},
			{"bottle sizes Ploc may not name", "Bottle sizes Ploc may not name, such as 70cl"},
			{"ratings other than your own", "Critic and community ratings"},
			{"ratings on another scale (rescaled to 100)", "Your ratings on different scales (all are rescaled to 100)"},
			{"ratings of single bottles", "Your ratings of single bottles (their tasting notes come across)"},
			{"tastings of bottles still held", "Tasting notes on bottles still in the cellar"},
			{"peak windows", "Peak drinking windows (the drinking window itself comes across)"},
			{"the currency of market values", "The currency of market values"},
			{"subregions (Ploc has one of appellation and subregion)", "Subregions, when there's an appellation too"},
			{"vineyards", "Vineyards"},
			{"purchase addresses, order numbers, notes and delivery dates", "Purchase addresses, order numbers, notes and delivery dates"},
			{"removals other than drinking and selling (recorded as drunk)", "Bottles given away or lost (Ploc records them as drunk)"},
			{"recipients", "Who a bottle went to"},
			{"locations without a row and column", "Locations without a row and column"},
			{"rack depths", "How deep in a rack a bottle sits"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		}},
	{Codec: "macave", Label: "Ma Cave à Vins", App: true, Assumed: true,
		Export: "Use the app's CSV export (the app is also called My wines cellar) and upload the file as it is. German, English and French column names are read.",
		Steps: []string{
			"Ma Cave à Vins's import isn't documented, so cellarport writes a file like the app's own export, with English column names, and assumes the app imports it. Nobody has tried it yet.",
			"Import the file with the app's import, if your version has one.",
		},
		Drops: []drop{
			{"orange wines, sake and other styles the app's categories don't name", "Orange wine, sake and other styles the app's categories don't name"},
			{"ratings other than one of your own", "Critic ratings, and all but one of your own ratings of a wine"},
			{"tastings and bottle notes", "Tasting notes and notes on single bottles"},
			{"drinking windows", "Drinking windows"},
			{"vineyards, designations and classifications", "Vineyards, designations and classifications"},
			{"rack positions (the app's location is one text)", "Rack positions (the app's location is one piece of text)"},
			{"purchase dates, shops and other purchase details", "Purchase dates, shops and other purchase details (the price comes across)"},
			{"market values in a currency other than the price's", "Market values in a currency other than the price's"},
			{"how and when bottles left (the app counts them as consumed)", "When, why and to whom bottles left (the app counts them as consumed)"},
			{"tags", "Bottle tags"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		}},
	{Codec: "cave", Label: "Cave", App: true,
		Export: "In Cave, open Settings, Data, Export CSV, and upload the file. Cave doesn't publish the export's columns: cellarport assumes they're the ones its import takes, and nobody has tried one yet. Bottles you've drunk may read as still in the cellar.",
		Steps: []string{
			"Put the downloaded CSV file where your iPhone or iPad can open it, such as iCloud Drive.",
			"In Cave, open Settings, Data, Import CSV, and choose the file.",
			"A cellar of more than 5,000 lines comes as several files: import each one.",
		},
		Drops: []drop{
			{"removed bottles", "Bottles you've drunk or that have otherwise left the cellar"},
			{"bottle notes, tastings and ratings (Cave imports none)", "Bottle notes, tasting notes and your ratings of them"},
			{"wine ratings and notes", "Critic ratings, your ratings of a wine, and notes about it"},
			{"market values", "Market values"},
			{"peak windows", "Peak drinking windows (the drinking window itself comes across)"},
			{"alcohol levels", "Alcohol levels"},
			{"subregions (Cave has one of appellation and subregion)", "Subregions, when there's an appellation too"},
			{"vineyards and designations", "Vineyards and designations"},
			{"purchase dates and other purchase details", "Purchase dates and other purchase details (the price and shop come across)"},
			{"price currencies (Cave records none)", "Price currencies (Cave records none)"},
			{"parts of locations Cave can't hold (depth, rows or slots past 40, rack names past 40 characters)", "Parts of a location Cave can't hold: depth in a rack, rows or slots past 40, rack names past 40 characters"},
			{"colours of sparkling, sweet and fortified wines (Cave keeps the style)", "The colour of sparkling, sweet and fortified wines (Cave keeps the style)"},
			{"orange wines, other styles and unknown colours (Cave reads them as red)", "Orange wine, other styles and unknown colours (Cave reads them as red)"},
			{"bottles of unknown vintage (Cave skips lines without one)", "Bottles of unknown vintage (Cave skips lines without one)"},
			{"tags", "Bottle tags"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		}},
	{Codec: "oeni", Label: "Oeni", App: true, ImportOnly: true,
		Export: "Oeni has no export of its own, so cellarport converts into Oeni but not out of it.",
		Steps: []string{
			"Open the downloaded Excel file. Oeni requires a type, a winery and an appellation or region for every wine: fill in any left blank. Each bottle's cellar is the first part of its location, or “Cellar” when it had none.",
			"On web.oeni.app, open your profile and choose Import a file.",
			"Upload the Excel file.",
		},
		Drops: []drop{
			{"removed bottles", "Bottles you've drunk or that have otherwise left the cellar"},
			{"places within a cellar (Oeni's import takes the cellar only)", "Places within a cellar, such as racks, shelves and bins (Oeni's import takes the cellar only)"},
			{"tasting notes and ratings", "Tasting notes and your ratings of them"},
			{"wine ratings", "Critic and community ratings"},
			{"wine notes", "Notes about a wine (bottle notes come across)"},
			{"grapes", "Grapes"},
			{"drinking windows", "Drinking windows"},
			{"market values", "Market values"},
			{"all but the most specific of appellation, region and country", "All but the most specific of appellation, region and country"},
			{"purchase dates, sources and other purchase details", "Purchase dates, shops and other purchase details (the price comes across)"},
			{"price currencies (Oeni assumes its own)", "Price currencies (Oeni assumes its own)"},
			{"tags", "Bottle tags"},
			{"bottle sizes Oeni doesn't list (the nearest is written)", "Bottle sizes Oeni doesn't list, such as 70cl (the nearest size is written)"},
			{"colours and styles Oeni's types can't express", "Colours and styles Oeni's types can't express, such as orange sparkling wine"},
			{"non-vintage marks (Oeni's vintage is a year)", "Non-vintage marks (Oeni's vintage is a year, so it is left blank)"},
			{"types (unknown; Oeni requires one)", "Wines with no colour or style recorded (Oeni requires a type)"},
			{"wineries (none recorded; Oeni requires one)", "Wines with no producer (Oeni requires a winery)"},
			{"appellations or regions (none recorded; Oeni requires one)", "Wines with no appellation, region or country (Oeni requires one)"},
			{"wines with no bottles", "Wines with no bottles, such as a wish list"},
		}},
	{Codec: "json", Label: "decant JSON",
		Export: "A file saved by decant.",
		Steps:  []string{"Keep it as a complete backup, or open it with the decant command-line tool."}},
	{Codec: "csv", Label: "decant CSV",
		Export: "A file saved by decant.",
		Steps:  []string{"Open it in a spreadsheet: it holds everything, one row per bottle."}},
}

func formatFor(name string) (format, bool) {
	for _, f := range formats {
		if f.Codec == name {
			return f, true
		}
	}
	return format{}, false
}

func label(name string) string {
	if f, ok := formatFor(name); ok {
		return f.Label
	}
	return name
}

// Options configure the handler.
type Options struct {
	Logger *slog.Logger // nil discards logs
	// Version is shown in the page footer.
	Version string
	// MaxBody limits the upload size in bytes; 0 means [MaxBody].
	MaxBody int64
	// Theme picks the look, one of [Themes]; empty means [DefaultTheme].
	Theme string
}

// New returns cellarport's HTTP handler. It panics on a theme that
// [ValidTheme] rejects; check configuration with it first.
func New(opts Options) http.Handler {
	if opts.Theme == "" {
		opts.Theme = DefaultTheme
	}
	pages, ok := themes[opts.Theme]
	if !ok {
		panic(fmt.Sprintf("site: unknown theme %q (have %s)", opts.Theme, strings.Join(Themes(), ", ")))
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.MaxBody == 0 {
		opts.MaxBody = MaxBody
	}
	lowerBottleLimit.Do(func() {
		if codec.MaxBottles > MaxBottles {
			codec.MaxBottles = MaxBottles
		}
		if codec.MaxInflated > MaxInflated {
			codec.MaxInflated = MaxInflated
		}
	})
	s := &server{opts: opts, pages: pages}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	for _, p := range pairs() {
		mux.HandleFunc("GET "+p.Path(), func(w http.ResponseWriter, r *http.Request) { s.pairPage(w, p) })
	}
	mux.HandleFunc("GET /robots.txt", robotsTxt)
	mux.HandleFunc("GET /sitemap.xml", sitemapXML)
	mux.HandleFunc("GET /llms.txt", llmsTxt)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, staticFS, "static/favicon.ico")
	})
	mux.HandleFunc("POST /convert", s.convert)
	mux.HandleFunc("POST /detect", s.detect)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.Handle("GET /static/", http.FileServerFS(staticFS))
	return s.middleware(mux)
}

type server struct {
	opts  Options
	pages *template.Template
}

// statusWriter records the status for the access log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		// Only the request line, status and timing: never file names or contents.
		s.opts.Logger.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"ms", time.Since(start).Milliseconds())
	})
}

// indexData fills the form page: the home page, a pair's page (Pair set),
// or the form again with an error.
type indexData struct {
	Page    page
	Formats []format
	Pair    *pair  // the move this page is about; nil on the home page
	Pairs   []pair // every move, for links
	FAQ     []qa
	Version string
	Error   string
}

func (s *server) homeData(errMsg string) indexData {
	return indexData{Page: homePage(), Formats: formats, Pairs: pairs(), FAQ: homeFAQ(), Version: s.opts.Version, Error: errMsg}
}

func (s *server) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.pages.ExecuteTemplate(&buf, name, data); err != nil {
		s.opts.Logger.Error("template", "name", name, "err", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) // the status is sent; a failed write means the client left
}

func (s *server) index(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "index.html", s.homeData(""))
}

func (s *server) pairPage(w http.ResponseWriter, p pair) {
	d := s.homeData("")
	d.Page, d.Pair, d.FAQ = p.Page(), &p, p.FAQ()
	s.render(w, http.StatusOK, "index.html", d)
}

// download is one converted file, embedded in the page.
type download struct {
	All  bool // a zip of all the other files
	Name string
	Ext  string       // "CSV", "JSON": shown on the file icon
	URL  template.URL // data: URL
	Size string
}

// loss is one kind of data the target format couldn't hold.
type loss struct {
	What  string
	Count int // entities affected; 0 if the report didn't say
}

var affected = regexp.MustCompile(`^(.*) \((\d+) affected\)$`)

// parseLoss splits a codec's "not exported: X (N affected)" warning.
func parseLoss(msg string) loss {
	msg = strings.TrimPrefix(msg, "not exported: ")
	l := loss{What: msg}
	if m := affected.FindStringSubmatch(msg); m != nil {
		l.What = m[1]
		l.Count, _ = strconv.Atoi(m[2])
	}
	if l.What != "" {
		l.What = strings.ToUpper(l.What[:1]) + l.What[1:]
	}
	return l
}

type fileMatch struct {
	Name, Kind string
}

type resultData struct {
	Page                       page
	From, To                   format
	Files                      []fileMatch
	Wines, Bottles, Kept, Past int
	DecodeWarnings             []string
	Losses                     []loss
	Downloads                  []download
	Version                    string
}

// uploadError is a problem with what the user sent, shown on the form page.
type uploadError struct {
	status int
	msg    string
}

func (e *uploadError) Error() string { return e.msg }

func (s *server) fail(w http.ResponseWriter, err error) {
	var ue *uploadError
	if !errors.As(err, &ue) {
		s.opts.Logger.Error("convert", "err", err)
		ue = &uploadError{http.StatusInternalServerError, "Something went wrong converting those files."}
	}
	d := s.homeData(ue.msg)
	d.Page.NoIndex = true
	s.render(w, ue.status, "index.html", d)
}

// readUpload reads the form without touching disk: multipart parts are
// streamed into memory within MaxBody and MaxFiles.
func readUpload(w http.ResponseWriter, r *http.Request, limit int64) (files []codec.File, to, from string, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	tooBigMsg := fmt.Sprintf("That's more than %d MB; upload fewer or smaller files.", limit>>20)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, "", "", &uploadError{http.StatusBadRequest, "Choose some files to convert."}
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return nil, "", "", &uploadError{http.StatusRequestEntityTooLarge, tooBigMsg}
			}
			return nil, "", "", &uploadError{http.StatusBadRequest, "The upload was incomplete; please try again."}
		}
		data, err := io.ReadAll(part)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return nil, "", "", &uploadError{http.StatusRequestEntityTooLarge, tooBigMsg}
			}
			return nil, "", "", &uploadError{http.StatusBadRequest, "The upload was incomplete; please try again."}
		}
		switch part.FormName() {
		case "to":
			to = strings.TrimSpace(string(data))
		case "from":
			from = strings.TrimSpace(string(data))
		case "files":
			if part.FileName() == "" && len(data) == 0 {
				continue // the browser sends an empty part when no file is chosen
			}
			if len(files) == MaxFiles {
				return nil, "", "", &uploadError{http.StatusBadRequest, fmt.Sprintf("Upload at most %d files at once.", MaxFiles)}
			}
			files = append(files, codec.File{Name: cleanName(part.FileName(), len(files)), Data: data})
		}
	}
	if len(files) == 0 {
		return nil, "", "", &uploadError{http.StatusBadRequest, "Choose some files to convert."}
	}
	return files, to, from, nil
}

// cleanName keeps only the base name of an uploaded file, which codecs use
// for hints such as "past" in InVintory exports.
func cleanName(name string, i int) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if name == "" {
		name = fmt.Sprintf("file-%d", i+1)
	}
	return name
}

func (s *server) convert(w http.ResponseWriter, r *http.Request) {
	files, to, from, err := readUpload(w, r, s.opts.MaxBody)
	if err != nil {
		s.fail(w, err)
		return
	}
	target, ok := formatFor(to)
	if !ok {
		s.fail(w, &uploadError{http.StatusBadRequest, "Choose which app to convert to."})
		return
	}
	enc, err := codec.Lookup(to)
	if err != nil {
		s.fail(w, err)
		return
	}

	var dec codec.Codec
	var matches []codec.Match
	if from != "" && from != "auto" {
		if _, ok := formatFor(from); !ok {
			s.fail(w, &uploadError{http.StatusBadRequest, "Unknown source format."})
			return
		}
		dec, _ = codec.Lookup(from)
		matches = dec.Detect(files)
	} else {
		dec, matches, err = codec.Resolve(files)
		if err != nil {
			s.fail(w, &uploadError{http.StatusUnprocessableEntity,
				"Those files don't look like an export decant knows (" + strings.TrimPrefix(err.Error(), "codec: can't tell which format these files are: ") + "). The list below says what to export from each app."})
			return
		}
	}
	cellar, drep, err := dec.Decode(files)
	if errors.Is(err, codec.ErrTooLarge) {
		s.fail(w, &uploadError{http.StatusRequestEntityTooLarge, fmt.Sprintf(
			"That workbook unpacks to more than %d MB, more than cellarport reads from one file; split it into smaller files.", MaxInflated>>20)})
		return
	}
	if err != nil {
		s.fail(w, &uploadError{http.StatusUnprocessableEntity, "Couldn't read those files: " + err.Error()})
		return
	}
	out, erep, err := enc.Encode(cellar)
	if err != nil {
		s.fail(w, &uploadError{http.StatusUnprocessableEntity, "Couldn't write the " + target.Label + " file: " + err.Error()})
		return
	}

	source, _ := formatFor(dec.Name())
	res := resultData{
		Page: resultPage(),
		From: source, To: target,
		Wines: len(cellar.Wines()), Bottles: len(cellar.Bottles()), Kept: len(cellar.InCellar()),
		Past:    len(cellar.Bottles()) - len(cellar.InCellar()),
		Version: s.opts.Version,
	}
	for _, m := range matches {
		res.Files = append(res.Files, fileMatch{Name: m.File, Kind: m.Kind})
	}
	sort.Slice(res.Files, func(i, j int) bool { return res.Files[i].Name < res.Files[j].Name })
	for _, wn := range drep.Warnings {
		res.DecodeWarnings = append(res.DecodeWarnings, wn.String())
	}
	for _, wn := range erep.Warnings {
		if strings.HasPrefix(wn.Message, "not exported: ") {
			res.Losses = append(res.Losses, parseLoss(wn.Message))
		} else {
			res.DecodeWarnings = append(res.DecodeWarnings, wn.String()) // e.g. "split into 2 files"
		}
	}
	for _, f := range out {
		res.Downloads = append(res.Downloads, download{
			Name: f.Name,
			Ext:  strings.ToUpper(strings.TrimPrefix(fileExt(f.Name), ".")),
			URL:  downloadURL(f.Name, f.Data),
			Size: humanSize(len(f.Data)),
		})
	}
	if len(out) > 1 {
		// Several files (VinoCell splits large cellars): offer them together
		// too, first, so one click gets everything.
		z, err := zipFiles(out)
		if err != nil {
			s.fail(w, err)
			return
		}
		name := strings.TrimSuffix(out[0].Name, fileExt(out[0].Name))
		name = strings.TrimRight(name, "-0123456789") + ".zip"
		all := download{All: true, Name: name, Ext: "ZIP", Size: humanSize(len(z)),
			URL: downloadURL(name, z)}
		res.Downloads = append([]download{all}, res.Downloads...)
	}
	// The page carries the user's collection: never cache it anywhere.
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "result.html", res)
}

// zipFiles packs files into one zip, in memory.
func zipFiles(files []codec.File) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// downloadURL is a data: URL carrying a converted file, for a download
// link: cellarport stores nothing, so the page carries the files itself.
// html/template drops data: URLs given as strings, so this has to be a
// template.URL. That is safe because nothing in it comes from the upload
// as text: the media type is one of four constants, chosen by extension,
// and the content is base64, whose alphabet (A-Z a-z 0-9 + / =) cannot end
// the attribute or start markup. TestDownloadURLs holds it to that.
func downloadURL(name string, data []byte) template.URL {
	typ := "application/octet-stream"
	switch strings.ToLower(fileExt(name)) {
	case ".csv":
		typ = "text/csv;charset=utf-8"
	case ".json":
		typ = "application/json"
	case ".zip":
		typ = "application/zip"
	case ".xlsx":
		typ = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return template.URL("data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data)) //nolint:gosec // G203: constant media type and base64 content only; see above and TestDownloadURLs
}

func fileExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i:]
	}
	return ""
}

func humanSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
