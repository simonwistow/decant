// Package codec defines the interface that every collection format
// implements, from decant's own lossless formats to the export and import
// files of wine cellar apps.
//
// A codec works on whole files held in memory. A collection may span
// several files, such as an app's current-bottles and past-bottles exports,
// so every method takes or returns a slice of them.
package codec

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/simonwistow/decant/cellar"
)

// File is a named blob of bytes. Codecs handle the raw bytes themselves,
// because encodings differ between apps (UTF-8 with or without a BOM,
// UTF-16, Windows-1252).
type File struct {
	Name string
	Data []byte
}

// Confidence says how sure a codec is that it recognises a file.
type Confidence int

const (
	// No: the codec doesn't recognise the file.
	No Confidence = iota
	// Maybe: the file is plausible, but another codec might fit better.
	Maybe
	// Certain: the file carries a signature unique to this codec.
	Certain
)

// Match is a codec's claim on one file.
type Match struct {
	File       string // the file's Name
	Codec      string // the codec's Name
	Kind       string // what the file is within that codec, e.g. "past-by-bottle"
	Confidence Confidence
}

// Report collects what a codec noticed while decoding or encoding: values it
// couldn't parse, rows it skipped, and data the target format can't hold.
type Report struct {
	Warnings []Warning
}

// Warning is one note in a [Report].
type Warning struct {
	File    string // may be empty
	Line    int    // 1-based line or row number; 0 when not tied to a row
	Field   string // column or field name; may be empty
	Message string
}

func (w Warning) String() string {
	var b strings.Builder
	if w.File != "" {
		b.WriteString(w.File)
		if w.Line > 0 {
			fmt.Fprintf(&b, ":%d", w.Line)
		}
		b.WriteString(": ")
	} else if w.Line > 0 {
		fmt.Fprintf(&b, "line %d: ", w.Line)
	}
	if w.Field != "" {
		b.WriteString(w.Field + ": ")
	}
	b.WriteString(w.Message)
	return b.String()
}

// Warnf adds a warning. It is safe to call on a nil Report, which discards it.
func (r *Report) Warnf(file string, line int, field, format string, args ...any) {
	if r == nil {
		return
	}
	r.Warnings = append(r.Warnings, Warning{File: file, Line: line, Field: field, Message: fmt.Sprintf(format, args...)})
}

// Codec reads and writes collections in one format.
type Codec interface {
	// Name is a short identifier, such as "json" or "invintory".
	Name() string
	// Detect reports which of files this codec recognises. It must be cheap
	// and must not fail: unrecognised files are simply left out.
	Detect(files []File) []Match
	// Decode builds a cellar from files. Problems that lose a value but not
	// the collection go in the Report; an error means nothing usable came out.
	Decode(files []File) (*cellar.Cellar, *Report, error)
	// Encode writes c in this format. The Report lists anything the format
	// couldn't hold.
	Encode(c *cellar.Cellar) ([]File, *Report, error)
}

// MaxBottles is the most bottles one Decode may create. Exports give
// quantities as numbers, so a few bytes can ask for any number of bottles;
// without a limit, one row saying "1000000000" exhausts memory. The default
// is ten times the largest real cellar seen. A program decoding untrusted
// files with little memory may lower it before it starts decoding; it must
// not change while decodes run.
var MaxBottles = 200_000

// Decompress says whether codecs may inflate compressed files, such as
// .xlsx workbooks (zip archives), to detect and decode them. A small upload
// can inflate to a great deal, so a program decoding untrusted files can
// set it false before it starts decoding; codecs then neither claim nor
// read such files. Codecs that do inflate also cap how much
// ([MaxInflated]). It must not change while decodes run.
var Decompress = true

// MaxInflated is the most bytes any one part of a compressed file may
// inflate to before a codec gives up on it.
var MaxInflated int64 = 64 << 20

// ErrTooManyBottles is returned by Decode for files that ask for more than
// [MaxBottles].
var ErrTooManyBottles = errors.New("too many bottles")

// ErrNoEncode is returned by Encode for a format decant can read but not
// write, such as an app's export when the app has no import.
var ErrNoEncode = errors.New("codec: this format can only be read")

// ErrUnknownCodec is returned by [Lookup] for a name that isn't registered.
var ErrUnknownCodec = errors.New("codec: unknown codec")

var (
	mu       sync.RWMutex
	registry = map[string]Codec{}
)

// Register makes a codec available by name. It panics if the name is taken,
// since that is a programming error. Codec packages call it from init.
func Register(c Codec) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[c.Name()]; dup {
		panic("codec: Register called twice for " + c.Name())
	}
	registry[c.Name()] = c
}

// Lookup returns the registered codec with the given name.
func Lookup(name string) (Codec, error) {
	mu.RLock()
	defer mu.RUnlock()
	c, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownCodec, name)
	}
	return c, nil
}

// All returns every registered codec, sorted by name.
func All() []Codec {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Codec, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// Detect asks every registered codec about files and returns all their
// matches, most confident first.
func Detect(files []File) []Match {
	var out []Match
	for _, c := range All() {
		out = append(out, c.Detect(files)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Confidence > out[j].Confidence })
	return out
}

// ErrUndetected is returned by [Resolve] when it can't settle on one codec.
var ErrUndetected = errors.New("codec: can't tell which format these files are")

// Resolve picks the single registered codec that recognises every one of
// files. Each file goes to its most confident claim. It fails when a file
// is unrecognised, or when the files belong to different codecs.
func Resolve(files []File) (Codec, []Match, error) {
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("%w: no files", ErrUndetected)
	}
	best := map[string]Match{}
	for _, m := range Detect(files) {
		if cur, ok := best[m.File]; !ok || m.Confidence > cur.Confidence {
			best[m.File] = m
		}
	}
	var name string
	var matches []Match
	for _, f := range files {
		m, ok := best[f.Name]
		if !ok {
			return nil, nil, fmt.Errorf("%w: %s isn't a format decant knows", ErrUndetected, f.Name)
		}
		if name != "" && m.Codec != name {
			return nil, nil, fmt.Errorf("%w: %s looks like %s but other files look like %s; convert them separately", ErrUndetected, f.Name, m.Codec, name)
		}
		name = m.Codec
		matches = append(matches, m)
	}
	c, err := Lookup(name)
	return c, matches, err
}
