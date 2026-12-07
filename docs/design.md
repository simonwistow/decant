# Design (draft)

Status: draft, 2026-11-27. It is based on the research in `docs/research/`.
The data model and add/remove (step 4) are implemented in package
`cellar`. Where the code and this document differ, the code wins and this
document should be updated.

## Core split: Codec vs Store

**Implemented (step 5):**

- `codec`: the Codec interface, a registry, and detection.
- `codec/native`: lossless JSON and CSV.
- `store`: the Store interface, opened by file extension or URL scheme.
- `store/file`: `.json` and `.csv` files, saved atomically.
- `store/sqlite`: SQLite via the pure-Go modernc driver.
- `store/storetest`: a conformance suite that every backend runs.

Decisions taken while building it:

- **A Store loads and saves whole cellars**, not single rows. decant is used as
  load, change, save, and personal cellars are small (thousands of bottles), so
  per-row operations would add complexity without benefit. They can be added
  if a long-running server ever needs them.
- **SQLite keeps each entity's full JSON in a `data` column**, which is what
  Load reads, plus a few plain columns for querying (name, vintage, colour,
  region, location, in-cellar, removal date and reason). That makes it lossless
  by construction. New model fields need no schema change, and ordinary SQL
  still works. The plain columns are a read-only projection. Postgres/MySQL
  will follow the same layout with JSONB/JSON.
- **Unknown fields are an error when loading**, in JSON, in SQLite's documents,
  and in the core `Cellar.UnmarshalJSON`. An older build reading a newer file
  would otherwise silently drop the new fields on its next save. The JSON
  envelope also carries a version number.
- **Native CSV is one row per bottle**, with the wine and producer repeated.
  Lists are `;`-separated with backslash escapes, varietals read
  `Grape (50%)`, and structured fields are JSON in a cell.
  - CSV can't tell "no purchase recorded" from "an empty purchase", so empty
    optional groups become nil.
  - Bottle order is kept. Producers and wines come back in first-use order.
  - As a *store*, a CSV that produces any warnings (an unknown column, or a
    wine described two ways) refuses to load, so a save can't rewrite it
    silently. *Importing* the same file with the codec reports the warnings
    and carries on.

- **Codec** (format plugin): reads and writes a whole collection. Examples:
  native JSON, native CSV, XML, InVintory, CellarTracker, VinoCell, Vivino
  (decode only).
- **Store** (persistence): handles individual operations (add, remove, update,
  query, transactions). Examples: SQLite first, then Postgres and MySQL.
- A file-backed store is an adapter: it loads through a *lossless* codec,
  mutates in memory, and saves atomically. So JSON is both a codec and a store.

Native formats are **lossless**: every field, ID and event round-trips. App
codecs are **lossy**, and they must say so (see the loss report below).

### Codec shape

The research shows a collection often arrives as *several files*:

- InVintory: by-bottle + by-label + past bottles
- VinoCell: wines + in stock + gone
- CellarTracker: Bottles + Notes + …

```go
type File struct {
    Name string
    Data []byte // raw bytes: the codec handles BOM / UTF-16 / Windows-1252
}

type Codec interface {
    Name() string                             // "invintory"
    Detect(files []File) []Match              // which files it recognises, and as what, with confidence
    Decode(files []File) (*Cellar, *Report, error)
    Encode(c *Cellar, opts EncodeOptions) ([]File, *Report, error) // may emit .xlsx
}
```

`Report` lists warnings, unparsed values, and **fields dropped on export**, e.g.
"InVintory import ignores tasting notes on 12 bottles". The website shows this
before you download. Format autodetection runs `Detect` across all codecs,
using header fingerprints plus encoding sniffing.

## App codecs (step 6)

Implemented: `codec/invintory`, `codec/cellartracker`, `codec/vinocell`,
`codec/vaultsomm`, `codec/oenari`, `codec/saignee`, `codec/oeni`, `codec/sommo`, `codec/cave`, `codec/cellarion`, `codec/ploc`, `codec/macave`, `codec/vivino` and `codec/oeno` (read only), plus `codec/all`, which registers everything. Shared helpers live in
`codec/internal`:

- `tabular`: encoding sniffing (BOM, UTF-16, Windows-1252), delimiter
  sniffing, and column tracking so unread cells become extras;
- `build`: deterministic IDs, plus producer and wine de-duplication;
- `vocab`: countries, dates, placeholders and sizes.

Decisions:

- **Every input column is either mapped or kept** in `Extras` as
  `<codec>:<column>`, so nothing in a source file is silently dropped.
- **Several files make one collection.** The per-bottle files are the main
  source. Per-wine files (InVintory by-label, CellarTracker list, VinoCell
  wines) only fill gaps when per-bottle files are present, and are expanded
  into bottles when used alone.
- **Wine names drop the producer prefix** when the app writes "Producer
  Wine" in one column (InVintory, CellarTracker), because the import
  templates want them separate.
- **Appellation, not subregion.** InVintory's "Subregion" and VinoCell's
  "Subregion" hold appellations (Russian River Valley, Sauternes), so they map
  to `Origin.Appellation`. `Origin.Subregion` is CellarTracker's SubRegion
  (Sonoma County).
- **Zero prices are "not recorded".** Apps write `0`/`0.00` for prices nobody
  entered.
- **Market value is per standard bottle.** InVintory prices other sizes
  separately, so a magnum's price is kept as a bottle extra.
- **Exports group identical bottles** into one row with a quantity, and
  report losses as one line per kind of data with a count.
- **Codecs decode their own import format too**, so every export can be read
  back. That is how the round-trip and cross-app tests work.
- **Unverified guesses**, to confirm with the first real submission:
  - CellarTracker consumption types other than "Drank from my cellar", the
    `Defective` value `1`, and the order of the UserWine columns;
  - VinoCell writing "Non vintage" for NV;
  - InVintory accepting `NV`.

## Data model

```go
type Cellar struct {
    Producers []Producer
    Wines     []Wine
    Bottles   []Bottle
}

type Producer struct {
    ID          string
    Name        string
    SortName    string            // CellarTracker SortProducer
    Aliases     []string
    Country     string
    ExternalIDs map[string]string // "wikidata", "lwin-producer"
}

type Wine struct { // a specific wine *and vintage* (= LWIN-11, CellarTracker iWine)
    ID          string
    ProducerID  string
    Name        string            // without the producer
    Vintage     Vintage           // year | NV | unknown
    Colour      Colour            // red, white, rosé, orange
    Style       Style             // still, sparkling, fortified, dessert (+ sake, spirit)
    Varietals   []Varietal        // {Grape, Percent?}
    Origin      Origin            // country, region, subregion, appellation, vineyard, designation, classification
    ABV         *float64
    DrinkWindow *YearRange        // "drink from/until"
    PeakWindow  *YearRange        // VinoCell "optimal"
    MarketValue *Money
    Ratings     []Rating          // source, score, scale, (critic initials)
    ExternalIDs map[string]string // "lwin", "cellartracker", "vivino", "upc"
    Extras      map[string]string // "<codec>:<column>" → raw value, for round-tripping
}

type Bottle struct {
    ID          string
    WineID      string
    SizeML      int
    Location    Location          // Path []string (e.g. ["Cool Room", "Top"]) + optional grid row/col/depth
    Purchase    *Purchase         // date, delivery date, price, source, order number, note
    Removal     *Removal          // nil = in stock; Date, Reason, Recipient, Revenue *Money, Note
    Tastings    []Tasting         // Date, Score, Note, Public
    Notes       string
    Tags        []string
    ExternalIDs map[string]string // "invintory" (Bottle Code), "barcode"
    Extras      map[string]string
}

type Money    struct { Minor int64; Currency string } // never float
```

Notes on these choices:

- **Wine is per vintage.** That matches CellarTracker's `iWine` and LWIN-11, and
  it lets each vintage carry its own drinking window and price. Verticals come
  from grouping wines by (producer, name), or by LWIN-7 when known.
- **The Removal reason** is a closed set with an "other" escape:
  `drunk, gifted, sold, spoiled, lost, other`. Each codec maps its own terms onto
  it. Examples: VinoCell `Drunk/Offered/Removed`, CellarTracker `ConsumptionType`,
  InVintory's removal reason.
- **Colour + Style replace a single "type"**, because the apps disagree.
  InVintory's `rose_sparkling` becomes rosé + sparkling, and CellarTracker
  separates Type, Color and Category.
- **Lossy targets are real.** VinoCell import is per wine: no locations or
  purchase details, at most 500 wines per file. So `Encode` may return several
  files, and the Report must list what was lost.
- **Vocabulary mapping is a first-class concern.** VinoCell's import only
  accepts closed lists (Category, Sweetness, Effervescence, …), and country
  names must be written in full. Each codec gets a mapping table, plus a test
  that every internal enum value maps to something legal.
- **Detection needs hints.** InVintory's past-bottles and by-label exports have
  identical headers, so `Detect` accepts a filename or a user override.
- **Bottle-per-row is the internal truth.** Codecs that are per wine with a
  quantity (InVintory by-label, CellarTracker List) expand on decode and group on
  encode. CellarTracker needs one row per location/bin.
- **Purchase is inline on each bottle**, not a separate entity. Bottles bought
  together each carry a copy, and codecs group identical purchases when a
  format wants one row per purchase. This avoids a fourth table for little gain.
- **Ratings handle non-numeric verdicts.** InVintory's `Liked`/`Loved`/`Disliked`
  goes in `Rating.Label`; numeric scores carry their scale in `Max`.
- **Remove vs Delete.** `RemoveBottle` records a bottle leaving the cellar,
  with every detail optional, including the reason. `DeleteBottle`/`DeleteWine`/
  `DeleteProducer` erase entities and refuse while something still refers to them.
- **Not yet:** a separate Region entity, and a bottle event log. `Removal` and
  `Tastings` cover the history the apps actually export. Revisit if a store
  needs "moved" events.

## Packages (proposed)

```
(root) decant      model, validation, add/remove/delete, Vintage/Money/Date/size parsing
codec/             Codec interface, detection, Report, encoding sniffing
codec/native/      lossless JSON + CSV
codec/invintory/   codec/cellartracker/   codec/vinocell/   codec/vivino/
store/             Store interface; store/sqlite (modernc.org/sqlite, no cgo)
enrich/            lwin, wikidata, drinking-window rules
cmd/decant/        CLI
```

XLSX output (CellarTracker template, InVintory) would use `excelize` (BSD-3,
compatible with MIT).

## Testing

- Golden-file tests for each codec, using **anonymised** fixtures in `testdata/`.
  The real exports in `data/` are git-ignored.
- Round-trip tests: native codecs must round-trip exactly. App codecs must
  round-trip their own fields.
- Importer acceptance can't be automated, because CellarTracker and InVintory
  imports are reviewed by people. Validate against their documented specs, and
  do one manual submission each before calling a codec "done".
