# Developing

## Requirements

- Go 1.26.
- golangci-lint v2.15, for `make lint`.
- Optional: the Fastly CLI, to run cellarport under Viceroy; Docker, to
  build the container image.

The repository holds two Go modules: the library and CLI at the root, and
cellarport in `cellarport/`, which builds against the library beside it
(`replace ../`). The README's [layout table](README.md#layout) says what
each directory holds.

## Build and test

The root `Makefile` runs what CI runs (`make help` lists its targets):

```sh
make test          # race tests of both modules, the wasip1 build, the allocation budget
make lint          # golangci-lint v2.15 (as CI pins), the changelog lint, the wasip1 vet
make vuln          # govulncheck, both modules
make smoke-local   # serve cellarport on localhost and smoke-test it
make build         # decant and the cellarport server into bin/, versioned by git describe
make check         # all of the above, the Fastly build and the container image (needs Docker)
```

Or piece by piece:

```sh
go build ./...
go test ./...                 # library, codecs, stores, CLI
go test -short ./...          # skips the slow LWIN database test
make -C cellarport test       # vet, race tests, the Fastly (wasip1) build,
                              # and the allocation budget
make -C cellarport run        # http://localhost:8080
CELLARPORT_THEME=rack make -C cellarport run
go run ./cmd/decant             # usage and commands
```

## Golden files

The codec tests and `cellar` compare output with golden files in each
package's `testdata/`. After an intended change, rewrite them and review the
diff before committing:

```sh
go test ./cellar ./codec/... -update
git diff -- '*/testdata/*'
```

## Real exports: `data/`

`data/` is git-ignored and holds real exports from a personal cellar. Tests
that use it find it through `codectest.RealData` or `RealFiles` and skip
when a file is missing, so everything passes without it.

```
data/
  invintory/      by-bottle.csv, by-label.csv, past-bottles-by-*.csv, import-template.csv
  cellartracker/  bottle-level.csv, bottles.csv
  vinocell/       export-wines.csv, export-bottles-stored.csv, export-bottles-gone.csv, export-ratings.csv
  vaultsomm/      import.csv (VaultSomm's template)
  oenari/         oenari-import-sample.csv, oenari-import-sample-consumed.csv (from support.oenari.com)
  saignee/        wine-inventory-template.csv, wine-cellar-inventory.csv (Saignée's templates)
  oeni/           import.xlsx (Oeni's template)
  lwin/           lwin-database.xlsx (Liv-ex's free download), regressions.json
```

`lwin/regressions.json` lists real wines the LWIN matcher must match, or
must not match. It is a list of `{"Producer", "Name", "Country", "Match"}`
objects.

## No real data in committed files

The repository is public. Nothing from a real export goes into code, tests,
fixtures, docs or commit messages. That covers producer and wine names,
vineyards, cuvées, bottle codes, barcodes, notes, shops and storage
locations.

- Use invented names: Domaine Exemple, Maison Fictive, Chateau Fictif, Old
  Vineyard, Cool Room, Tall Fridge.
- Don't make test names by tweaking real ones. A real surname or
  distinctive word left inside an invented name still identifies the wine.
- Real-cellar regression cases go in git-ignored files under `data/`.
- Before committing, search the staged files for distinctive words from the
  exports, ignoring case and accents. Search for single words as well as
  whole names. Some fixtures aren't UTF-8 (the apps export UTF-16 and
  Windows-1252), so search bytes, not just text.

## Adding a codec

1. Make a package under `codec/` that implements `codec.Codec`: `Name`,
   `Detect`, `Decode` and `Encode`.
2. `Detect` must be cheap and must never fail. Return `Certain` only for a
   signature no other format shares. `/detect` in cellarport sees only the
   files' header lines.
3. `Decode` keeps going past bad values and records each one in the
   `Report`. Return an error only when nothing usable came out.
4. `Encode` writes what the app's importer accepts, and reports in the
   `Report` everything the format can't hold.
5. Register it in `init` with `codec.Register` and import it from
   `codec/all`.
6. Add invented fixtures and golden files in `testdata/`. Add a
   `TestRealExports` that reads `data/<app>/` through
   `codectest.RealFiles`, and add the files to
   `codec/all`'s `TestRealExportsHaveExactlyOneOwner`.
7. Write the format up in `docs/research/`, including which details are
   guesses.

Stores work the same way: `store.Register` with a key and an `Opener`.
`store/storetest` holds the shared conformance tests.

## cellarport

- The page works without JavaScript. `site/static/app.js` only enhances it.
- The CSP allows nothing from other origins and no inline styles or
  scripts. `TestThemes` fails on an inline `style=` or an external resource.
- Memory matters on Fastly, where each request has a fixed heap.
  `TestAllocationBudget` converts a 20,000-bottle export and fails if
  allocations grow past the budget. It is skipped under `-race` and
  `-short`, and `make test` runs it separately.
- Uploads are untrusted. cellarport decompresses nothing but .xlsx
  workbooks, which it reads only to `codec.MaxInflated` (64 MiB by default;
  cellarport lowers it to 32 MiB, `site.MaxInflated`), counted in memory
  rather than bytes, and refuses with a "too large" message past it. A
  decode may create at most `codec.MaxBottles` bottles (200,000 by default;
  cellarport lowers it to 50,000), however large the quantities in the
  file. `bomb_test.go` checks all of this with zip, gzip and workbook bombs
  and memory limits. A workbook bomb still costs CPU: the worst found takes
  about 0.65 s natively, twice a genuine 30,000-row workbook.
- Uploads are limited to 4 MB, `site.MaxBody`, because of memory:
  `TestUploadLimitFitsSmallServers` fails if the largest allowed upload
  allocates more than 100 MiB.
- Themes live in `site/templates/<theme>/` and `site/static/<theme>.css`.
  Fonts are self-hosted under `site/static/fonts/` with their licences.

Deployment is in [DEPLOYING.md](DEPLOYING.md).

## CI and releases

`.github/workflows/ci.yml` runs on every push and pull request: lint and
govulncheck, the tests and the local smoke test on Linux (`ubuntu-26.04`)
and macOS (`macos-26`), and the builds, including the container image.
Pushing a `vX.Y.Z` tag runs `release.yml`, which builds, runs and publishes
the binaries and the image: see [docs/RELEASING.md](docs/RELEASING.md).

## Changes

Add each user-visible change to `CHANGELOG.md` under `## [Unreleased]`, in
its Keep a Changelog group (Added, Changed, Fixed, …), and update the README
or `docs/` in the same commit.
