package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type leaseEntry struct {
	ProfileID string    `json:"profile_id"`
	NodeID    string    `json:"node_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type nodeInfo struct {
	NodeID         string    `json:"node_id"`
	ListenAddr     string    `json:"listen_addr"`
	ActiveSessions int       `json:"active_sessions"`
	LastSeen       time.Time `json:"last_seen"`
}

type memberInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Role      string    `json:"role"` // owner | admin | operator | viewer
	CreatedAt time.Time `json:"created_at"`
}

// centralServer implements Phase 2 team coordination, RBAC, node registry,
// distributed profile lease locks, and encrypted snapshot blob storage.
type centralServer struct {
	mu      sync.Mutex
	db      *sql.DB
	blobDir string
	leases  map[string]leaseEntry
	nodes   map[string]nodeInfo
	tokens  map[string]memberInfo
}

func main() {
	addr := envOr("NB_SERVER_LISTEN", "0.0.0.0:8080")
	dataDir := envOr("NB_SERVER_DATA_DIR", "./data/server")
	adminToken := envOr("NB_SERVER_ADMIN_TOKEN", "dev-owner-token")

	if err := os.MkdirAll(filepath.Join(dataDir, "snapshots"), 0o755); err != nil {
		log.Fatalf("create server data dir: %v", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dataDir, "server.db"))
	if err != nil {
		log.Fatalf("open server sqlite: %v", err)
	}
	defer db.Close()

	if err := migrateServerDB(db); err != nil {
		log.Fatalf("migrate server db: %v", err)
	}

	srv := &centralServer{
		db:      db,
		blobDir: filepath.Join(dataDir, "snapshots"),
		leases:  make(map[string]leaseEntry),
		nodes:   make(map[string]nodeInfo),
		tokens: map[string]memberInfo{
			adminToken: {ID: "owner-1", Name: "Owner", Role: "owner", CreatedAt: time.Now().UTC()},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": "nicebrowser-server",
			"version": "2.0.0",
			"time":    time.Now().UTC(),
		})
	})

	// Node heartbeat & inspection
	mux.HandleFunc("POST /api/v1/nodes/heartbeat", srv.requireRole("operator", srv.handleHeartbeat))
	mux.HandleFunc("GET /api/v1/nodes", srv.requireRole("viewer", srv.handleListNodes))

	// Distributed lease locks (prevent concurrent browser sessions on the same profile)
	mux.HandleFunc("POST /api/v1/leases/{profileId}/acquire", srv.requireRole("operator", srv.handleAcquireLease))
	mux.HandleFunc("POST /api/v1/leases/{profileId}/release", srv.requireRole("operator", srv.handleReleaseLease))

	// Zero-knowledge encrypted snapshot blob sync
	mux.HandleFunc("POST /api/v1/sync/profiles/{profileId}/snapshot", srv.requireRole("operator", srv.handleUploadSnapshot))
	mux.HandleFunc("GET /api/v1/sync/profiles/{profileId}/snapshot", srv.requireRole("operator", srv.handleDownloadSnapshot))

	// Team RBAC & Audit
	mux.HandleFunc("GET /api/v1/members", srv.requireRole("admin", srv.handleListMembers))
	mux.HandleFunc("POST /api/v1/members", srv.requireRole("owner", srv.handleCreateMember))
	mux.HandleFunc("GET /api/v1/audit/logs", srv.requireRole("admin", srv.handleListAudit))

	log.Printf("nicebrowser-server listening on http://%s (data=%s)", addr, dataDir)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func migrateServerDB(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS members (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	role TEXT NOT NULL,
	token TEXT NOT NULL UNIQUE,
	created_at DATETIME NOT NULL
);
CREATE TABLE IF NOT EXISTS cloud_snapshots (
	profile_id TEXT PRIMARY KEY,
	file_path TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	uploaded_by TEXT NOT NULL,
	updated_at DATETIME NOT NULL
);
CREATE TABLE IF NOT EXISTS server_audit (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp DATETIME NOT NULL,
	actor_id TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	result TEXT NOT NULL
);`)
	return err
}

func roleRank(role string) int {
	switch role {
	case "owner":
		return 4
	case "admin":
		return 3
	case "operator":
		return 2
	case "viewer":
		return 1
	default:
		return 0
	}
}

func (c *centralServer) requireRole(minRole string, next func(http.ResponseWriter, *http.Request, memberInfo)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token := strings.TrimPrefix(auth, "Bearer ")
		if token == "" || token == auth {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing bearer token"})
			return
		}
		actor, ok := c.lookupActor(token)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
			return
		}
		if roleRank(actor.Role) < roleRank(minRole) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "insufficient permissions"})
			return
		}
		next(w, r, actor)
	}
}

func (c *centralServer) lookupActor(token string) (memberInfo, bool) {
	if m, ok := c.tokens[token]; ok {
		return m, true
	}
	var m memberInfo
	err := c.db.QueryRow(`SELECT id, name, role, created_at FROM members WHERE token = ?`, token).
		Scan(&m.ID, &m.Name, &m.Role, &m.CreatedAt)
	if err != nil {
		return memberInfo{}, false
	}
	return m, true
}

func (c *centralServer) handleHeartbeat(w http.ResponseWriter, r *http.Request, actor memberInfo) {
	var req nodeInfo
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.NodeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "node_id required"})
		return
	}
	req.LastSeen = time.Now().UTC()

	c.mu.Lock()
	c.nodes[req.NodeID] = req
	c.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "actor": actor.ID})
}

func (c *centralServer) handleListNodes(w http.ResponseWriter, r *http.Request, _ memberInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]nodeInfo, 0, len(c.nodes))
	for _, n := range c.nodes {
		out = append(out, n)
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *centralServer) handleAcquireLease(w http.ResponseWriter, r *http.Request, actor memberInfo) {
	profileID := r.PathValue("profileId")
	var req struct {
		NodeID     string `json:"node_id"`
		TTLSeconds int    `json:"ttl_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.NodeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "node_id required"})
		return
	}
	if req.TTLSeconds <= 0 {
		req.TTLSeconds = 60
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().UTC()
	if cur, exists := c.leases[profileID]; exists && cur.ExpiresAt.After(now) && cur.NodeID != req.NodeID {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "profile locked by another node",
			"lease": cur,
		})
		return
	}

	entry := leaseEntry{
		ProfileID: profileID,
		NodeID:    req.NodeID,
		ExpiresAt: now.Add(time.Duration(req.TTLSeconds) * time.Second),
	}
	c.leases[profileID] = entry
	c.recordAudit(actor.ID, "lease.acquire", profileID, "ok")
	writeJSON(w, http.StatusOK, entry)
}

func (c *centralServer) handleReleaseLease(w http.ResponseWriter, r *http.Request, actor memberInfo) {
	profileID := r.PathValue("profileId")
	var req struct {
		NodeID string `json:"node_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	c.mu.Lock()
	defer c.mu.Unlock()
	if cur, exists := c.leases[profileID]; exists && (req.NodeID == "" || cur.NodeID == req.NodeID) {
		delete(c.leases, profileID)
	}
	c.recordAudit(actor.ID, "lease.release", profileID, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile_id": profileID})
}

func (c *centralServer) handleUploadSnapshot(w http.ResponseWriter, r *http.Request, actor memberInfo) {
	profileID := filepath.Base(r.PathValue("profileId"))
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256*1024*1024))
	if err != nil || len(raw) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty snapshot blob"})
		return
	}
	dest := filepath.Join(c.blobDir, profileID+".nbp")
	if err := os.WriteFile(dest, raw, 0o600); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sum := sha256.Sum256(raw)
	sumHex := hex.EncodeToString(sum[:])

	_, err = c.db.Exec(`
		INSERT INTO cloud_snapshots (profile_id, file_path, size_bytes, sha256, uploaded_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(profile_id) DO UPDATE SET
			file_path = excluded.file_path,
			size_bytes = excluded.size_bytes,
			sha256 = excluded.sha256,
			uploaded_by = excluded.uploaded_by,
			updated_at = excluded.updated_at`,
		profileID, dest, len(raw), sumHex, actor.ID, time.Now().UTC(),
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.recordAudit(actor.ID, "snapshot.upload", profileID, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sha256": sumHex, "size_bytes": len(raw)})
}

func (c *centralServer) handleDownloadSnapshot(w http.ResponseWriter, r *http.Request, actor memberInfo) {
	profileID := filepath.Base(r.PathValue("profileId"))
	var path string
	err := c.db.QueryRow(`SELECT file_path FROM cloud_snapshots WHERE profile_id = ?`, profileID).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "remote snapshot not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.recordAudit(actor.ID, "snapshot.download", profileID, "ok")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (c *centralServer) handleListMembers(w http.ResponseWriter, r *http.Request, _ memberInfo) {
	rows, err := c.db.Query(`SELECT id, name, role, created_at FROM members ORDER BY created_at DESC`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	out := []memberInfo{}
	for rows.Next() {
		var m memberInfo
		if err := rows.Scan(&m.ID, &m.Name, &m.Role, &m.CreatedAt); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *centralServer) handleCreateMember(w http.ResponseWriter, r *http.Request, actor memberInfo) {
	var req struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Role  string `json:"role"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" || req.Token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and token required"})
		return
	}
	if roleRank(req.Role) == 0 {
		req.Role = "operator"
	}
	if req.ID == "" {
		req.ID = "member-" + time.Now().UTC().Format("20060102150405")
	}
	now := time.Now().UTC()
	_, err := c.db.Exec(`INSERT INTO members (id, name, role, token, created_at) VALUES (?, ?, ?, ?, ?)`,
		req.ID, req.Name, req.Role, req.Token, now)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	c.recordAudit(actor.ID, "member.create", req.ID+":"+req.Role, "ok")
	writeJSON(w, http.StatusCreated, memberInfo{ID: req.ID, Name: req.Name, Role: req.Role, CreatedAt: now})
}

func (c *centralServer) handleListAudit(w http.ResponseWriter, r *http.Request, _ memberInfo) {
	rows, err := c.db.Query(`SELECT id, timestamp, actor_id, action, target, result FROM server_audit ORDER BY id DESC LIMIT 200`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	var list []map[string]any
	for rows.Next() {
		var id int64
		var ts time.Time
		var actor, action, target, res string
		if err := rows.Scan(&id, &ts, &actor, &action, &target, &res); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "timestamp": ts, "actor_id": actor, "action": action, "target": target, "result": res,
		})
	}
	writeJSON(w, http.StatusOK, list)
}

func (c *centralServer) recordAudit(actor, action, target, result string) {
	_, _ = c.db.Exec(`INSERT INTO server_audit (timestamp, actor_id, action, target, result) VALUES (?, ?, ?, ?, ?)`,
		time.Now().UTC(), actor, action, target, result)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
