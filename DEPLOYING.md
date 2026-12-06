# Deploying

Only **cellarport**, the web converter, is deployed. The `decant` library
and CLI are installed with `go install` from the public repository and need
no deployment.

cellarport is live on five platforms:

| Platform | URL |
|---|---|
| Fastly Compute | <https://violently-humorous-seahorse.edgecompute.app> |
| Fly | <https://fly.cellarport.wine> (also <https://cellarport.fly.dev>) |
| exe.dev | <https://exe.cellarport.wine> (also <https://cellarport.exe.xyz>) |
| Railway | <https://railway.cellarport.wine> (also <https://cellarport-production.up.railway.app>) |
| Render | <https://render.cellarport.wine> (also <https://cellarport.onrender.com>) |

The `cellarport.wine` names are CNAMEs (A and AAAA records for Fly) at the
DNS host. Each platform also has the name registered so it can issue the
certificate: `flyctl certs add`, `ssh exe.dev domain add <vm> <name>`, and a
custom domain on the Railway service.

The Cloud Run configuration is written but has never been used against the
real platform.

## What gets deployed

One Go handler (`cellarport/site`) with two entry points:

- `cellarport/cmd/edge`: WebAssembly (wasip1) for Fastly Compute;
- `cellarport/cmd/server`: an ordinary HTTP server, run in a container
  (Fly, Railway, Render, Cloud Run) or as a binary (exe.dev).

It needs no database, volume, store, backend or secrets at run time.
Uploads are converted in memory and nothing is kept.

| Setting | Where | Default |
|---|---|---|
| `CELLARPORT_THEME` | environment: `spill` or `rack` | `spill` |
| `THEME` | Fastly only, at build time (Compute has no environment) | `spill` |
| `PORT` | environment, used when `APP_ADDR` is unset | `8080` |
| `APP_ADDR` | environment, a full listen address | `:$PORT` |

Every platform health-checks `GET /readyz`, which returns `ok`.

Uploads are limited to 4 MB everywhere (about 30,000 bottles), and to 50,000
bottles however large a file's quantity columns. A 4 MB upload peaks at about
36 MiB more heap, so a 256 MB server has room for several at once; at the old
20 MB limit, two at once could run it out of memory. Nothing uploaded is
decompressed except .xlsx workbooks, which are read only to 32 MiB of
memory (`site.MaxInflated`) and refused as too large past it.

The version string comes from `git describe`. Deploy from a clean,
committed tree, or the version ends in `-dirty`.

## Credentials

The deploy Makefiles read `KEY=VALUE` lines from `cellarport/secrets/deploy`.
To use another file, pass `DEPLOY_FILE`:

```sh
make -C cellarport/deploy/fastly deploy DEPLOY_FILE=$PWD/secrets/fastly
```

Both `cellarport/secrets/` and `secrets/` at the repository root are
git-ignored, and `.dockerignore` keeps them out of image builds. Values go
only into recipe environments, never onto command lines, so `make -n` does
not print them.

| Platform | Keys |
|---|---|
| Fastly | `FASTLY_API_TOKEN` (or a `fastly profile`) |
| Fly | `FLY_API_TOKEN`, `FLY_ORGANISATION`, `FLY_APP_NAME`, `FLY_REGION` |
| exe.dev | none: your ssh key registered with exe.dev; optionally `EXE_DOMAIN` |
| Railway | `RAILWAY_TOKEN`: a project token; optionally `RAILWAY_SERVICE_NAME` (default `cellarport`) |
| Render | `RENDER_API_KEY`, `RENDER_SERVICE_NAME`; optionally `RENDER_OWNER_ID` (only needed if the key sees more than one workspace) |
| Cloud Run | `GCP_PROJECT`, `GCP_REGION`, with `gcloud` logged in |

## Before deploying

```sh
go test ./...
make -C cellarport test     # vet, race tests, the wasip1 build, the memory budget
git status                  # clean tree
```

## Fastly Compute (live)

Needs the [Fastly CLI](https://www.fastly.com/documentation/reference/tools/cli/)
(it bundles Viceroy for local runs). The service ID is in
`cellarport/deploy/fastly/fastly.toml`.

```sh
make -C cellarport/deploy/fastly serve                  # local, http://127.0.0.1:7676
make -C cellarport/deploy/fastly deploy                 # build and publish
THEME=rack make -C cellarport/deploy/fastly deploy      # the Rack look
```

`deploy` runs `fastly compute publish`. It builds the wasm, uploads it,
clones the active version and activates the clone.

To roll back, from `cellarport/deploy/fastly` with the token in the
environment:

```sh
fastly service version list
fastly service version activate --version=<N>
```

For a new service, empty `service_id` in `fastly.toml`. The first publish
creates the service and a `*.edgecompute.app` domain. Put the ID it prints
back into `fastly.toml` and commit it (it isn't secret).

## Container platforms

Fly, Railway, Render and Cloud Run build
`cellarport/deploy/docker/Dockerfile` with the repository root as the
context, because cellarport builds against the library beside it. The image
is distroless, runs as `nonroot`, and is about 19 MB.

```sh
make -C cellarport docker-build
docker run --rm -p 8080:8080 cellarport:<version>
```

Keep `.dockerignore` excluding `data/`, `secrets/` and `.git`. Remote
builders upload everything else, and `cellarport/deploy/deploy_test.go`
fails if those exclusions go missing.

**Fly**: machines stop when idle and start on demand (`fly.toml`).

```sh
make -C cellarport/deploy/fly create    # once: the app and its addresses
make -C cellarport/deploy/fly deploy    # builds on Fly's remote builder
make -C cellarport/deploy/fly status    # or logs
```

**Cloud Run**: Cloud Build builds and deploys (`cloudbuild.yaml`).
`gcloud builds submit` uploads the files `.gitignore` allows.

```sh
make -C cellarport/deploy/cloudrun setup    # once: the Artifact Registry repository
make -C cellarport/deploy/cloudrun deploy   # THEME=rack for the Rack look
```

**Railway**: `make -C cellarport/deploy/railway deploy` uploads a
`git archive` of HEAD, never the working directory, so commit first. It sets
the `VERSION` and `CELLARPORT_THEME` service variables (`THEME=rack` for the
Rack look), then builds and waits for the health check. Railway no longer
reads `railway.json`, so set the service up once by hand:

1. Create a project and copy a project token from its settings.
2. Create an empty service named `cellarport`: `railway add --service
   cellarport`, run with `RAILWAY_TOKEN` set.
3. In the service settings, set the Dockerfile path to
   `cellarport/deploy/docker/Dockerfile`, the healthcheck path to
   `/readyz`, and the restart policy to on failure.
4. Generate a domain: `railway domain --service cellarport`.

Until step 3 is done, Railway's own builder finds `go.mod` at the root and
builds the `decant` CLI instead of cellarport.

**Render** builds from the GitHub repository and deploys each push to
`main` by itself, but only if Render's GitHub App can see the repository.
A service created through the API from the repository's public URL clones
it without the app, and then pushes never reach Render. Nothing fails or
warns: the service just stays on the commit it last built. (cellarport ran
that way from 2026-12-03 to 12-04, deployed by hand each time, until the
app was given access in GitHub: Settings > Applications > Render >
Configure.) After a push, check that Render deployed it by itself:

```sh
make -C cellarport/deploy/render check    # fails unless GitHub's main was deployed by Render itself
make -C cellarport/deploy/render status   # recent deploys and what started them
make -C cellarport/deploy/render deploy   # deploy GitHub's main through the API
```

These need `RENDER_API_KEY` in the deploy file (and `RENDER_SERVICE_NAME`
if the service isn't called cellarport). The
service was created once through Render's API with the settings in
`cellarport/deploy/render/render.yaml` (Docker, free plan, `/readyz`,
`CELLARPORT_THEME=spill`); a Blueprint pointing at that file does the same
from the dashboard. Render passes no build arguments, so the image says
`dev` and the server shows the first seven characters of
`RENDER_GIT_COMMIT` instead. The free plan sleeps when idle, so the first
request after a while can take up to a minute. `render.cellarport.wine` is
a custom domain on the service (a CNAME to `cellarport.onrender.com`); a
workspace without a payment method gets only two custom domains in all.

## exe.dev

A VM runs the server binary under systemd (`cellarport.service`, listening on
`127.0.0.1:8000`, sandboxed). No container is involved.

```sh
make -C cellarport/deploy/exedev VM=cellarport create         # once
make -C cellarport/deploy/exedev VM=cellarport deploy         # THEME=rack optional
make -C cellarport/deploy/exedev VM=cellarport status         # or logs
```

`deploy` cross-compiles for linux/amd64, copies the binary, restarts the
service, and fails unless `/readyz` answers within 10 seconds.

The VM name is `VM=`, or the first label of `EXE_DOMAIN` in the deploy file
(`make -C cellarport/deploy/exedev deploy DEPLOY_FILE=$PWD/secrets/exe`).
If the VM already exists, skip `create` and make it public directly:
`ssh exe.dev share port <vm> 8000`, then `ssh exe.dev share set-public <vm>`.

## After deploying

Run the smoke test, which checks every deployment at both its platform's
own address and its cellarport.wine name (ten sites, listed in
`cellarport/smoke/smoke.go`):

```sh
make -C cellarport smoke                       # every site
make -C cellarport smoke EXPECT=$(git rev-parse --short HEAD)   # and require this version
make -C cellarport smoke SITES=http://localhost:8080             # just these
```

For each site it reports the version served and how many days the
certificate has left (it fails under 14), then checks: `/readyz`; the home
and a pair page (security headers, canonical URL, structured data, the
target preselected); `robots.txt`, `sitemap.xml` and `llms.txt`; the icons,
share image, script, styles and a font; `/detect`; a conversion (download
offered, `no-store`, `noindex`); and that a bad target, a quantity bomb, an
upload over 4 MB and an unknown path are refused. It uploads only the
invented fixtures in `codec/invintory/testdata`. Its own tests run every
check against the handler, and break the handler to see each check fail.

`EXPECT` accepts either form of a commit: `git describe` gives
`v0.1.0-1-g7b5d49b` past a tag, and Render shows only `7b5d49b`. Render
deploys by itself, so it can lag a few minutes behind a push; if it is
still on the old commit, run `make -C cellarport/deploy/render check`.

Then open the page in a browser, convert a file, and download the result.
