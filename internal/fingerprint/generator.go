package fingerprint

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/geoip"
)

// Config represents a stable per-profile CAMOU_CONFIG payload.
type Config map[string]any

// Generator builds and validates coherent browser fingerprint payloads.
type Generator struct {
	FPGeneratorCmd string
}

// NewGenerator constructs a fingerprint generator optionally delegating to fp-generator CLI.
func NewGenerator(fpGeneratorCmd string) *Generator {
	return &Generator{FPGeneratorCmd: fpGeneratorCmd}
}

// Generate creates a coherent fingerprint JSON string for the target OS and optional GeoIP location.
func (g *Generator) Generate(ctx context.Context, osTarget string, loc *geoip.Location) (string, error) {
	if g.FPGeneratorCmd != "" {
		if raw, err := g.invokeExternalCLI(ctx, osTarget, loc); err == nil && json.Valid([]byte(raw)) {
			return raw, nil
		}
	}

	cfg := buildDefaultConfig(osTarget, loc)
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// ApplyGeoAlignment merges exit-IP geolocation settings into an existing fingerprint JSON payload
// without mutating persistent hardware/canvas seeds.
func ApplyGeoAlignment(fingerprintJSON string, loc *geoip.Location) (string, error) {
	if loc == nil {
		return fingerprintJSON, nil
	}
	cfg := Config{}
	if strings.TrimSpace(fingerprintJSON) != "" {
		if err := json.Unmarshal([]byte(fingerprintJSON), &cfg); err != nil {
			return "", fmt.Errorf("parse fingerprint json: %w", err)
		}
	}
	cfg["timezone"] = loc.Timezone
	if len(loc.Languages) > 0 {
		cfg["locale:language"] = loc.Languages[0]
	}
	cfg["geolocation:latitude"] = loc.Latitude
	cfg["geolocation:longitude"] = loc.Longitude

	out, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (g *Generator) invokeExternalCLI(ctx context.Context, osTarget string, loc *geoip.Location) (string, error) {
	parts := strings.Fields(g.FPGeneratorCmd)
	if len(parts) == 0 {
		return "", fmt.Errorf("empty fp-generator command")
	}
	args := append(parts[1:], "generate", "--os", osTarget)
	if loc != nil && loc.Timezone != "" {
		args = append(args, "--timezone", loc.Timezone)
	}

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, parts[0], args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("fp-generator failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func buildDefaultConfig(osTarget string, loc *geoip.Location) Config {
	platform := "Win32"
	switch strings.ToLower(osTarget) {
	case "macos":
		platform = "MacIntel"
	case "linux":
		platform = "Linux x86_64"
	}

	cfg := Config{
		"navigator.platform":            platform,
		"navigator.hardwareConcurrency": 8,
		"screen.width":                  1920,
		"screen.height":                 1080,
		"window.devicePixelRatio":       1,
		"webrtc:ipv4":                   "0.0.0.0",
	}
	if loc != nil {
		cfg["timezone"] = loc.Timezone
		cfg["geolocation:latitude"] = loc.Latitude
		cfg["geolocation:longitude"] = loc.Longitude
		if len(loc.Languages) > 0 {
			cfg["locale:language"] = loc.Languages[0]
		}
	}
	return cfg
}
