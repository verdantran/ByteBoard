// Command matrix-api renders pixlet (.star) apps to WebP images for an LED
// matrix display, cycling through every app in star_modules.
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
	_ "time/tzdata" // routines and quiet hours need TZ to resolve even without system zone files
)

func main() {
	port := env("PORT", "3000")
	dir := env("STAR_MODULES_DIR", "star_modules")
	timeout, err := time.ParseDuration(env("RENDER_TIMEOUT", "30s"))
	if err != nil {
		slog.Error("invalid RENDER_TIMEOUT", "err", err)
		os.Exit(1)
	}

	opts := []Option{WithRenderTimeout(timeout)}
	if dataDir := env("DATA_DIR", "data"); dataDir != "off" {
		if store, err := OpenStore(dataDir); err != nil {
			slog.Warn("data directory unavailable: saving config and adding apps are disabled", "dir", dataDir, "err", err)
		} else {
			opts = append(opts, WithStore(store), WithGitHub(NewGitHub(os.Getenv("GITHUB_TOKEN"))))
		}
	}

	srv, err := NewServer(dir, PixletRenderer{Bin: env("PIXLET_BIN", "pixlet"), Timeout: timeout}, opts...)
	if err != nil {
		slog.Error("starting", "err", err)
		os.Exit(1)
	}

	auth := NewAuth(os.Getenv("ADMIN_PASSWORD"))
	if !auth.Enabled() {
		slog.Warn("ADMIN_PASSWORD not set: rescan, config and other admin endpoints are disabled")
	}

	mux := http.NewServeMux()
	mux.Handle("/api/", srv.Routes(auth))
	if info, err := os.Stat(publicDir); err == nil && info.IsDir() {
		mux.Handle("/", dashboardHeaders(http.FileServer(http.Dir(publicDir))))
	}

	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("listening", "addr", "http://localhost:"+port)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server stopped", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	httpSrv.Shutdown(shutdownCtx)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

const publicDir = "public"

// dashboardCSP keeps the dashboard to its own scripts. Fonts come from Google
// Fonts, and Add apps shows screenshots straight from GitHub.
const dashboardCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src https://fonts.gstatic.com; img-src 'self' data: blob: https://raw.githubusercontent.com; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func dashboardHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", dashboardCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
