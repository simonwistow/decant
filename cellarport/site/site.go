// Package site is cellarport: a web page that converts a wine collection
// exported from one cellar app into another app's import format.
//
// It stores nothing. Uploaded files are read into memory, converted, and
// the results are returned inside the response page as download links
// (data: URLs), so no file is ever written to disk or kept between
// requests. Logs record only the request line, status and timing.
//
// The same handler runs as a normal server (cmd/server) and on Fastly
// Compute (cmd/edge).
package site

import (
	"bytes"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/simonwistow/decant/codec"
	_ "github.com/simonwistow/decant/codec/all"
)

// Limits on what one conversion may upload.
const (
	MaxBody  = 20 << 20 // the whole request, by default
	MaxFiles = 20
	// EdgeMaxBody is the limit on Fastly Compute, where memory per request is
	// capped. Measured under Viceroy: a Go program starts at about 37 MiB of
	// WebAssembly heap, cellarport idles at 40.5 MiB, and a 2.7 MB export
	// (20,000 bottles) peaks at 71.5 MiB. 4 MB is about 30,000 bottles.
	EdgeMaxBody = 4 << 20
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"label": label,
}).ParseFS(templateFS, "templates/*.html"))

// formats describes each codec for people: its name, how to get an export
// out of the app, and what to do with a converted file.
type format struct {
	Codec   string
	Label   string
	Export  string // how to export from the app
	Import  string // how to import a converted file into the app
	Default bool
}

var formats = []format{
	{Codec: "cellartracker", Label: "CellarTracker",
		Export:  "On the desktop site, open a bottle-level view (or use WebQuery with Table=Bottles) and choose Export, CSV. A My Cellar list export works too, without locations.",
		Import:  "Email the file to CellarTracker support with your username and ask for a bulk import. Their staff match each wine by hand; it takes a day or two.",
		Default: true},
	{Codec: "invintory", Label: "InVintory",
		Export: "Collection, Download CSV, grouped by bottle. Do the same from Past bottles to include bottles you've drunk.",
		Import: "On app.invintory.com: Bottles, Import, Import spreadsheet, upload this file and submit it. InVintory's team matches the wines, which can take up to a week."},
	{Codec: "vinocell", Label: "VinoCell",
		Export: "Use VinoCell's CSV export and upload all the files it produces (wines, bottles stored, bottles gone, ratings).",
		Import: "Use VinoCell's CSV import. VinoCell takes at most 500 wines per file, so a large cellar comes out as several files: import each one."},
	{Codec: "json", Label: "decant JSON",
		Export: "A file saved by decant.",
		Import: "Keep it as a complete backup, or open it with the decant command-line tool."},
	{Codec: "csv", Label: "decant CSV",
		Export: "A file saved by decant.",
		Import: "Open it in a spreadsheet. It holds everything, one row per bottle."},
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
}

// New returns cellarport's HTTP handler.
func New(opts Options) http.Handler {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.MaxBody == 0 {
		opts.MaxBody = MaxBody
	}
	s := &server{opts: opts}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("POST /convert", s.convert)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.Handle("GET /static/", http.FileServerFS(staticFS))
	return s.middleware(mux)
}

type server struct {
	opts Options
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
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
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

type indexData struct {
	Formats []format
	Version string
	Error   string
}

func (s *server) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := pages.ExecuteTemplate(&buf, name, data); err != nil {
		s.opts.Logger.Error("template", "name", name, "err", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *server) index(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "index.html", indexData{Formats: formats, Version: s.opts.Version})
}

// download is one converted file, embedded in the page.
type download struct {
	Name string
	URL  template.URL // data: URL
	Size string
}

type fileMatch struct {
	Name, Kind string
}

type resultData struct {
	From, To             format
	Files                []fileMatch
	Wines, Bottles, Kept int
	DecodeWarnings       []string
	Losses               []string
	Downloads            []download
	Version              string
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
	s.render(w, ue.status, "index.html", indexData{Formats: formats, Version: s.opts.Version, Error: ue.msg})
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
		if err == io.EOF {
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
		From: source, To: target,
		Wines: len(cellar.Wines()), Bottles: len(cellar.Bottles()), Kept: len(cellar.InCellar()),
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
		res.Losses = append(res.Losses, strings.TrimPrefix(wn.String(), "not exported: "))
	}
	for _, f := range out {
		typ := "application/octet-stream"
		switch strings.ToLower(fileExt(f.Name)) {
		case ".csv":
			typ = "text/csv;charset=utf-8"
		case ".json":
			typ = "application/json"
		}
		res.Downloads = append(res.Downloads, download{
			Name: f.Name,
			URL:  template.URL("data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(f.Data)),
			Size: humanSize(len(f.Data)),
		})
	}
	// The page carries the user's collection: never cache it anywhere.
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "result.html", res)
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
