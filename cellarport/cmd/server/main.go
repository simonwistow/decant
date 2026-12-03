// Command server runs cellarport as an ordinary HTTP server, for container
// platforms (Fly, Railway, Render, Cloud Run) and VMs (exe.dev).
//
// It listens on APP_ADDR if set, else on :$PORT (default 8080).
// CELLARPORT_THEME picks the look: spill (the default) or rack. The footer
// shows the version built in, or on Render, which builds the image from the
// repository without build arguments, the commit it deployed
// (RENDER_GIT_COMMIT).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/simonwistow/decant/cellarport/site"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

// versionOf is the version to show: the one built in, else the commit a
// platform says it deployed, shortened as git rev-parse --short does.
func versionOf(built string, getenv func(string) string) string {
	if built != "" && built != "dev" {
		return built
	}
	if c := getenv("RENDER_GIT_COMMIT"); len(c) >= 7 {
		return c[:7]
	}
	return built
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	addr := os.Getenv("APP_ADDR")
	if addr == "" {
		port := os.Getenv("PORT")
		if port == "" {
			port = "8080"
		}
		addr = ":" + port
	}
	version := versionOf(version, os.Getenv)
	theme := os.Getenv("CELLARPORT_THEME")
	if !site.ValidTheme(theme) {
		log.Error("unknown CELLARPORT_THEME", "theme", theme, "themes", site.Themes())
		os.Exit(1)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           site.New(site.Options{Logger: log, Version: version, Theme: theme}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Error("shutdown", "err", err)
		}
	}()
	log.Info("listening", "addr", addr, "version", version, "theme", theme)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}
