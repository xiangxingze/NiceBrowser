package fingerprint

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ValidationIssue represents a single coherence mismatch in a profile's fingerprint config.
type ValidationIssue struct {
	Field    string `json:"field"`
	Severity string `json:"severity"` // error | warning
	Message  string `json:"message"`
}

// ValidationReport summarizes fingerprint coherence checks.
type ValidationReport struct {
	Valid  bool              `json:"valid"`
	Issues []ValidationIssue `json:"issues"`
}

// ValidateCoherence checks OS/platform/UA/WebGL/Geo consistency for a fingerprint JSON payload.
func ValidateCoherence(osTarget, fpJSON, expectedTimezone string) ValidationReport {
	report := ValidationReport{Valid: true, Issues: []ValidationIssue{}}
	trimmed := strings.TrimSpace(fpJSON)
	if trimmed == "" {
		report.Valid = false
		report.Issues = append(report.Issues, ValidationIssue{
			Field:    "fingerprint_json",
			Severity: "error",
			Message:  "fingerprint configuration is empty",
		})
		return report
	}

	var cfg map[string]any
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		report.Valid = false
		report.Issues = append(report.Issues, ValidationIssue{
			Field:    "fingerprint_json",
			Severity: "error",
			Message:  fmt.Sprintf("invalid JSON: %v", err),
		})
		return report
	}

	targetOS := strings.ToLower(strings.TrimSpace(osTarget))
	platform := strings.ToLower(asString(cfg["navigator.platform"]))
	ua := strings.ToLower(asString(cfg["navigator.userAgent"]))
	renderer := strings.ToLower(asString(cfg["webgl:renderer"]))

	switch targetOS {
	case "windows":
		if platform != "" && !strings.Contains(platform, "win") {
			report.add("error", "navigator.platform", fmt.Sprintf("os_target=windows contradicts navigator.platform=%q", platform))
		}
		if ua != "" && (strings.Contains(ua, "macintosh") || strings.Contains(ua, "linux")) {
			report.add("error", "navigator.userAgent", "os_target=windows contradicts macOS/Linux userAgent")
		}
		if strings.Contains(renderer, "apple") {
			report.add("error", "webgl:renderer", "Windows profile cannot use Apple GPU WebGL renderer")
		}
	case "macos":
		if platform != "" && !strings.Contains(platform, "mac") {
			report.add("error", "navigator.platform", fmt.Sprintf("os_target=macos contradicts navigator.platform=%q", platform))
		}
		if ua != "" && strings.Contains(ua, "windows nt") {
			report.add("error", "navigator.userAgent", "os_target=macos contradicts Windows userAgent")
		}
		if strings.Contains(renderer, "direct3d") {
			report.add("error", "webgl:renderer", "macOS profile cannot use Direct3D WebGL renderer")
		}
	case "linux":
		if platform != "" && !strings.Contains(platform, "linux") {
			report.add("error", "navigator.platform", fmt.Sprintf("os_target=linux contradicts navigator.platform=%q", platform))
		}
		if strings.Contains(renderer, "direct3d") || strings.Contains(renderer, "apple") {
			report.add("error", "webgl:renderer", "Linux profile cannot use Direct3D or Apple GPU renderer")
		}
	}

	if expectedTimezone != "" {
		if tz := asString(cfg["timezone"]); tz != "" && !strings.EqualFold(tz, expectedTimezone) {
			report.add("warning", "timezone", fmt.Sprintf("configured timezone %q differs from proxy exit timezone %q", tz, expectedTimezone))
		}
	}

	return report
}

func (r *ValidationReport) add(severity, field, msg string) {
	if severity == "error" {
		r.Valid = false
	}
	r.Issues = append(r.Issues, ValidationIssue{
		Field:    field,
		Severity: severity,
		Message:  msg,
	})
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
