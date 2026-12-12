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
)

func main() {
	port := env("PORT", "3000")
	dir := env("STAR_MODULES_DIR", "star_modules")
	timeout, err := time.ParseDuration(env("RENDER_TIMEOUT", "30s"))
	if err != nil {
		slog.Error("invalid RENDER_TIMEOUT", "err", err)
		os.Exit(1)
	}

	srv, err := NewServer(dir, PixletRenderer{Bin: env("PIXLET_BIN", "pixlet"), Timeout: timeout})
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
	if info, err := os.Stat("public"); err == nil && info.IsDir() {
		mux.Handle("/", http.FileServer(http.Dir("public")))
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
