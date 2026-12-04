package smoke

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simonwistow/decant/cellarport/site"
)

const fixtures = "../../codec/invintory/testdata"

func runAgainst(t *testing.T, h http.Handler, o Options) Report {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	defer srv.Close()
	o.Client, o.Fixtures = srv.Client(), fixtures
	return Run(context.Background(), srv.URL, o)
}

// Every check passes against the handler as it stands, in both themes.
func TestPassesAgainstTheSite(t *testing.T) {
	for _, theme := range site.Themes() {
		r := runAgainst(t, site.New(site.Options{Version: "abc123", Theme: theme}), Options{Version: "abc123", MinCertDays: 14})
		for _, c := range r.Checks {
			if c.Err != nil {
				t.Errorf("%s: %s: %v", theme, c.Name, c.Err)
			}
		}
		if len(r.Checks) < 14 || r.Version != "abc123" || r.CertDays < 14 {
			t.Errorf("%s: %d checks, version %q, certificate %d days", theme, len(r.Checks), r.Version, r.CertDays)
		}
	}
}

// Each check fails when the site breaks what it checks.
func TestFailsWhenTheSiteBreaks(t *testing.T) {
	good := site.New(site.Options{Version: "abc123"})
	cases := []struct {
		name, check string
		o           Options
		h           http.HandlerFunc
	}{
		{"wrong version", "home page", Options{Version: "def456"}, good.ServeHTTP},
		{"no CSP", "home page", Options{}, func(w http.ResponseWriter, r *http.Request) {
			good.ServeHTTP(stripCSP{w}, r)
		}},
		{"no robots.txt", "robots.txt", Options{}, without("/robots.txt", good)},
		{"no sitemap", "sitemap.xml", Options{}, without("/sitemap.xml", good)},
		{"no llms.txt", "llms.txt", Options{}, without("/llms.txt", good)},
		{"no share image", "icons and share image", Options{}, without("/static/og.png", good)},
		{"no pair page", "pair page", Options{}, without("/cellartracker-to-invintory", good)},
		{"no detect", "detect", Options{}, without("/detect", good)},
		{"convert broken", "convert", Options{}, without("/convert", good)},
		{"not ready", "ready", Options{}, without("/readyz", good)},
		{"certificate expiring", "ready", Options{MinCertDays: 1_000_000}, good.ServeHTTP},
	}
	for _, c := range cases {
		r := runAgainst(t, c.h, c.o)
		for _, got := range r.Checks {
			if got.Name == c.check && got.Err == nil {
				t.Errorf("%s: check %q passed", c.name, c.check)
			}
		}
	}
}

func without(path string, h http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, path) {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	}
}

type stripCSP struct{ http.ResponseWriter }

func (s stripCSP) WriteHeader(code int) {
	s.Header().Del("Content-Security-Policy")
	s.ResponseWriter.WriteHeader(code)
}

func TestSameVersion(t *testing.T) {
	for _, c := range []struct {
		got, want string
		same      bool
	}{
		{"v0.1.0", "v0.1.0", true},
		{"v0.1.0-1-g7b5d49b", "7b5d49b", true}, // git describe, EXPECT a commit
		{"7b5d49b", "v0.1.0-1-g7b5d49b", true}, // Render's commit, EXPECT a describe
		{"v0.1.0-1-g7b5d49b", "v0.1.0-1-g7b5d49b", true},
		{"v0.1.0-1-g7b5d49b", "cbd432e", false},
		{"v0.1.0-1-g7b5d49b", "5d49b", false}, // only a whole commit id
		{"v0.1.0", "7b5d49b", false},
		{"cbd432e", "7b5d49b", false},
		{"v0.1.0-1-g7b5d49b-dirty", "7b5d49b", false},
	} {
		if got := sameVersion(c.got, c.want); got != c.same {
			t.Errorf("sameVersion(%q, %q) = %v, want %v", c.got, c.want, got, c.same)
		}
	}
}
