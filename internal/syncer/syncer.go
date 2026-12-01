package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/core"
)

// ActionCommand describes a synchronized action dispatched to multiple active browser sessions.
type ActionCommand struct {
	Type string `json:"type"` // navigate | reload | eval
	URL  string `json:"url,omitempty"`
	JS   string `json:"js,omitempty"`
}

// TargetResult records the outcome of applying a synchronized command to a single session.
type TargetResult struct {
	SessionID string `json:"session_id"`
	ProfileID string `json:"profile_id"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

// Broadcast dispatches a synchronized action across multiple running sessions' debug HTTP endpoints.
func Broadcast(ctx context.Context, sessions []core.Session, cmd ActionCommand) []TargetResult {
	results := make([]TargetResult, len(sessions))
	client := &http.Client{Timeout: 8 * time.Second}

	for i, sess := range sessions {
		res := TargetResult{
			SessionID: sess.ID,
			ProfileID: sess.ProfileID,
		}
		if sess.DebugPort <= 0 {
			res.Error = "session has no debug port"
			results[i] = res
			continue
		}

		switch strings.ToLower(cmd.Type) {
		case "navigate":
			if cmd.URL == "" {
				res.Error = "url is required for navigate action"
			} else if err := openTabOverDevToolsHTTP(ctx, client, sess.DebugPort, cmd.URL); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		case "ping":
			if err := checkDebugHTTP(ctx, client, sess.DebugPort); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
			}
		default:
			res.Error = fmt.Sprintf("unsupported syncer command: %s", cmd.Type)
		}
		results[i] = res
	}
	return results
}

func checkDebugHTTP(ctx context.Context, client *http.Client, port int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/json/version", port), nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("debug endpoint returned %s", resp.Status)
	}
	return nil
}

func openTabOverDevToolsHTTP(ctx context.Context, client *http.Client, port int, targetURL string) error {
	// Standard DevTools HTTP PUT /json/new?<url> works across Chromium and Firefox remote debugging protocols.
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/new?%s", port, targetURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(nil))
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		return fmt.Errorf("open tab failed (%s): %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	return nil
}
