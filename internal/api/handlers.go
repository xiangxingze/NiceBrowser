package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nicebrowser/fingerprint-browser/internal/config"
	"github.com/nicebrowser/fingerprint-browser/internal/core"
	"github.com/nicebrowser/fingerprint-browser/internal/fingerprint"
	"github.com/nicebrowser/fingerprint-browser/internal/kernel"
	"github.com/nicebrowser/fingerprint-browser/internal/proxygw"
	"github.com/nicebrowser/fingerprint-browser/internal/storage"
	"github.com/nicebrowser/fingerprint-browser/internal/syncer"
)

// Server wires HTTP routes for nicebrowser-agent.
type Server struct {
	cfg        *config.Config
	store      *storage.Store
	cipher     *storage.Cipher
	supervisor *kernel.Supervisor
	fpGen      *fingerprint.Generator
	events     *EventHub
}

// NewServer constructs the Agent API handler set.
func NewServer(
	cfg *config.Config,
	store *storage.Store,
	cipher *storage.Cipher,
	supervisor *kernel.Supervisor,
	fpGen *fingerprint.Generator,
	events *EventHub,
) http.Handler {
	s := &Server{
		cfg:        cfg,
		store:      store,
		cipher:     cipher,
		supervisor: supervisor,
		fpGen:      fpGen,
		events:     events,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /probe", s.handleProbePage)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/kernel/status", s.handleKernelStatus)
	mux.HandleFunc("POST /api/v1/kernel/install", s.handleInstallKernel)

	mux.HandleFunc("GET /api/v1/profiles", s.handleListProfiles)
	mux.HandleFunc("POST /api/v1/profiles", s.handleCreateProfile)
	mux.HandleFunc("POST /api/v1/profiles/import", s.handleImportProfile)
	mux.HandleFunc("GET /api/v1/profiles/{id}", s.handleGetProfile)
	mux.HandleFunc("PATCH /api/v1/profiles/{id}", s.handleUpdateProfile)
	mux.HandleFunc("DELETE /api/v1/profiles/{id}", s.handleDeleteProfile)
	mux.HandleFunc("POST /api/v1/profiles/{id}/clone", s.handleCloneProfile)
	mux.HandleFunc("GET /api/v1/profiles/{id}/export", s.handleExportProfile)
	mux.HandleFunc("POST /api/v1/profiles/{id}/start", s.handleStartProfile)
	mux.HandleFunc("POST /api/v1/profiles/{id}/stop", s.handleStopProfile)

	mux.HandleFunc("POST /api/v1/profiles/{id}/fingerprint/validate", s.handleValidateFingerprint)
	mux.HandleFunc("POST /api/v1/profiles/{id}/fingerprint/regenerate", s.handleRegenerateFingerprint)

	mux.HandleFunc("POST /api/v1/profiles/{id}/cookies/import", s.handleImportCookies)
	mux.HandleFunc("GET /api/v1/profiles/{id}/cookies/export", s.handleExportCookies)

	mux.HandleFunc("GET /api/v1/profiles/{id}/snapshots", s.handleListSnapshots)
	mux.HandleFunc("POST /api/v1/profiles/{id}/snapshots", s.handleCreateSnapshot)
	mux.HandleFunc("POST /api/v1/profiles/{id}/snapshots/{snapId}/restore", s.handleRestoreSnapshot)

	mux.HandleFunc("POST /api/v1/cloud/push/{id}", s.handleCloudPush)
	mux.HandleFunc("POST /api/v1/cloud/pull/{id}", s.handleCloudPull)

	mux.HandleFunc("GET /api/v1/proxies", s.handleListProxies)
	mux.HandleFunc("POST /api/v1/proxies", s.handleCreateProxy)
	mux.HandleFunc("PATCH /api/v1/proxies/{id}", s.handleUpdateProxy)
	mux.HandleFunc("DELETE /api/v1/proxies/{id}", s.handleDeleteProxy)
	mux.HandleFunc("POST /api/v1/proxies/check", s.handleCheckProxy)
	mux.HandleFunc("GET /api/v1/proxies/stats", s.handleProxyStats)

	mux.HandleFunc("GET /api/v1/sessions", s.handleListSessions)
	mux.HandleFunc("POST /api/v1/syncer/broadcast", s.handleSyncerBroadcast)
	mux.HandleFunc("GET /api/v1/audit/logs", s.handleListAuditLogs)
	mux.Handle("GET /api/v1/events", events)

	return AuthMiddleware(cfg.AgentToken, mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"version":    "2.0.0",
		"node_id":    s.cfg.NodeID,
		"cloud_sync": s.cfg.ServerURL != "",
		"time":       time.Now().UTC(),
	})
}

func (s *Server) handleKernelStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.supervisor.KernelStatuses())
}

func (s *Server) handleInstallKernel(w http.ResponseWriter, r *http.Request) {
	var req kernel.InstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	st, err := kernel.InstallCamoufox(r.Context(), s.cfg.CamoufoxDir, req, func(stage string, pct int) {
		s.events.Publish("kernel.install.progress", map[string]any{
			"engine":  "camoufox",
			"stage":   stage,
			"percent": pct,
		})
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID: "local-user",
		Action:  "kernel.install",
		Target:  "camoufox:" + st.Version,
		Result:  "ok",
	})
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProfiles()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []core.Profile{}
	}
	writeJSON(w, http.StatusOK, list)
}

type createProfileRequest struct {
	Name            string          `json:"name"`
	Engine          core.EngineType `json:"engine"`
	OSTarget        string          `json:"os_target"`
	GroupID         string          `json:"group_id"`
	Tags            []string        `json:"tags"`
	ProxyID         string          `json:"proxy_id"`
	FingerprintJSON string          `json:"fingerprint_json"`
	GeoIPAuto       *bool           `json:"geoip_auto"`
	Humanize        bool            `json:"humanize"`
}

func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var req createProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "profile name is required")
		return
	}
	if req.Engine == "" {
		req.Engine = core.EngineCamoufox
	}
	if req.OSTarget == "" {
		req.OSTarget = "windows"
	}
	geoAuto := true
	if req.GeoIPAuto != nil {
		geoAuto = *req.GeoIPAuto
	}

	fpJSON := req.FingerprintJSON
	if fpJSON == "" {
		generated, err := s.fpGen.Generate(r.Context(), req.OSTarget, nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "generate fingerprint: "+err.Error())
			return
		}
		fpJSON = generated
	}

	id := uuid.NewString()
	storageDir := filepath.Join(s.cfg.ProfilesDir, id)
	if err := os.MkdirAll(filepath.Join(storageDir, "browser_data"), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	p := &core.Profile{
		ID:              id,
		Name:            req.Name,
		Engine:          req.Engine,
		OSTarget:        req.OSTarget,
		GroupID:         req.GroupID,
		Tags:            req.Tags,
		ProxyID:         req.ProxyID,
		FingerprintJSON: fpJSON,
		GeoIPAuto:       geoAuto,
		Humanize:        req.Humanize,
		StorageDir:      storageDir,
		Status:          core.StatusStopped,
	}
	if err := s.store.CreateProfile(p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: p.ID,
		Action:    "profile.create",
		Target:    p.Name,
		Result:    "ok",
	})
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	existing, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}

	var patch struct {
		Name            *string  `json:"name"`
		GroupID         *string  `json:"group_id"`
		Tags            []string `json:"tags"`
		ProxyID         *string  `json:"proxy_id"`
		FingerprintJSON *string  `json:"fingerprint_json"`
		GeoIPAuto       *bool    `json:"geoip_auto"`
		Humanize        *bool    `json:"humanize"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if patch.Name != nil {
		existing.Name = *patch.Name
	}
	if patch.GroupID != nil {
		existing.GroupID = *patch.GroupID
	}
	if patch.Tags != nil {
		existing.Tags = patch.Tags
	}
	if patch.ProxyID != nil {
		existing.ProxyID = *patch.ProxyID
	}
	if patch.FingerprintJSON != nil {
		existing.FingerprintJSON = *patch.FingerprintJSON
	}
	if patch.GeoIPAuto != nil {
		existing.GeoIPAuto = *patch.GeoIPAuto
	}
	if patch.Humanize != nil {
		existing.Humanize = *patch.Humanize
	}

	if err := s.store.UpdateProfileMetadata(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleCloneProfile(w http.ResponseWriter, r *http.Request) {
	src, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}

	var req struct {
		Name        string `json:"name"`
		CopyStorage bool   `json:"copy_storage"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Name == "" {
		req.Name = src.Name + " (Clone)"
	}

	// Always generate a fresh fingerprint seed for cloned profiles to avoid cross-account linkage.
	freshFP, err := s.fpGen.Generate(r.Context(), src.OSTarget, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	newID := uuid.NewString()
	newStorage := filepath.Join(s.cfg.ProfilesDir, newID)
	newBrowserData := filepath.Join(newStorage, "browser_data")
	if err := os.MkdirAll(newBrowserData, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.CopyStorage && src.Status == core.StatusStopped {
		_ = copyDir(filepath.Join(src.StorageDir, "browser_data"), newBrowserData)
	}

	cloned := &core.Profile{
		ID:              newID,
		Name:            req.Name,
		Engine:          src.Engine,
		OSTarget:        src.OSTarget,
		GroupID:         src.GroupID,
		Tags:            append([]string(nil), src.Tags...),
		ProxyID:         src.ProxyID,
		FingerprintJSON: freshFP,
		GeoIPAuto:       src.GeoIPAuto,
		Humanize:        src.Humanize,
		StorageDir:      newStorage,
		Status:          core.StatusStopped,
	}
	if err := s.store.CreateProfile(cloned); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: cloned.ID,
		Action:    "profile.clone",
		Target:    src.ID,
		Result:    "ok",
	})
	writeJSON(w, http.StatusCreated, cloned)
}

func (s *Server) handleExportProfile(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before exporting bundle")
		return
	}
	tmpFile, err := os.CreateTemp("", "nb-export-*.nbp")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(tmpPath)

	if err := storage.ExportProfileBundle(p, tmpPath, s.cipher); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.nbp\"", p.ID))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleImportProfile(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256*1024*1024))
	if err != nil || len(raw) == 0 {
		writeError(w, http.StatusBadRequest, "empty bundle payload")
		return
	}
	p, err := storage.ImportProfileBundle(raw, s.cfg.ProfilesDir, s.cipher)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateProfile(p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: p.ID,
		Action:    "profile.import",
		Target:    p.Name,
		Result:    "ok",
	})
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_ = s.supervisor.StopByProfile(id)

	p, ok := s.mustLoadProfile(w, id)
	if !ok {
		return
	}
	if err := s.store.DeleteProfile(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.RemoveAll(p.StorageDir)
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: id,
		Action:    "profile.delete",
		Target:    p.Name,
		Result:    "ok",
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleStartProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	openURL := r.URL.Query().Get("open_url")
	if openURL == "probe" {
		openURL = fmt.Sprintf("http://%s/probe", r.Host)
	}
	sess, err := s.supervisor.Start(r.Context(), id, openURL)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "profile not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleStopProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.supervisor.StopByProfile(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile_id": id})
}

func (s *Server) handleValidateFingerprint(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	expectedTZ := ""
	if p.ProxyID != "" {
		if px, err := s.store.GetProxyWithSecret(p.ProxyID); err == nil {
			expectedTZ = px.Timezone
		}
	}
	report := fingerprint.ValidateCoherence(p.OSTarget, p.FingerprintJSON, expectedTZ)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleRegenerateFingerprint(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before regenerating fingerprint")
		return
	}
	fresh, err := s.fpGen.Generate(r.Context(), p.OSTarget, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	p.FingerprintJSON = fresh
	if err := s.store.UpdateProfileMetadata(p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleImportCookies(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before importing cookies")
		return
	}
	var req struct {
		Format        string `json:"format"`
		Raw           string `json:"raw"`
		DefaultDomain string `json:"default_domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	count, err := storage.ImportCookies(filepath.Join(p.StorageDir, "browser_data"), req.Format, req.Raw, req.DefaultDomain)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: p.ID,
		Action:    "cookies.import",
		Result:    "ok",
		Detail:    fmt.Sprintf("imported=%d", count),
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": count})
}

func (s *Server) handleExportCookies(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before exporting cookies")
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}
	content, count, err := storage.ExportCookies(filepath.Join(p.StorageDir, "browser_data"), format)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"format":  format,
		"count":   count,
		"content": content,
	})
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list, err := s.store.ListSnapshots(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []core.Snapshot{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before creating a snapshot")
		return
	}

	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	nextVer := p.SnapshotVersion + 1
	snapID := uuid.NewString()
	snapPath := filepath.Join(p.StorageDir, "snapshots", fmt.Sprintf("v%d-%s.tar.zst.enc", nextVer, snapID))
	browserDataDir := filepath.Join(p.StorageDir, "browser_data")

	sizeBytes, sum, err := storage.PackEncryptedSnapshot(browserDataDir, snapPath, s.cipher)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	snap := &core.Snapshot{
		ID:        snapID,
		ProfileID: p.ID,
		Version:   nextVer,
		FilePath:  snapPath,
		SizeBytes: sizeBytes,
		SHA256:    sum,
		Note:      body.Note,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.store.RecordSnapshot(snap); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, snap)
}

func (s *Server) handleRestoreSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snapID := r.PathValue("snapId")

	p, ok := s.mustLoadProfile(w, id)
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before restoring snapshot")
		return
	}

	snap, err := s.store.GetSnapshot(snapID)
	if errors.Is(err, storage.ErrNotFound) || snap.ProfileID != p.ID {
		writeError(w, http.StatusNotFound, "snapshot not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	browserDataDir := filepath.Join(p.StorageDir, "browser_data")
	if err := storage.RestoreEncryptedSnapshot(snap.FilePath, browserDataDir, s.cipher); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restored_version": snap.Version})
}

func (s *Server) handleCloudPush(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ServerURL == "" {
		writeError(w, http.StatusBadRequest, "NB_SERVER_URL is not configured")
		return
	}
	p, ok := s.mustLoadProfile(w, r.PathValue("id"))
	if !ok {
		return
	}
	if p.Status == core.StatusRunning {
		writeError(w, http.StatusConflict, "stop profile before cloud push")
		return
	}

	tmpFile, err := os.CreateTemp("", "nb-cloud-*.nbp")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(tmpPath)

	if err := storage.ExportProfileBundle(p, tmpPath, s.cipher); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	target := strings.TrimRight(s.cfg.ServerURL, "/") + "/api/v1/sync/profiles/" + p.ID + "/snapshot"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.ServerToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.ServerToken)
	}
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		writeError(w, resp.StatusCode, string(body))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": len(raw)})
}

func (s *Server) handleCloudPull(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ServerURL == "" {
		writeError(w, http.StatusBadRequest, "NB_SERVER_URL is not configured")
		return
	}
	id := r.PathValue("id")
	target := strings.TrimRight(s.cfg.ServerURL, "/") + "/api/v1/sync/profiles/" + id + "/snapshot"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.ServerToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.ServerToken)
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		writeError(w, resp.StatusCode, "remote snapshot pull failed")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024*1024))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	imported, err := storage.ImportProfileBundle(raw, s.cfg.ProfilesDir, s.cipher)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateProfile(imported); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, imported)
}

func (s *Server) handleListProxies(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProxies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []core.ProxyConfig{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	var p core.ProxyConfig
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if p.Host == "" || p.Port <= 0 || p.Scheme == "" {
		writeError(w, http.StatusBadRequest, "scheme, host, and port are required")
		return
	}
	if p.Name == "" {
		p.Name = fmt.Sprintf("%s://%s:%d", p.Scheme, p.Host, p.Port)
	}
	p.ID = uuid.NewString()
	if err := s.store.CreateProxy(&p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	p.Password = ""
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateProxy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.store.GetProxyWithSecret(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "proxy not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var patch struct {
		Name     *string `json:"name"`
		Scheme   *string `json:"scheme"`
		Host     *string `json:"host"`
		Port     *int    `json:"port"`
		Username *string `json:"username"`
		Password *string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if patch.Name != nil {
		existing.Name = *patch.Name
	}
	if patch.Scheme != nil {
		existing.Scheme = *patch.Scheme
	}
	if patch.Host != nil {
		existing.Host = *patch.Host
	}
	if patch.Port != nil {
		existing.Port = *patch.Port
	}
	if patch.Username != nil {
		existing.Username = *patch.Username
	}
	existing.Password = ""
	if patch.Password != nil {
		existing.Password = *patch.Password
	}
	if err := s.store.UpdateProxy(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existing.Password = ""
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteProxy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteProxy(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "proxy not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleCheckProxy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProxyID string            `json:"proxy_id"`
		Proxy   *core.ProxyConfig `json:"proxy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target := req.Proxy
	if req.ProxyID != "" {
		loaded, err := s.store.GetProxyWithSecret(req.ProxyID)
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "proxy not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		target = loaded
	}
	res := proxygw.ProbeUpstream(r.Context(), target)
	if req.ProxyID != "" && res.Reachable {
		_ = s.store.UpdateProxyProbe(req.ProxyID, res.ExitIP, res.Country, res.Timezone, res.LatencyMs)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleProxyStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.supervisor.ProxyStats())
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.supervisor.ListSessions())
}

func (s *Server) handleSyncerBroadcast(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionIDs []string             `json:"session_ids"`
		Command    syncer.ActionCommand `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	all := s.supervisor.ListSessions()
	var targets []core.Session
	if len(req.SessionIDs) == 0 {
		targets = all
	} else {
		wanted := make(map[string]struct{}, len(req.SessionIDs))
		for _, sid := range req.SessionIDs {
			wanted[sid] = struct{}{}
		}
		for _, sess := range all {
			if _, ok := wanted[sess.ID]; ok {
				targets = append(targets, sess)
			}
		}
	}

	results := syncer.Broadcast(r.Context(), targets, req.Command)
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := s.store.ListAuditLogs(100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if logs == nil {
		logs = []core.AuditLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) mustLoadProfile(w http.ResponseWriter, id string) (*core.Profile, bool) {
	p, err := s.store.GetProfile(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "profile not found")
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return p, true
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
