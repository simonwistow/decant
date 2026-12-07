# decant

An open-source Go library and CLI for modelling a personal wine collection and
converting it between wine cellar apps (InVintory, CellarTracker, VinoCell, …).

Module: `github.com/simonwistow/decant`. A companion website, **cellarport**,
will convert uploaded exports between formats without storing anything.

Status: early. Working so far:

- the data model, with add and remove;
- storage in lossless JSON, CSV and SQLite;
- import and export for InVintory, CellarTracker, VinoCell, VaultSomm,
  OENARI, Saignée, Oeni, Sommo, Cave, Cellarion, Ploc and Ma Cave à Vins,
  and import from Vivino and Oeno by Vintec, with format autodetection.

- a command-line tool, `decant`;
- **cellarport**, a web page that converts exports between apps and stores
  nothing (see [cellarport/](cellarport/README.md)).

## Command line

Install with Go, or download a binary for Linux or macOS from the
[releases](https://github.com/simonwistow/decant/releases) page
(see [docs/RELEASING.md](docs/RELEASING.md#what-a-release-contains)):

```sh
go install github.com/simonwistow/decant/cmd/decant@latest

decant add -producer "Domaine Exemple" -name Riesling -vintage 2018 -n 2 -location "Cool Room/Top"
decant list                        # wines in the cellar, with counts and locations
decant remove -reason drunk b_3f9c # any unique ID prefix works; the reason is optional
decant import ~/Downloads/invintory-*.csv      # format is detected
decant import -merge ~/Downloads/cellartracker.csv
decant export -format cellartracker -out ~/Desktop
decant convert -to vinocell export.csv         # convert without touching the cellar
decant drink                       # past its best / drink soon / peak / ready / hold
decant verticals                   # wines held in more than one vintage
decant enrich -lwin lwin-database.xlsx         # dry run: show LWIN matches
decant enrich -lwin lwin-database.xlsx -apply  # record them
```

`drink` uses each wine's own drinking window. A wine without one gets a
broad estimate from its style, grape or appellation, marked "est.", from
package `estimate`.

`enrich` matches wines against [LWIN](https://www.liv-ex.com/lwin/), Liv-ex's
free wine identifiers (CC BY 4.0; download the XLSX yourself). It records
each match's LWIN and fills in any missing country, region, subregion,
classification, colour and style. Matching is cautious:

- every distinctive word in the wine's name must appear in the LWIN record;
- the producer names and countries must agree;
- there must be no near tie between candidates.

So a single-vineyard wine won't be matched to the producer's generic
bottling. LWIN leans to fine wine: on a real 327-wine cellar, 118 matched.

The cellar lives in `-cellar FILE`, or `$DECANT_CELLAR`, or `./cellar.json`.
The extension picks the storage: `.json`, `.csv`, `.db` or `.sqlite`.

`import -merge` skips bottles already in the cellar (matched by the app's
bottle IDs) and reuses producers and wines with the same names. The same
wine named differently in two apps isn't matched yet.

## Formats

| Format | Reads | Writes |
|---|---|---|
| decant JSON / CSV | lossless | lossless |
| InVintory | by-bottle and by-label exports, current and past | the spreadsheet import template (staff-matched) |
| CellarTracker | bottle-level and list exports (browser or WebQuery) | the bulk-import template (staff-matched) |
| VinoCell | wines, bottles stored, bottles gone and ratings exports | the CSV import template (500 wines per file) |
| VaultSomm | its CSV export, and its import template | the CSV import template (bottles still held) |
| OENARI | its CSV backup, and its import files | CSV import files: one for the cellar, one for consumed bottles |
| Saignée | its two CSV import templates | the fuller import template, plus Type and Notes (bottles still held) |
| Oeni | its Excel import template | the Excel import template (bottles still held) |
| Sommo | its cellar inventory template | the inventory template, plus size, currency, colour, style, origin and grapes (bottles still held) |
| Cave | its CSV export, assumed to have the import's columns (under any of their aliases); no real export seen | the CSV import file, with places as cellar, rack, row and slot (bottles still held; 5,000 lines per file) |
| Cellarion | its data.json export (not the zip around it), and the JSON and CSV it imports | a JSON array of bottles for its bottle import, removed bottles included |
| Ploc | its export set: wines, cellar slots, and purchases and consumption | the same three files, assuming Ploc imports what it exports (one Ploc wine per size) |
| Ma Cave à Vins | its CSV export, with German, English or French column names; no real export seen | the same CSV with English column names, assuming the app imports what it exports |
| Oeno by Vintec | its CSV export (cabinets and bottles), from Cellarion's description; no real export seen | nothing: Oeno has no import |
| Vivino | "Export cellar", and the account export's cellar, wine list, wishlist and prices files | nothing: Vivino has no import |

App import formats hold less than decant does. Every export returns a
report of what it couldn't carry, such as locations for VinoCell, or
tasting notes for InVintory and VinoCell. See `docs/research/` for each
format's details.

```go
import (
	"github.com/simonwistow/decant/codec"
	_ "github.com/simonwistow/decant/codec/all"
)

files := []codec.File{{Name: "export.csv", Data: data}}
from, _, err := codec.Resolve(files)    // which app made these?
c, report, err := from.Decode(files)
to, _ := codec.Lookup("cellartracker")
out, report, err := to.Encode(c)   // report lists what was left out
```

```go
import "github.com/simonwistow/decant/cellar"

c := cellar.New()
p, _ := c.AddProducer(cellar.Producer{Name: "Domaine Exemple"})
w, _ := c.AddWine(cellar.Wine{ProducerID: p.ID, Name: "Riesling", Vintage: 2018})
b, _ := c.AddBottle(cellar.Bottle{WineID: w.ID, Location: cellar.Location{Path: []string{"Fridge"}}})
c.RemoveBottle(b.ID, nil) // drunk, gifted, or just gone: the reason is optional
```

Store and reload a cellar. The backend is chosen by file extension:

```go
import (
	"github.com/simonwistow/decant/store"
	_ "github.com/simonwistow/decant/store/file"   // .json, .csv
	_ "github.com/simonwistow/decant/store/sqlite" // .db, .sqlite, sqlite://
)

s, _ := store.Open("cellar.db")
defer s.Close()
s.Save(ctx, c)
c, _ = s.Load(ctx)
```

## Layout

| Directory | What it holds |
| --- | --- |
| `cellar/` | The model: producers, wines, bottles, vintages, drinking windows |
| `codec/` | Import and export for each app (`codec/all` registers them all) |
| `store/` | Saving a cellar: JSON or CSV files, SQLite |
| `enrich/`, `estimate/` | LWIN enrichment; fallback drinking windows |
| `cmd/decant/` | The command-line tool |
| `cellarport/` | The web converter, a separate Go module |
| `internal/` | Shared helpers, not part of the API |
| `docs/` | Design and research notes |

Run the tests with `go test ./...`. To regenerate the golden JSON in
`testdata/`, run `go test -update` and review the diff.

- [Developing](DEVELOPING.md): tests, golden files, real data, adding a codec
- [Deploying](DEPLOYING.md): cellarport on Fastly and other platforms
- [Design draft](docs/design.md)
- Research: [apps and formats](docs/research/apps.md),
  [InVintory export](docs/research/invintory.md),
  [metadata sources](docs/research/data-sources.md)
- [Naming candidates](docs/naming.md)

Licence: MIT.
