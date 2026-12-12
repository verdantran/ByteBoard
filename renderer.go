package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Renderer turns a module into an image.
type Renderer interface {
	Render(ctx context.Context, m Module) ([]byte, error)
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

	args := append([]string{"render", m.StarFilePath, "--output", outPath}, m.args...)
	cmd := exec.CommandContext(ctx, p.Bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	if err := cmd.Run(); err != nil {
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
