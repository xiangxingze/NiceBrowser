package api

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// AuthMiddleware enforces Bearer token authentication when an agentToken is configured,
// and restricts browser cross-origin access to local WebView/dev origins.
func AuthMiddleware(agentToken string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && isAllowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// Allow unauthenticated health probes and the zero-external-network local probe page.
		if r.URL.Path == "/api/v1/health" || r.URL.Path == "/probe" {
			next.ServeHTTP(w, r)
			return
		}

		if agentToken != "" {
			auth := r.Header.Get("Authorization")
			const prefix = "Bearer "
			if !strings.HasPrefix(auth, prefix) {
				writeError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}
			given := strings.TrimPrefix(auth, prefix)
			if subtle.ConstantTimeCompare([]byte(given), []byte(agentToken)) != 1 {
				writeError(w, http.StatusUnauthorized, "invalid bearer token")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(origin string) bool {
	return strings.HasPrefix(origin, "http://127.0.0.1:") ||
		strings.HasPrefix(origin, "http://localhost:") ||
		strings.HasPrefix(origin, "tauri://") ||
		strings.HasPrefix(origin, "https://tauri.localhost") ||
		strings.HasPrefix(origin, "http://tauri.localhost")
}
