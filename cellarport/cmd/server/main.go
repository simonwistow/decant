// Command server runs cellarport as an ordinary HTTP server, for container
// platforms (Fly, Railway, Render, Cloud Run) and VMs (exe.dev).
//
// It listens on APP_ADDR if set, else on :$PORT (default 8080).
// CELLARPORT_THEME picks the look: spill (the default) or rack.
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
		srv.Shutdown(shutdown)
	}()
	log.Info("listening", "addr", addr, "version", version, "theme", theme)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}
