// buildui bundles the TypeScript in ./ui with esbuild, takes the CSS that Tailwind compiled
// (ui/.cache/app.css; scripts/build.ps1 runs Tailwind first) and writes a
// self-contained document for each window (inline script and style, CSP hashes computed) to
// internal/ui/dist, which the Go host embeds.
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "buildui:", err)
		os.Exit(1)
	}
}

func bundle(opts api.BuildOptions) (string, error) {
	opts.Write = false
	opts.Bundle = true
	opts.MinifyWhitespace = true
	opts.MinifyIdentifiers = true
	opts.MinifySyntax = true
	opts.LogLevel = api.LogLevelWarning
	res := api.Build(opts)
	if len(res.Errors) > 0 {
		var sb strings.Builder
		for _, m := range res.Errors {
			sb.WriteString(m.Text)
			sb.WriteString("\n")
		}
		return "", fmt.Errorf("%s", sb.String())
	}
	if len(res.OutputFiles) != 1 {
		return "", fmt.Errorf("expected 1 output file, got %d", len(res.OutputFiles))
	}
	return string(res.OutputFiles[0].Contents), nil
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

func run() error {
	// Tailwind already produced minified plain CSS; it is inlined as it is.
	cssBytes, err := os.ReadFile(filepath.Join("ui", ".cache", "app.css"))
	if err != nil {
		return fmt.Errorf("compiled CSS not found (%v); run scripts/build.ps1, or `npm run build:css` first", err)
	}
	// Each window is one self-contained document.
	for _, p := range []struct{ entry, template, out string }{
		{"ui/src/app.ts", "ui/index.html", "index.html"},
		{"ui/src/live.ts", "ui/live.html", "live.html"},
	} {
		if err := page(p.entry, p.template, p.out, string(cssBytes)); err != nil {
			return fmt.Errorf("%s: %w", p.out, err)
		}
	}
	return nil
}

func page(entry, template, out, css string) error {
	js, err := bundle(api.BuildOptions{
		EntryPoints: []string{entry},
		Format:      api.FormatIIFE,
		Target:      api.ES2022,
		Outfile:     "app.js",
	})
	if err != nil {
		return err
	}
	tpl, err := os.ReadFile(template)
	if err != nil {
		return err
	}
	// "</script" or "</style" inside inline content would end the element early.
	if strings.Contains(strings.ToLower(js), "</script") || strings.Contains(strings.ToLower(css), "</style") {
		return fmt.Errorf("bundle contains a closing tag sequence; cannot inline safely")
	}
	html := string(tpl)
	html = strings.ReplaceAll(html, "{{SCRIPT_HASH}}", hash(js))
	html = strings.ReplaceAll(html, "{{STYLE_HASH}}", hash(css))
	html = strings.ReplaceAll(html, "{{CSS}}", css)
	html = strings.ReplaceAll(html, "{{JS}}", js)

	dst := filepath.Join("internal", "ui", "dist", out)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dst, []byte(html), 0o644); err != nil {
		return err
	}
	fmt.Printf("buildui: wrote %s (%d bytes; js %d, css %d)\n", dst, len(html), len(js), len(css))
	return nil
}
