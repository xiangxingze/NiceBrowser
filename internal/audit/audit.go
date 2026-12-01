package audit

import (
	"regexp"
	"strings"
)

var secretPattern = regexp.MustCompile(`(?i)(password|passwd|secret|token|cookie|2fa|auth)=([^&\s]+)`)

// MaskSecrets redacts sensitive credentials from audit details and logs.
func MaskSecrets(input string) string {
	if input == "" {
		return ""
	}
	masked := secretPattern.ReplaceAllString(input, "$1=***")
	if strings.Contains(masked, "://") && strings.Contains(masked, "@") {
		// Mask user:pass@ in URLs such as socks5://user:pass@host:port
		atIdx := strings.Index(masked, "@")
		schemeIdx := strings.Index(masked, "://")
		if schemeIdx != -1 && atIdx > schemeIdx+3 {
			masked = masked[:schemeIdx+3] + "***:***" + masked[atIdx:]
		}
	}
	return masked
}
