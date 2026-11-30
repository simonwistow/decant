# Deploying

Only **cellarport**, the web converter, is deployed. The `decant` library
and CLI are installed with `go install` from the public repository and need
no deployment.

cellarport is live on Fastly Compute at
<https://violently-humorous-seahorse.edgecompute.app>. The configurations
for Fly, exe.dev, Railway, Render and Cloud Run are written but have never
been used against the real platforms.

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

Uploads are limited to 20 MB, or 4 MB on Fastly, where memory per request is
capped. 4 MB is about 30,000 bottles.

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
| Railway | `RAILWAY_TOKEN` (or `railway login`) |
| Render | none: set up in Render's dashboard |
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

**Railway**: run `railway link` from the repository root. In the service
settings, set the config-as-code file to
`cellarport/deploy/railway/railway.json`, then run
`make -C cellarport/deploy/railway deploy`. Set the theme with
`railway variables --set CELLARPORT_THEME=rack`.

**Render**: create a Blueprint in the dashboard with the file path
`cellarport/deploy/render/render.yaml`. It deploys on each push.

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

## After deploying

These checks use the invented test fixtures, never real exports:

```sh
U=https://violently-humorous-seahorse.edgecompute.app
curl -s $U/readyz                                         # ok
curl -sI $U/ | grep -i content-security-policy            # present
curl -s -F to=cellartracker -F files=@codec/invintory/testdata/by-bottle.csv \
  $U/convert | grep -o 'download="[^"]*"'                 # cellartracker-import.csv
```

Then open the page in a browser, convert a file, and download the result.
