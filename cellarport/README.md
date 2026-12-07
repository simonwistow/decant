# cellarport

A web page that converts a wine collection exported from one cellar app
into another app's import format. Upload your exports and cellarport works
out which app they came from. You pick the target and download the result,
along with a list of anything the target format can't hold.

It comes in two looks, chosen when it's deployed:

- **spill** (the default): a bottle tips a pool of wine across the page,
  and the upload form floats on it;
- **rack**: the cellar at night, with a wine rack seen end-on and the form
  as a cream wine label.

Set `CELLARPORT_THEME=rack` for the server. On Fastly Compute, which has no
environment variables, the theme is fixed at build time:
`THEME=rack make -C cellarport/deploy/fastly deploy`. Fonts (Fraunces, Inter
and Young Serif, all SIL Open Font License) are self-hosted, so visitors'
browsers contact no third party.

A little JavaScript (`site/static/app.js`, no framework) improves the page
where it runs, and the page works the same without it:

- **Detection on choosing files:** the page reads each file's first line
  and sends only those header lines to `/detect`. It then says which app
  made the files and steers the target away from that app. An Excel
  workbook can't be recognised from its first bytes, nor a JSON file
  (decant's or Cellarion's) from its first line, so the page says nothing
  about those, and the server reads them on convert.
- **Drag and drop:** files can be dropped anywhere on the page.
- **Background upload with animation:** the form uploads in the
  background, and the theme animates with the real upload progress: Spill's
  pool rises, and Rack's bottles leave the rack. Visitors who ask for reduced
  motion get no animation.
- **In-memory downloads:** results become Blob links.
- **The last target app is remembered** in the browser, except on a pair's
  page, which chooses the target itself.

When a conversion gives several files (Ploc's three, or VinoCell's split of
a large cellar), the result also offers a zip of them all, with or without
JavaScript.

## Pages for search engines and LLMs

Besides the home page, each move between two apps has a page of its own,
such as `/cellartracker-to-invintory`, as long as CellarTracker, InVintory
or VinoCell (the main apps) is at one end: six between those three,
twenty-four to and from Cellarion, Ploc, Ma Cave à Vins and Cave, and three
into Oeni, which has no export to move out of. Cave's export is assumed to
have its import's columns, which are documented. Moves between two of the other
apps work in the form but have no page. Ploc's and Ma Cave à Vins's imports
aren't documented, so their steps say the files are assumed to import and
untried. Each page has the form with the target chosen, the steps from exporting to importing, what the target app
can't hold, and questions and answers.

Everything search engines, answer engines and LLMs read is in one place,
`site/seo.go`, shared by both themes through `site/templates/shared/`:

- page titles (at most 60 characters) and descriptions (at most 125, so
  link previews show them whole; a test checks), the canonical URL
  (`SiteURL`, https://www.cellarport.wine, whichever host serves the page),
  Open Graph and X (Twitter) tags, with a share image
  (`site/static/og.png`, its URL versioned by a hash of the picture) and
  icons;
- structured data (schema.org JSON-LD): WebSite, WebApplication and an
  FAQPage on the home page; HowTo, FAQPage and BreadcrumbList on each pair's
  page. The visible questions and steps come from the same data, and tests
  check that the page shows what its structured data claims;
- what each app's import can't hold (`Drops` on each format), which a test
  keeps in step with what its codec reports losing;
- `/robots.txt` (everything allowed), `/sitemap.xml` and `/llms.txt`, a
  Markdown summary for language models (see llmstxt.org).

Result and error pages are marked `noindex`. Change the wording in
`seo.go`, and the pages, structured data and llms.txt all follow.

It stores nothing: files are read into memory, converted, and returned
inside the response page as download links. Logs record only the request
line, status and timing.

cellarport is a separate Go module within the decant repository, so its web
and Fastly dependencies stay out of the library's `go.mod`. It builds
against the library beside it (`replace ../`).

## Run and test

```sh
make -C cellarport run           # http://localhost:8080
CELLARPORT_THEME=rack make -C cellarport run
make -C cellarport test          # unit tests, plus the Fastly (wasip1) build
make -C cellarport docker-build  # container image
```

## Deploy

[DEPLOYING.md](../DEPLOYING.md) covers each platform, credentials, rollback
and post-deploy checks. In brief:

The same handler runs as an ordinary server (`cmd/server`) and on Fastly
Compute (`cmd/edge`). Platform tokens and names go in
`cellarport/secrets/deploy` (git-ignored, `KEY=VALUE`). cellarport has no
other settings and needs no database, volume, store or backend.

| Platform | How | Needs in `secrets/deploy` |
|---|---|---|
| Fastly Compute | `make -C cellarport/deploy/fastly deploy` (`serve` runs it locally) | `FASTLY_API_TOKEN` (or a CLI profile) |
| Fly | `make -C cellarport/deploy/fly create deploy` | `FLY_API_TOKEN`, `FLY_ORGANISATION`, `FLY_APP_NAME`, `FLY_REGION` |
| exe.dev | `make -C cellarport/deploy/exedev VM=cellarport create deploy` | (your exe.dev ssh key) |
| Railway | one-time service setup (see DEPLOYING.md), then `make -C cellarport/deploy/railway deploy` | `RAILWAY_TOKEN` (a project token) |
| Render | a Blueprint with file path `cellarport/deploy/render/render.yaml` | nothing |
| Cloud Run | `make -C cellarport/deploy/cloudrun setup deploy` | `GCP_PROJECT`, `GCP_REGION` |

Uploads are limited to 4 MB (about 30,000 bottles) on every platform, and a
file may ask for at most 50,000 bottles, whatever its quantity columns say.
Nothing uploaded is decompressed except .xlsx workbooks (Oeni's template),
which are read only to 32 MiB of memory and refused as too large past it,
however small the file. Memory sets the limit: a 4 MB upload peaks
at about 36 MiB more heap on a server, where 20 MB peaked at 135-190 MiB. On
Fastly Compute, under Viceroy, a minimal Go program already uses about 37 MiB
of WebAssembly heap and cellarport idles at 40.5 MiB; a 2.7 MB export (20,000
bottles) peaks at 71.5 MiB, and a 5.4 MB one (40,000 bottles) at 101 MiB.

The first Fastly deploy creates the service: put the service ID it prints
into `deploy/fastly/fastly.toml`.
