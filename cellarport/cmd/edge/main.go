//go:build wasip1

// Command edge runs cellarport on Fastly Compute. It serves the same
// handler as cmd/server through fsthttp.Adapt. cellarport needs no stores
// or backends: it reads nothing but the request.
package main

import (
	"log/slog"
	"os"

	"github.com/fastly/compute-sdk-go/fsthttp"

	"github.com/simonwistow/decant/cellarport/site"
)

// version and theme are set at build time with
// -ldflags "-X main.version=… -X main.theme=…". Fastly Compute has no
// environment variables, and a Config Store just for this would be the
// only store cellarport needs, so the theme is chosen when building
// (THEME=rack make -C deploy/fastly deploy).
var (
	version = "dev"
	theme   = ""
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if !site.ValidTheme(theme) {
		theme = "" // a bad build flag falls back to the default rather than serving nothing
	}
	fsthttp.Serve(fsthttp.Adapt(site.New(site.Options{Logger: log, Version: version, MaxBody: site.EdgeMaxBody, Theme: theme})))
}
