package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Renderer turns a module into an image and reads its config schema.
type Renderer interface {
	Render(ctx context.Context, m Module) ([]byte, error)
	Schema(ctx context.Context, m Module) (json.RawMessage, error)
}

// PixletRenderer renders modules by running the pixlet CLI.
type PixletRenderer struct {
	Bin     string        // path to the pixlet binary
	Timeout time.Duration // per-render limit, so a hung app can't stall the display
}

func (p PixletRenderer) Render(ctx context.Context, m Module) ([]byte, error) {
	// Each render gets its own output file, so concurrent requests can't
	// overwrite or delete each other's image.
	out, err := os.CreateTemp("", "render-*.webp")
	if err != nil {
		return nil, fmt.Errorf("creating output file: %w", err)
	}
	outPath := out.Name()
	out.Close()
	defer os.Remove(outPath)

	if p.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.Timeout)
		defer cancel()
	}

	args := []string{"render", m.StarFilePath, "--output", outPath}
	if p.Timeout > 0 {
		// pixlet has a limit of its own, 30 s unless told otherwise. Ours is
		// the one that counts, so its is set a little longer.
		args = append(args, "--timeout", (p.Timeout + 5*time.Second).String())
	}
	args = append(args, m.args...)
	cmd := exec.CommandContext(ctx, p.Bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("it took longer than %s, so it was stopped. The server may be too slow or too busy for this app; RENDER_TIMEOUT sets the limit (%w)", p.Timeout, ctx.Err())
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("pixlet render: %w", ctx.Err())
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("pixlet render: %s", msg)
	}
	slog.Debug("rendered", "module", m.StarFilePath, "took", time.Since(start), "output", strings.TrimSpace(stdout.String()))

	img, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("reading rendered image: %w", err)
	}
	if len(img) == 0 {
		return nil, fmt.Errorf("pixlet produced an empty image")
	}
	return img, nil
}

// Schema returns an app's config schema (the fields its get_schema()
// declares). It starts `pixlet serve` on a free localhost port, reads /api/v1/schema and stops it.
func (p PixletRenderer) Schema(ctx context.Context, m Module) (json.RawMessage, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Bin, "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--watch=false", m.StarFilePath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { cancel(); cmd.Wait() }()

	url := fmt.Sprintf("http://127.0.0.1:%d/api/v1/schema", port)
	client := &http.Client{Timeout: 5 * time.Second}
	for {
		resp, err := client.Get(url)
		if err == nil {
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && rerr == nil && json.Valid(body) {
				return body, nil
			}
			return nil, fmt.Errorf("pixlet serve: schema returned %s", resp.Status)
		}
		select {
		case <-ctx.Done():
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = ctx.Err().Error()
			}
			return nil, fmt.Errorf("pixlet serve: %s", msg)
		case <-time.After(150 * time.Millisecond):
		}
	}
}
