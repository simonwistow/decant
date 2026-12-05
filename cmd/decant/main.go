// Command decant manages a wine collection and converts it between wine
// cellar apps.
//
//	decant add -producer "Domaine Exemple" -name Riesling -vintage 2018 -n 2 -location "Cool Room/Top"
//	decant list
//	decant remove -reason drunk b_3f9c
//	decant import ~/Downloads/invintory-*.csv
//	decant export -format cellartracker -out ~/Desktop
//	decant convert -to vinocell export-by-bottle.csv
//
// The cellar is stored in the file named by -cellar, or $DECANT_CELLAR, or
// cellar.json in the current directory. The extension picks the storage:
// .json, .csv, or .db/.sqlite for SQLite.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
	_ "github.com/simonwistow/decant/codec/all"
	"github.com/simonwistow/decant/enrich/lwin"
	"github.com/simonwistow/decant/estimate"
	"github.com/simonwistow/decant/store"
	_ "github.com/simonwistow/decant/store/file"
	_ "github.com/simonwistow/decant/store/sqlite"
)

// now is replaced in tests.
var now = time.Now

// version is set when building a release, with -ldflags "-X main.version=…".
var version = ""

// versionString is the version built in, else the module version a
// "go install …@vX.Y.Z" build records, else "dev".
func versionString() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type app struct {
	cellarPath string
	out, err   io.Writer
}

// errUsage marks errors that should print usage and exit 2.
var errUsage = errors.New("usage")

const usage = `decant manages a wine collection and converts it between cellar apps.

Usage:
  decant [-cellar FILE] COMMAND [flags] [args]

Commands:
  add       add bottles of a wine
  list      list the wines in the cellar
  show      print a producer, wine or bottle as JSON
  remove    mark bottles as gone (drunk, gifted, sold...)
  restore   undo a removal
  delete    erase a producer, wine or bottle entered by mistake
  drink     what to drink now, what to keep, what is past its best
  verticals wines you hold in more than one vintage
  enrich    match wines to the LWIN database and fill in what it knows
  import    read app exports into the cellar
  export    write the cellar in an app's import format
  convert   convert app exports to another format without touching the cellar
  detect    say which app produced some files
  formats   list supported formats and storage
  version   print decant's version

The cellar file is -cellar, else $DECANT_CELLAR, else cellar.json. Its
extension picks the storage: .json, .csv, .db or .sqlite.

Run "decant COMMAND -h" for a command's flags.
`

func run(args []string, stdout, stderr io.Writer) int {
	global := flag.NewFlagSet("decant", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() { fmt.Fprint(stderr, usage) }
	def := os.Getenv("DECANT_CELLAR")
	if def == "" {
		def = "cellar.json"
	}
	a := &app{out: stdout, err: stderr}
	global.StringVar(&a.cellarPath, "cellar", def, "cellar file")
	showVersion := global.Bool("version", false, "print decant's version")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion || global.Arg(0) == "version" {
		fmt.Fprintln(stdout, "decant", versionString())
		return 0
	}
	if global.NArg() == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, rest := global.Arg(0), global.Args()[1:]
	commands := map[string]func([]string) error{
		"add": a.add, "list": a.list, "show": a.show, "remove": a.remove, "restore": a.restore,
		"delete": a.delete, "import": a.importCmd, "export": a.export, "convert": a.convert,
		"detect": a.detect, "formats": a.formats, "drink": a.drink, "verticals": a.verticals, "enrich": a.enrich,
	}
	f, ok := commands[cmd]
	if !ok {
		fmt.Fprintf(stderr, "decant: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if err := f(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if errors.Is(err, errUsage) {
			fmt.Fprintf(stderr, "decant %s: %v\n", cmd, strings.TrimPrefix(err.Error(), "usage: "))
			return 2
		}
		fmt.Fprintf(stderr, "decant %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

func usageErr(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errUsage}, args...)...)
}

func (a *app) flags(name, synopsis string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.err)
	fs.Usage = func() {
		fmt.Fprintf(a.err, "Usage: decant %s %s\n\n", name, synopsis)
		fs.PrintDefaults()
	}
	return fs
}

// withCellar loads the cellar, runs fn, and saves if fn reports a change.
func (a *app) withCellar(fn func(c *cellar.Cellar) (changed bool, err error)) error {
	s, err := store.Open(a.cellarPath)
	if err != nil {
		return err
	}
	defer s.Close()
	ctx := context.Background()
	c, err := s.Load(ctx)
	if err != nil {
		return err
	}
	changed, err := fn(c)
	if err != nil || !changed {
		return err
	}
	return s.Save(ctx, c)
}

// resolve finds an entity by exact ID or unique ID prefix.
func resolve(c *cellar.Cellar, id string) (any, error) {
	if b := c.Bottle(id); b != nil {
		return b, nil
	}
	if w := c.Wine(id); w != nil {
		return w, nil
	}
	if p := c.Producer(id); p != nil {
		return p, nil
	}
	var found []any
	var ids []string
	for _, b := range c.Bottles() {
		if strings.HasPrefix(b.ID, id) {
			found, ids = append(found, b), append(ids, b.ID)
		}
	}
	for _, w := range c.Wines() {
		if strings.HasPrefix(w.ID, id) {
			found, ids = append(found, w), append(ids, w.ID)
		}
	}
	for _, p := range c.Producers() {
		if strings.HasPrefix(p.ID, id) {
			found, ids = append(found, p), append(ids, p.ID)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("nothing has the ID %q", id)
	case 1:
		return found[0], nil
	}
	if len(ids) > 5 {
		ids = append(ids[:5], "…")
	}
	return nil, fmt.Errorf("%q matches several IDs: %s", id, strings.Join(ids, ", "))
}

func label(c *cellar.Cellar, w *cellar.Wine) string {
	parts := []string{}
	if p := c.Producer(w.ProducerID); p != nil {
		parts = append(parts, p.Name)
	}
	parts = append(parts, w.Name)
	if v := w.Vintage.String(); v != "" {
		parts = append(parts, v)
	}
	return strings.Join(parts, " ")
}

func (a *app) add(args []string) error {
	fs := a.flags("add", "-name NAME [flags]")
	producer := fs.String("producer", "", "producer `name`")
	name := fs.String("name", "", "wine `name`, without the producer (required)")
	vintage := fs.String("vintage", "", "`year`, or NV")
	colour := fs.String("colour", "", "red, white, rose or orange")
	style := fs.String("style", "", "still, sparkling, fortified, dessert, sake, spirit or other")
	grapes := fs.String("grapes", "", "comma-separated `grapes`")
	country := fs.String("country", "", "`country`")
	region := fs.String("region", "", "`region`")
	appellation := fs.String("appellation", "", "`appellation`")
	size := fs.String("size", "750ml", "bottle `size`, such as 750ml, 1.5L or magnum")
	n := fs.Int("n", 1, "number of bottles")
	location := fs.String("location", "", "where the bottles are, with / between levels: \"Cool Room/Rack 2/Top\"")
	price := fs.String("price", "", "price paid per bottle")
	currency := fs.String("currency", "", "`code` for -price, such as USD or GBP")
	bought := fs.String("bought", "", "purchase `date`, YYYY-MM-DD")
	from := fs.String("from", "", "where they were bought, or who gave them")
	notes := fs.String("notes", "", "notes about these bottles")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageErr("unexpected arguments %q", fs.Args())
	}
	if strings.TrimSpace(*name) == "" {
		return usageErr("-name is required")
	}
	if *n < 1 {
		return usageErr("-n must be at least 1")
	}
	v, err := cellar.ParseVintage(*vintage)
	if err != nil {
		return usageErr("%v", err)
	}
	ml, err := cellar.ParseSize(*size)
	if err != nil {
		return usageErr("%v", err)
	}
	var purchase *cellar.Purchase
	if *price != "" || *bought != "" || *from != "" {
		purchase = &cellar.Purchase{Source: *from}
		if *price != "" {
			m, err := cellar.ParseMoney(*price, *currency)
			if err != nil {
				return usageErr("%v", err)
			}
			purchase.Price = &m
		}
		if *bought != "" {
			d, err := cellar.ParseDate(*bought)
			if err != nil {
				return usageErr("%v", err)
			}
			purchase.Date = &d
		}
	}
	var path []string
	for _, part := range strings.Split(*location, "/") {
		if part = strings.TrimSpace(part); part != "" {
			path = append(path, part)
		}
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		pid := ""
		if strings.TrimSpace(*producer) != "" {
			for _, p := range c.Producers() {
				if cellar.FoldName(p.Name) == cellar.FoldName(*producer) {
					pid = p.ID
				}
			}
			if pid == "" {
				p, err := c.AddProducer(cellar.Producer{Name: strings.TrimSpace(*producer), Country: *country})
				if err != nil {
					return false, err
				}
				pid = p.ID
			}
		}
		var wine *cellar.Wine
		for _, w := range c.Wines() {
			if w.ProducerID == pid && cellar.FoldName(w.Name) == cellar.FoldName(*name) && w.Vintage == v {
				wine = w
			}
		}
		if wine == nil {
			var vs []cellar.Varietal
			for _, g := range strings.Split(*grapes, ",") {
				if g = strings.TrimSpace(g); g != "" {
					vs = append(vs, cellar.Varietal{Grape: g})
				}
			}
			wine, err = c.AddWine(cellar.Wine{
				ProducerID: pid, Name: strings.TrimSpace(*name), Vintage: v,
				Colour: cellar.Colour(*colour), Style: cellar.Style(*style), Varietals: vs,
				Origin: cellar.Origin{Country: *country, Region: *region, Appellation: *appellation},
			})
			if err != nil {
				return false, err
			}
		}
		today := cellar.DateOf(now())
		bottles, err := c.AddBottles(cellar.Bottle{
			WineID: wine.ID, SizeML: ml, Location: cellar.Location{Path: path},
			Purchase: purchase, Notes: *notes, AddedOn: &today,
		}, *n)
		if err != nil {
			return false, err
		}
		ids := make([]string, len(bottles))
		for i, b := range bottles {
			ids[i] = b.ID
		}
		fmt.Fprintf(a.out, "Added %d × %s (%s): %s\n", *n, label(c, wine), wine.ID, strings.Join(ids, " "))
		return true, nil
	})
}

func (a *app) list(args []string) error {
	fs := a.flags("list", "[-all] [-bottles]")
	all := fs.Bool("all", false, "include removed bottles")
	bottles := fs.Bool("bottles", false, "one line per bottle instead of per wine")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
		defer tw.Flush()
		if *bottles {
			fmt.Fprintln(tw, "BOTTLE\tWINE\tSIZE\tLOCATION\tSTATUS")
			for _, b := range c.Bottles() {
				if !*all && !b.InCellar() {
					continue
				}
				status := "in cellar"
				if r := b.Removal; r != nil {
					status = "removed"
					if r.Reason != "" {
						status = string(r.Reason)
					}
					if r.Date != nil {
						status += " " + r.Date.String()
					}
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", b.ID, label(c, c.Wine(b.WineID)), sizeLabel(b.SizeML), strings.Join(b.Location.Path, " / "), status)
			}
			return false, nil
		}
		fmt.Fprintln(tw, "WINE\tQTY\tWINE NAME\tLOCATIONS")
		total := 0
		for _, w := range c.Wines() {
			n := 0
			places := map[string]int{}
			for _, b := range c.BottlesOf(w.ID) {
				if !*all && !b.InCellar() {
					continue
				}
				n++
				places[strings.Join(b.Location.Path, " / ")]++
			}
			if n == 0 {
				continue
			}
			total += n
			var locs []string
			for p, k := range places {
				if p == "" {
					p = "(no location)"
				}
				locs = append(locs, fmt.Sprintf("%s ×%d", p, k))
			}
			sort.Strings(locs)
			fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", w.ID, n, label(c, w), strings.Join(locs, ", "))
		}
		fmt.Fprintf(tw, "\t%d\tbottles\t\n", total)
		return false, nil
	})
}

func sizeLabel(ml int) string {
	if ml < 1000 {
		return strconv.Itoa(ml) + "ml"
	}
	return strconv.FormatFloat(float64(ml)/1000, 'f', -1, 64) + "L"
}

func (a *app) show(args []string) error {
	fs := a.flags("show", "ID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return usageErr("give one ID")
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		e, err := resolve(c, fs.Arg(0))
		if err != nil {
			return false, err
		}
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return false, enc.Encode(e)
	})
}

func (a *app) remove(args []string) error {
	fs := a.flags("remove", "[flags] BOTTLE-ID... | -wine WINE-ID [-n N]")
	reason := fs.String("reason", "", "drunk, gifted, sold, spoiled, lost or other (optional)")
	date := fs.String("date", "", "removal `date`, YYYY-MM-DD (default today; \"none\" for no date)")
	note := fs.String("note", "", "a note about it")
	to := fs.String("to", "", "who received it, for gifts and sales")
	wineID := fs.String("wine", "", "remove bottles of this wine instead of naming bottles")
	n := fs.Int("n", 1, "with -wine, how many bottles")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if (*wineID == "") == (fs.NArg() == 0) {
		return usageErr("name bottle IDs, or use -wine")
	}
	r := cellar.Removal{Reason: cellar.RemovalReason(*reason), Note: *note, Recipient: *to}
	switch *date {
	case "none":
	case "":
		d := cellar.DateOf(now())
		r.Date = &d
	default:
		d, err := cellar.ParseDate(*date)
		if err != nil {
			return usageErr("%v", err)
		}
		r.Date = &d
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		var targets []*cellar.Bottle
		if *wineID != "" {
			e, err := resolve(c, *wineID)
			if err != nil {
				return false, err
			}
			w, ok := e.(*cellar.Wine)
			if !ok {
				return false, fmt.Errorf("%s is not a wine", *wineID)
			}
			for _, b := range c.BottlesOf(w.ID) {
				if b.InCellar() && len(targets) < *n {
					targets = append(targets, b)
				}
			}
			if len(targets) < *n {
				return false, fmt.Errorf("only %d bottles of %s are in the cellar", len(targets), label(c, w))
			}
		}
		for _, id := range fs.Args() {
			e, err := resolve(c, id)
			if err != nil {
				return false, err
			}
			b, ok := e.(*cellar.Bottle)
			if !ok {
				return false, fmt.Errorf("%s is not a bottle; use -wine to remove bottles of a wine", id)
			}
			targets = append(targets, b)
		}
		for _, b := range targets {
			rr := r
			if err := c.RemoveBottle(b.ID, &rr); err != nil {
				return false, err
			}
			fmt.Fprintf(a.out, "Removed %s (%s)\n", b.ID, label(c, c.Wine(b.WineID)))
		}
		return true, nil
	})
}

func (a *app) restore(args []string) error {
	fs := a.flags("restore", "BOTTLE-ID...")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return usageErr("name the bottles to restore")
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		for _, id := range fs.Args() {
			e, err := resolve(c, id)
			if err != nil {
				return false, err
			}
			b, ok := e.(*cellar.Bottle)
			if !ok {
				return false, fmt.Errorf("%s is not a bottle", id)
			}
			if err := c.RestoreBottle(b.ID); err != nil {
				return false, err
			}
			fmt.Fprintf(a.out, "Restored %s\n", b.ID)
		}
		return true, nil
	})
}

func (a *app) delete(args []string) error {
	fs := a.flags("delete", "ID...")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return usageErr("name what to delete")
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		for _, id := range fs.Args() {
			e, err := resolve(c, id)
			if err != nil {
				return false, err
			}
			switch v := e.(type) {
			case *cellar.Bottle:
				err = c.DeleteBottle(v.ID)
				id = v.ID
			case *cellar.Wine:
				err = c.DeleteWine(v.ID)
				id = v.ID
			case *cellar.Producer:
				err = c.DeleteProducer(v.ID)
				id = v.ID
			}
			if err != nil {
				return false, err
			}
			fmt.Fprintf(a.out, "Deleted %s\n", id)
		}
		return true, nil
	})
}

func readFiles(paths []string) ([]codec.File, error) {
	var files []codec.File
	for _, p := range paths {
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return nil, err
		}
		files = append(files, codec.File{Name: filepath.Base(p), Data: data})
	}
	return files, nil
}

// decodeFiles reads app exports, using format if given and autodetection
// otherwise, and prints the decoder's warnings.
func (a *app) decodeFiles(format string, paths []string) (*cellar.Cellar, codec.Codec, error) {
	files, err := readFiles(paths)
	if err != nil {
		return nil, nil, err
	}
	var cd codec.Codec
	if format != "" {
		if cd, err = codec.Lookup(format); err != nil {
			return nil, nil, err
		}
	} else {
		var matches []codec.Match
		if cd, matches, err = codec.Resolve(files); err != nil {
			return nil, nil, err
		}
		for _, m := range matches {
			fmt.Fprintf(a.err, "%s: %s %s\n", m.File, m.Codec, m.Kind)
		}
	}
	c, rep, err := cd.Decode(files)
	if err != nil {
		return nil, nil, err
	}
	a.warnings(rep)
	return c, cd, nil
}

func (a *app) warnings(rep *codec.Report) {
	if rep == nil {
		return
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(a.err, "warning: %s\n", w)
	}
}

func (a *app) importCmd(args []string) error {
	fs := a.flags("import", "[-format NAME] [-merge | -replace] FILE...")
	format := fs.String("format", "", "the files' format (default: detect)")
	merge := fs.Bool("merge", false, "add to a cellar that already has bottles, skipping bottles already there")
	replace := fs.Bool("replace", false, "replace everything in the cellar")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return usageErr("name the files to import")
	}
	if *merge && *replace {
		return usageErr("use -merge or -replace, not both")
	}
	in, _, err := a.decodeFiles(*format, fs.Args())
	if err != nil {
		return err
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		empty := len(c.Producers())+len(c.Wines())+len(c.Bottles()) == 0
		switch {
		case *replace || empty:
			*c = *in
			fmt.Fprintf(a.out, "Imported %d bottles of %d wines (%d in the cellar) into %s\n",
				len(in.Bottles()), len(in.Wines()), len(in.InCellar()), a.cellarPath)
		case *merge:
			res, err := c.Merge(in)
			if err != nil {
				return false, err
			}
			fmt.Fprintf(a.out, "Merged into %s: %d producers, %d wines and %d bottles added; %d bottles already there\n",
				a.cellarPath, res.Producers, res.Wines, res.Bottles, res.SkippedBottles)
		default:
			return false, fmt.Errorf("%s already has %d bottles; use -merge to add to it or -replace to overwrite it", a.cellarPath, len(c.Bottles()))
		}
		return true, nil
	})
}

// writeOutputs writes encoded files into dir, or to stdout when dir is "-".
func (a *app) writeOutputs(files []codec.File, dir string, force bool) error {
	if dir == "-" {
		if len(files) != 1 {
			return fmt.Errorf("this format produces %d files; use -out DIR", len(files))
		}
		_, err := a.out.Write(files[0].Data)
		return err
	}
	for _, f := range files {
		p := filepath.Join(dir, f.Name)
		if _, err := os.Stat(p); err == nil && !force {
			return fmt.Errorf("%s exists; use -force to overwrite it", p)
		}
	}
	// Exports hold someone's collection, so only they (and their group, for
	// the directory) can read them. Writing through a Root keeps every file
	// inside dir, whatever name an encoder gives it.
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range files {
		if err := root.WriteFile(f.Name, f.Data, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(a.err, "wrote %s\n", filepath.Join(dir, f.Name))
	}
	return root.Close()
}

func (a *app) export(args []string) error {
	fs := a.flags("export", "-format NAME [-out DIR] [-force]")
	format := fs.String("format", "", "format to write (see decant formats)")
	out := fs.String("out", ".", "directory to write into, or - for standard output")
	force := fs.Bool("force", false, "overwrite existing files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *format == "" {
		return usageErr("-format is required")
	}
	cd, err := codec.Lookup(*format)
	if err != nil {
		return err
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		files, rep, err := cd.Encode(c)
		if err != nil {
			return false, err
		}
		a.warnings(rep)
		return false, a.writeOutputs(files, *out, *force)
	})
}

func (a *app) convert(args []string) error {
	fs := a.flags("convert", "-to NAME [-from NAME] [-out DIR] [-force] FILE...")
	to := fs.String("to", "", "format to write (see decant formats)")
	from := fs.String("from", "", "the files' format (default: detect)")
	out := fs.String("out", ".", "directory to write into, or - for standard output")
	force := fs.Bool("force", false, "overwrite existing files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *to == "" || fs.NArg() == 0 {
		return usageErr("give -to and the files to convert")
	}
	target, err := codec.Lookup(*to)
	if err != nil {
		return err
	}
	c, _, err := a.decodeFiles(*from, fs.Args())
	if err != nil {
		return err
	}
	files, rep, err := target.Encode(c)
	if err != nil {
		return err
	}
	a.warnings(rep)
	return a.writeOutputs(files, *out, *force)
}

func (a *app) detect(args []string) error {
	fs := a.flags("detect", "FILE...")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files, err := readFiles(fs.Args())
	if err != nil {
		return err
	}
	matches := codec.Detect(files)
	claimed := map[string]bool{}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "FILE\tFORMAT\tKIND\tCONFIDENCE")
	for _, m := range matches {
		conf := map[codec.Confidence]string{codec.Maybe: "maybe", codec.Certain: "certain"}[m.Confidence]
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.File, m.Codec, m.Kind, conf)
		claimed[m.File] = true
	}
	for _, f := range files {
		if !claimed[f.Name] {
			fmt.Fprintf(tw, "%s\t(unknown)\t\t\n", f.Name)
		}
	}
	return tw.Flush()
}

func (a *app) formats(args []string) error {
	fs := a.flags("formats", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "Import/export formats:")
	for _, c := range codec.All() {
		if _, _, err := c.Encode(cellar.New()); errors.Is(err, codec.ErrNoEncode) {
			fmt.Fprintf(a.out, "  %s (read only)\n", c.Name())
			continue
		}
		fmt.Fprintf(a.out, "  %s\n", c.Name())
	}
	fmt.Fprintln(a.out, "Cellar storage (by extension or scheme):")
	fmt.Fprintf(a.out, "  %s\n", strings.Join(store.Supported(), " "))
	return nil
}

// readinessOrder is the order drink lists statuses in: most urgent first.
var readinessOrder = []cellar.Readiness{cellar.PastPrime, cellar.DrinkSoon, cellar.Peak, cellar.Ready, cellar.Hold, cellar.ReadinessUnknown}

func (a *app) drink(args []string) error {
	fs := a.flags("drink", "[-year YEAR] [-status LIST]")
	year := fs.Int("year", now().Year(), "the year to judge readiness in")
	only := fs.String("status", "", "comma-separated statuses to show: past-prime, drink-soon, peak, ready, hold, unknown")
	if err := fs.Parse(args); err != nil {
		return err
	}
	want := map[cellar.Readiness]bool{}
	for _, s := range strings.Split(*only, ",") {
		if s = strings.TrimSpace(s); s != "" {
			want[cellar.Readiness(s)] = true
		}
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		type line struct {
			w         *cellar.Wine
			n         int
			r         cellar.Readiness
			estimated bool
			basis     string
		}
		groups := map[cellar.Readiness][]line{}
		for _, w := range c.Wines() {
			n, bought := 0, 0
			for _, b := range c.BottlesOf(w.ID) {
				if !b.InCellar() {
					continue
				}
				n++
				var d *cellar.Date
				if b.Purchase != nil && b.Purchase.Date != nil {
					d = b.Purchase.Date
				} else if b.AddedOn != nil {
					d = b.AddedOn
				}
				if d != nil && (bought == 0 || d.Year < bought) {
					bought = d.Year
				}
			}
			if n == 0 {
				continue
			}
			r, est, basis := estimate.Readiness(w, bought, *year)
			if len(want) > 0 && !want[r] {
				continue
			}
			groups[r] = append(groups[r], line{w, n, r, est, basis})
		}
		tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
		defer tw.Flush()
		fmt.Fprintln(tw, "STATUS\tQTY\tWINE\tWINDOW\tWINE ID")
		for _, r := range readinessOrder {
			for _, l := range groups[r] {
				window := ""
				switch {
				case l.estimated:
					est, _ := estimate.For(l.w, 0)
					if est.From == 0 { // NV: estimate depends on purchase year; describe the rule only
						window = "est. (" + l.basis + ")"
					} else {
						window = fmt.Sprintf("%d-%d est. (%s)", est.From, est.Until, l.basis)
					}
				case l.w.DrinkWindow != nil:
					window = fmt.Sprintf("%s-%s", yearOrBlank(l.w.DrinkWindow.From), yearOrBlank(l.w.DrinkWindow.Until))
				}
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", r, l.n, label(c, l.w), window, l.w.ID)
			}
		}
		return false, nil
	})
}

func yearOrBlank(y int) string {
	if y == 0 {
		return ""
	}
	return strconv.Itoa(y)
}

func (a *app) verticals(args []string) error {
	fs := a.flags("verticals", "[-all]")
	all := fs.Bool("all", false, "include vintages you no longer have")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		vs := c.Verticals(!*all)
		if len(vs) == 0 {
			fmt.Fprintln(a.out, "No verticals: no wine is held in more than one vintage.")
			return false, nil
		}
		for _, v := range vs {
			var years []string
			for _, w := range v.Wines {
				years = append(years, w.Vintage.String())
			}
			name := v.Name
			if p := c.Producer(v.ProducerID); p != nil {
				name = p.Name + " " + name
			}
			fmt.Fprintf(a.out, "%s: %s\n", name, strings.Join(years, ", "))
		}
		return false, nil
	})
}

func (a *app) enrich(args []string) error {
	fs := a.flags("enrich", "-lwin FILE [-apply]")
	path := fs.String("lwin", "", "the LWIN database XLSX, downloaded from https://www.liv-ex.com/lwin/")
	apply := fs.Bool("apply", false, "make the changes (without it, only show them)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *path == "" {
		return usageErr("-lwin is required")
	}
	db, err := lwin.LoadFile(*path)
	if err != nil {
		return err
	}
	return a.withCellar(func(c *cellar.Cellar) (bool, error) {
		ps := db.Propose(c)
		for _, p := range ps {
			fmt.Fprintf(a.out, "%s  %s\n    = %s (score %.2f)\n    %s\n", p.WineID, label(c, c.Wine(p.WineID)), p.Match.DisplayName, p.Match.Score, strings.Join(p.Changes, "; "))
		}
		unmatched := 0
		for _, w := range c.Wines() {
			if w.ExternalIDs["lwin"] == "" {
				unmatched++
			}
		}
		unmatched -= len(ps)
		fmt.Fprintf(a.out, "\n%d wines matched, %d not (not in LWIN, or not confidently). %s\n", len(ps), unmatched, lwin.Attribution)
		if !*apply {
			if len(ps) > 0 {
				fmt.Fprintln(a.out, "Nothing changed. Run again with -apply to make these changes.")
			}
			return false, nil
		}
		if err := lwin.Apply(c, ps); err != nil {
			return false, err
		}
		fmt.Fprintf(a.out, "Applied to %s.\n", a.cellarPath)
		return len(ps) > 0, nil
	})
}
