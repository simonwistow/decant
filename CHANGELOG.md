# Changelog

Notable changes to decant and cellarport. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project
follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html). See
[docs/RELEASING.md](docs/RELEASING.md) for how entries become releases.

## [Unreleased]

## [0.2.0] - 2026-12-07

### Added

- cellarport's footer, on every page, says "For questions please contact
  support@cellarport.wine", with a mailto link. It also now names Oeni
  among the apps cellarport isn't affiliated with.
- cellarport converts into Oeni: it's in the list of apps, with pages for
  moving from CellarTracker, InVintory and VinoCell into Oeni (Oeni has no
  export, so none out of it), its import steps and what its import can't
  hold. The download is an Excel workbook. Uploads may now be .xlsx files,
  which the page leaves for the server to recognise on convert.
- cellarport converts to and from Cave: it's in the list of apps, with
  pages for moving between Cave and CellarTracker, InVintory and VinoCell,
  its export and import steps (Settings, Data, Export CSV and Import CSV)
  and what its import can't hold. Cave doesn't publish its export's
  columns, so cellarport assumes they're the import's, and says that a
  drunk bottle may read as still in the cellar.
- cellarport converts to and from Cellarion, Ploc and Ma Cave à Vins:
  they're in the list of apps, with their export and import steps and
  what their imports can't hold. Each has pages for moving to and from
  CellarTracker, InVintory and VinoCell; moves between two of the newer
  apps work in the form but have no page of their own. Ploc's and Ma Cave
  à Vins's imports aren't documented, and their steps say that cellarport
  writes what their exports write, untried. A Ploc conversion gives three
  files and a zip of them. The home page's title still names the three
  main apps; its summary, questions and footer name the rest.

- VaultSomm: decant reads VaultSomm's CSV export (`vaultsomm-cellar.csv`)
  and writes its CSV import template, one row per wine and size with a
  quantity, for the bottles still in the cellar (VaultSomm values what you
  hold). The export suits VaultSomm's importer: a wine with no region gets
  its country as the region, since VaultSomm looks up critic scores by
  region; sizes are written as VaultSomm lists them ("3L"); line breaks
  become spaces, because its importer splits rows on them; and vintages
  before 1900, which it rejects, are left out and reported.
- OENARI: decant reads OENARI's CSV backup and its import files, and writes
  its import layout: `oenari-import.csv` for the cellar and, when bottles
  have left it, `oenari-consumed.csv`, which OENARI imports as consumed.
- Saignée: decant reads and writes Saignée's CSV import templates. It
  writes the fuller one (wine name, producer, vintage, region, varietal,
  quantity, location, purchase price, drinking window) plus the Type and
  Notes columns Saignée's import guide describes, for the bottles still in
  the cellar. Saignée's export isn't documented; decant reads it if it
  uses the templates' columns.
- Oeni: decant reads and writes Oeni's Excel (.xlsx) import template, with
  its bottle sizes ("Magnum (1.5 L)") and types ("White Sparkling"), for the
  bottles still in the cellar; each bottle's cellar is the first part of
  its location. decant gains a small .xlsx writer for it. Reading a
  workbook means inflating a zip, so `codec.MaxInflated` (64 MiB) caps how
  far one may expand, counting what it costs in memory (every part
  inflated, each shared string, each cell) and not only its bytes; past it
  Decode fails with `codec.ErrTooLarge`, a new error. cellarport lowers the
  cap to 32 MiB and says when a workbook is too large: a 30,000-row
  workbook fits, and no workbook built to expand has grown the heap past
  about 60 MiB in tests.
- Cave: decant reads and writes the CSV that Cave (iPhone and iPad)
  imports, following its import guide: any of its column names and
  aliases, its sizes, prices and colour words, and places as cellar, rack,
  row and slot. It writes the bottles still in the cellar, at most 1,000
  bottles to a line and 5,000 lines to a file. Cave's own export should
  read too if it uses the same columns, but its columns aren't published,
  and a drunk bottle in one would read as still in the cellar.
- Cellarion: decant reads Cellarion's export (`data.json`, the file inside
  its zip) and the JSON and CSV it imports, and writes a JSON list of
  bottles for its bottle import, with grapes, drinking windows, ratings,
  rack positions and bottles that have left the cellar. Fields decant has
  no place for, such as photos and opened bottles, are kept and written
  back. The formats come from Cellarion's source; nothing has been tried
  against Cellarion itself.
- Ploc: decant reads Ploc's export, the wines file with its stock, the
  cellar slots file and the purchases and consumption file, joined on each
  wine's ID: bottles still held go into their slots, and the history gives
  purchases, drunk and sold bottles. It writes the same three files,
  assuming Ploc imports what it exports. The layout comes from another
  open-source importer's tests, taken from a real export; nothing has been
  tried against Ploc. Cave no longer claims Ploc's wines file.
- Ma Cave à Vins: decant reads the app's CSV export, with its column names
  in German, English or French: each line's bottles held and bottles drunk
  (with no date), price, market value, size in litres, score out of 5,
  alcohol, grapes and date added. Cellaring, food pairings and the photo
  are kept and written back. It writes the same file with English column
  names, assuming the app imports what it exports. The layout comes from
  another open-source importer; nothing has been tried against the app.
- Oeno by Vintec: decant reads its CSV export, the cabinets and then one
  row per bottle, in both the bare and the fully quoted forms Oeno wrote,
  with each bottle's cabinet, shelf, slot and layer, its purchase, and
  when it was drunk. Oeno has no import, so `decant formats` lists it as
  read only. The layout comes from another open-source importer's
  description; no real export has been tried.
- Sommo: decant reads and writes Sommo's cellar inventory template (rack,
  position, wine, producer, vintage, quantity, drinking window, cost,
  note), for the bottles still in the cellar, adding plainly named columns
  for size, currency, colour, style, country, region, appellation and
  grapes for Sommo's column mapping to pick up. Sommo doesn't publish which
  fields it maps, nor its export's columns.
- Vivino: decant reads vivino.com's "Export cellar" file and the account
  export's `cellar.csv`, `full_wine_list.csv`, `wishlisted.csv` and
  `user_prices.csv`, joined by Vivino's vintage IDs. Your ratings and
  reviews come across as ratings out of 5. Vivino has no import, so
  `decant formats` lists it as read only and converting to it fails with
  `codec.ErrNoEncode`, a new error for formats decant can only read.

- `make -C cellarport/deploy/render check` reports whether Render deployed
  the latest push to `main` by itself, and fails if it deployed it only by
  hand or not at all, which is what happens, silently, when Render's GitHub
  App can't see the repository. `status` lists recent deploys and what
  started them; `deploy` deploys GitHub's `main` through the API.
  DEPLOYING.md explains the trap.

### Changed

- cellarport's page titles and descriptions are shorter, so link previews
  and search results show them whole: titles are at most 60 characters
  (such as "CellarTracker to InVintory converter · cellarport") and
  descriptions at most 125, counted as served (an `&` goes out as `&amp;`),
  which a test holds every indexed page to. Pages now carry X (Twitter)
  title, description and image tags as well as Open Graph ones, and the
  share image adds "Convert wine cellars for free at www.cellarport.wine".
  Its URL carries a hash of the picture (`og.png?v=…`), so link previews
  that cache images by URL see each new one.

### Fixed

- cellarport no longer says a JSON file (a decant backup, or now a
  Cellarion export) doesn't look like an export it knows when the file is
  chosen: the page can't recognise JSON from its first line, so it now
  leaves it to the server, which reads it whole on convert.

- `make -C cellarport smoke EXPECT=$(git rev-parse --short HEAD)` works
  past a tag again: a site serving `v0.1.0-1-g7b5d49b` (`git describe`)
  and Render, which shows only the commit (`7b5d49b`), both match either
  form of the same commit.

## [0.1.0] - 2026-12-03

### Added

- `decant version` (and `decant -version`) prints the version: the one a release builds in, else the module version `go install …@vX.Y.Z` records.

- Release tooling from go-webapp-template: `CHANGELOG.md` follows Keep a Changelog, checked by `go run ./internal/cmd/changelog lint`; `make release-check` and `tools/package-release.sh` build what a release publishes. GitHub Actions run CI on every push (lint, govulncheck, tests on Linux and macOS, a smoke test of cellarport) and, for each version tag, publish `decant` and the cellarport server for Linux and macOS (amd64 and arm64, each built and run on its own runner), the cellarport Fastly binary, a multi-platform cellarport image on GitHub Container Registry, and a GitHub release with checksums and build provenance. See [docs/RELEASING.md](docs/RELEASING.md).

- cellarport is deployed on Render too (https://render.cellarport.wine,
  also https://cellarport.onrender.com),
  building from GitHub on each push to `main`. The server shows the commit
  Render deployed (`RENDER_GIT_COMMIT`) when no version was built in, and
  the smoke test checks Render as well.

- `make -C cellarport smoke` checks every deployed site, at its platform's
  own address and its cellarport.wine name: health, security headers,
  canonical URLs and structured data, the pair pages, robots.txt,
  sitemap.xml, llms.txt, icons, detection, a conversion, the refusals (bad
  target, quantity bomb, oversized upload, unknown path), the version
  served and the certificate's expiry. The checks are tested against the
  handler itself.

- cellarport is ready for search engines, answer engines and LLMs. Each move
  between two apps has its own page (such as `/cellartracker-to-invintory`)
  with the target app chosen, the steps from export to import, what the
  target can't hold, and questions and answers. Every page has a title with
  the app names, a description, a canonical URL on www.cellarport.wine,
  Open Graph tags with a share image, icons, and schema.org structured data
  (WebApplication, FAQPage, HowTo, BreadcrumbList). The site serves
  `/robots.txt`, `/sitemap.xml`, `/llms.txt` and `/favicon.ico`. The
  wording lives in one file (`cellarport/site/seo.go`), shared by both
  themes. Result and error pages are `noindex`. The home page gains
  questions and answers and links to every move, and the footer says
  cellarport is independent of the apps it converts between.

- cellarport is deployed on Fly, exe.dev and Railway as well as Fastly.
  Railway deploys now upload a `git archive` of HEAD rather than the working
  directory, and `railway.json` is gone: Railway no longer reads it, so the
  service is set up once by hand (see DEPLOYING.md).

- cellarport gains optional JavaScript (the page works the same without it).
  Choosing files detects the app from their header lines alone. Files can be
  dropped anywhere. Uploads run in the background, animating with the real
  progress (Spill's pool rises; Rack's bottles leave the rack), with reduced
  motion respected. Downloads become in-memory files, and the last target is
  remembered. Split VinoCell output also comes as one zip. The CSP adds
  script-src and connect-src 'self'.

- cellarport has a new look, and a choice of two: Spill (default), a bottle
  pouring a pool of wine, and Rack, a wine rack at night with the form as a
  label. Set CELLARPORT_THEME, or THEME at build time on Fastly. Fonts are
  self-hosted. The result page leads with the download and the target app's
  import steps, and lists what didn't carry over with counts.

- cellarport: a stateless web converter in `cellarport/` (its own Go module).
  Upload exports, the format is detected, download another app's import file
  with a list of what didn't carry over. Runs as a server or on Fastly
  Compute, with deploy targets for Fastly, Fly, exe.dev, Railway, Render and
  Cloud Run.

- LWIN enrichment (`enrich/lwin`, `decant enrich`): loads Liv-ex's LWIN XLSX,
  matches wines cautiously, records LWIN-11 (or LWIN-7 for NV) and fills
  gaps. Dry run unless `-apply`.

- Internal streaming XLSX reader (no new dependency).

- Readiness: `Wine.Readiness(year)` gives hold, ready, peak, drink-soon or
  past-prime from a wine's windows. Package `estimate` supplies a broad,
  labelled fallback window when a wine has none.

- `Cellar.Verticals` finds wines held in several vintages (by name, or by
  LWIN-7).

- CLI: `decant drink` and `decant verticals`.

- `decant` command-line tool: add, list, show, remove, restore, delete,
  import (with -merge or -replace), export, convert, detect and formats.

- `Cellar.Merge` adds one cellar to another without duplicating bottles that
  carry the same app IDs. `FoldName` is the name-matching key.

- Import and export for InVintory, CellarTracker and VinoCell, reading every
  export each app offers and writing each app's import template. Exports
  report what the target format can't hold.

- `codec.Resolve` autodetects which app produced a set of files, and
  `codec/all` registers every format.

- `Wine.Notes` for notes about a wine as a whole.

- Storage: `store.Open` picks a backend by extension or scheme. Lossless
  native JSON (versioned) and CSV files are written atomically, and SQLite
  (pure Go, no cgo) stores full JSON documents plus queryable columns. All
  backends pass a shared conformance suite.

- Codec interface, registry and format detection, with native JSON and CSV
  codecs.

- Go module `github.com/simonwistow/decant` with the core model: Producer,
  Wine (one wine in one vintage) and Bottle. Supports add (single or n
  copies), remove (reason optional) and restore, delete (refused while
  referenced), validation, and JSON encoding. Also parsers for vintages
  (including NV spellings), money (exact minor units) and bottle sizes.

- Project named `decant` (library) and `cellarport` (website).

- Research updated from real files: CellarTracker bulk template and browser
  export, VinoCell exports and import template, InVintory import template and
  past-bottles exports (by bottle and by label), CellarTracker bottle-level
  export, and the LWIN database (with producer match rates).

- Research notes on wine cellar app formats, the InVintory export, and open
  metadata sources.

- Draft design: Codec/Store split and the data model.

### Changed

- `decant export` and `decant convert` write files only you can read (0600), and create the output directory as 0750: an export is your whole collection. Files are written through an `os.Root`, so none can land outside the directory given.
- The code is linted with go-webapp-template's golangci-lint configuration (`.github/golangci.yml`, British spelling). The SQLite store closes rows with `defer`, and a phonetic-hint error in an XLSX file is now reported instead of ignored.

- The model moved from the repository root into package `cellar`: import
  `github.com/simonwistow/decant/cellar` and write `cellar.New()`,
  `cellar.Bottle` and so on where it was `decant.…`. The root now holds only
  go.mod, the README, licence, changelog and directories.

- Imports use half the memory: CSV rows are streamed rather than all held at
  once, repeated names are folded once, date formats are chosen by shape, and
  per-row allocations were removed (87 → 43 MiB allocated for 20,000
  bottles). cellarport's Fastly upload limit rises from 2 MB to 4 MB.

- Loading now rejects unknown fields rather than silently dropping them.

### Security

- Go toolchain raised to 1.26.11 (`toolchain` in both go.mod files; the minimum stays Go 1.26). Builds made with Go 1.26.0 carried standard-library vulnerabilities that govulncheck finds reachable: in `encoding/xml` through decant's XLSX reader, and in `net/http`, `crypto/tls`, `crypto/x509` and `net/textproto` in cellarport's server, including GO-2026-6859, which could crash an HTTP/1 server.

- Imports refuse files that ask for more than 200,000 bottles
  (`codec.MaxBottles`), and cellarport for more than 50,000. A quantity
  column is just a number, so before this a 390-byte file asking for a
  billion bottles could exhaust a server's memory. cellarport's upload limit
  is now 4 MB on every platform, not 20 MB: a 20 MB conversion peaked at up
  to 190 MiB, so two at once could exhaust a 256 MB server. cellarport never
  decompresses uploads (zip, gzip, or a gzip-encoded request body), and tests
  now check that compressed uploads stay small and that quantity bombs are
  refused.

- Container builds (Fly, Cloud Run, Railway, Render) no longer send `data/`,
  `secrets/` or `.git` to the builder: a `.dockerignore` keeps them out of
  the build context, and a test guards it.

[Unreleased]: https://github.com/simonwistow/decant/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/simonwistow/decant/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/simonwistow/decant/releases/tag/v0.1.0
