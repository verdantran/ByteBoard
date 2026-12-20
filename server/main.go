// Command matrix-api renders pixlet (.star) apps to WebP images for an LED
// matrix display, cycling through every app in star_modules.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // routines and quiet hours need TZ to resolve even without system zone files
)

const (
	// The shortest time between renders through /api/apps/execute, which
	// needs no sign-in. Unpaired matrices ask about every 10 s.
	executeGap = 2 * time.Second
	// How long a client may take to send a request, and how long a
	// connection may sit unused, so slow or silent clients don't pile up.
	// Neither limits how long a reply may take: device events are held open.
	readTimeout = 30 * time.Second
	idleTimeout = 2 * time.Minute
)

func main() {
	port := env("PORT", "3000")
	dir := env("STAR_MODULES_DIR", "star_modules")
	timeout, err := time.ParseDuration(env("RENDER_TIMEOUT", "30s"))
	if err != nil {
		slog.Error("invalid RENDER_TIMEOUT", "err", err)
		os.Exit(1)
	}

	tlsPort := env("TLS_PORT", "3443")
	opts := []Option{WithRenderTimeout(timeout), WithFirmwareRepo(env("FIRMWARE_REPO", defaultFirmwareRepo)), WithExecuteGap(executeGap), WithDeviceAllowHTTP(os.Getenv("DEVICE_ALLOW_HTTP") == "1")}
	var tlsCert *tls.Certificate
	if dataDir := env("DATA_DIR", "data"); dataDir != "off" {
		if store, err := OpenStore(dataDir); err != nil {
			slog.Warn("data directory unavailable: saving config and adding apps are disabled", "dir", dataDir, "err", err)
		} else {
			opts = append(opts, WithStore(store), WithGitHub(NewGitHub(os.Getenv("GITHUB_TOKEN"))))
			if tlsPort != "off" {
				// The certificate lives in the data folder, so it survives
				// restarts and devices that pinned it keep working.
				if cert, certPEM, err := store.LoadOrCreateTLS(); err != nil {
					slog.Warn("HTTPS disabled: could not load or create the certificate", "err", err)
				} else {
					tlsCert = &cert
					info := tlsInfo(tlsPort, cert, certPEM)
					opts = append(opts, WithTLS(info))
					slog.Info("TLS certificate", "sha256", info.Fingerprint)
				}
			}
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
		mux.Handle("/", dashboardHeaders(dashboard(publicDir)))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Requests see shutdown through their context, so held device event
	// requests end at once instead of delaying it.
	base := func(net.Listener) context.Context { return ctx }

	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		BaseContext:       base,
	}
	// HTTPS serves the same API and dashboard. Paired devices must use it;
	// plain HTTP stays for the dashboard and for firmware that predates it.
	var tlsSrv *http.Server
	if tlsCert != nil {
		tlsSrv = &http.Server{
			Addr:              ":" + tlsPort,
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       readTimeout,
			IdleTimeout:       idleTimeout,
			BaseContext:       base,
			TLSConfig:         &tls.Config{Certificates: []tls.Certificate{*tlsCert}, MinVersion: tls.VersionTLS12},
		}
	}

	go srv.WatchReleases(ctx)
	go srv.WatchAutoInstall(ctx)

	// Apps that failed are tried again now and then (see retryDelay).
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				srv.RetryFailed(ctx)
			}
		}
	}()

	go func() {
		slog.Info("listening", "addr", "http://localhost:"+port)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server stopped", "err", err)
			os.Exit(1)
		}
	}()

	if tlsSrv != nil {
		go func() {
			slog.Info("listening", "addr", "https://localhost:"+tlsPort)
			if err := tlsSrv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("HTTPS server stopped", "err", err)
				os.Exit(1)
			}
		}()
	}

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	httpSrv.Shutdown(shutdownCtx)
	if tlsSrv != nil {
		tlsSrv.Shutdown(shutdownCtx)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

const publicDir = "public"

// dashboardCSP keeps the dashboard to its own scripts, styles and fonts. Add
// apps shows screenshots straight from GitHub.
const dashboardCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"font-src 'self'; img-src 'self' data: blob: https://raw.githubusercontent.com; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// dashboardPages are the dashboard's addresses. It is a single-page app, so
// each one is answered with index.html and the page's script shows the rest.
var dashboardPages = map[string]bool{"/library": true, "/app": true, "/add": true, "/settings": true, "/login": true, "/react": true}

// dashboard serves the built dashboard from dir: its files, index.html for
// its page addresses, and a redirect from the addresses it had before it was
// a single-page app (/add.html).
func dashboard(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if page := strings.TrimSuffix(p, ".html"); page != p && (dashboardPages[page] || page == "/index") {
			if page == "/index" {
				page = "/"
			}
			if r.URL.RawQuery != "" {
				page += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, page, http.StatusMovedPermanently)
			return
		}
		if dashboardPages[p] {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		// Built files under /assets/ carry a hash of their contents in their name.
		if strings.HasPrefix(p, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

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
