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

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	fsthttp.Serve(fsthttp.Adapt(site.New(site.Options{Logger: log, Version: version, MaxBody: site.EdgeMaxBody})))
}
