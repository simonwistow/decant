// Command smoke checks deployed cellarport sites from outside, as visitors
// and crawlers see them. With no arguments it checks every deployment by
// its platform's own address and by its cellarport.wine name (smoke.Sites);
// given URLs, it checks those instead.
//
//	go run ./cmd/smoke                      # every site
//	go run ./cmd/smoke -version 64672a2     # and require that version
//	go run ./cmd/smoke http://localhost:8080
//
// It exits 1 if any check fails. Uploads are the invented test fixtures.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sync"

	"github.com/simonwistow/decant/cellarport/smoke"
)

func main() {
	var o smoke.Options
	flag.StringVar(&o.Fixtures, "fixtures", "../codec/invintory/testdata", "directory of InVintory's invented test exports")
	flag.StringVar(&o.Version, "version", "", "version every site must serve (default: report it only)")
	flag.IntVar(&o.MinCertDays, "min-cert-days", 14, "fail a certificate that expires sooner")
	flag.Parse()

	sites := smoke.Sites
	if flag.NArg() > 0 {
		sites = nil
		for _, u := range flag.Args() {
			sites = append(sites, smoke.Site{Name: u, URL: u})
		}
	}
	reports := make([]smoke.Report, len(sites))
	var wg sync.WaitGroup
	for i, s := range sites {
		wg.Go(func() { reports[i] = smoke.Run(context.Background(), s.URL, o) })
	}
	wg.Wait()

	failed := 0
	for i, s := range sites {
		r := reports[i]
		cert := ""
		if r.CertDays >= 0 {
			cert = fmt.Sprintf(", certificate %d days", r.CertDays)
		}
		version := r.Version
		if version == "" {
			version = "?"
		}
		status := "ok"
		if n := r.Failed(); n > 0 {
			status = fmt.Sprintf("%d of %d checks FAILED", n, len(r.Checks))
			failed++
		}
		fmt.Printf("%-17s %s  version %s%s: %s\n", s.Name, s.URL, version, cert, status)
		for _, c := range r.Checks {
			if c.Err != nil {
				fmt.Printf("    %-25s %v\n", c.Name, c.Err)
			}
		}
	}
	fmt.Printf("%d of %d sites passed every check\n", len(sites)-failed, len(sites))
	if failed > 0 {
		os.Exit(1)
	}
}
