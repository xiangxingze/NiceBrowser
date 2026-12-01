package kernel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nicebrowser/fingerprint-browser/internal/core"
	"github.com/nicebrowser/fingerprint-browser/internal/fingerprint"
	"github.com/nicebrowser/fingerprint-browser/internal/geoip"
	"github.com/nicebrowser/fingerprint-browser/internal/proxygw"
	"github.com/nicebrowser/fingerprint-browser/internal/storage"
)

type activeSession struct {
	session  core.Session
	driver   Driver
	handle   *ProcessHandle
	lockFile string
}

// Supervisor coordinates proxy gateways, directory locks, kernel processes, and session state.
type Supervisor struct {
	mu       sync.RWMutex
	store    *storage.Store
	proxyMgr *proxygw.Manager
	geo      geoip.Resolver
	drivers  map[core.EngineType]Driver
	sessions map[string]*activeSession // keyed by session ID
	byProf   map[string]string         // profile ID -> session ID
	headless bool
	onEvent  func(event string, payload any)
}

// NewSupervisor constructs a process supervisor with registered kernel drivers.
func NewSupervisor(
	store *storage.Store,
	proxyMgr *proxygw.Manager,
	geo geoip.Resolver,
	headless bool,
	drivers ...Driver,
) *Supervisor {
	dm := make(map[core.EngineType]Driver, len(drivers))
	for _, d := range drivers {
		dm[d.Engine()] = d
	}
	return &Supervisor{
		store:    store,
		proxyMgr: proxyMgr,
		geo:      geo,
		drivers:  dm,
		sessions: make(map[string]*activeSession),
		byProf:   make(map[string]string),
		headless: headless,
	}
}

// SetEventEmitter attaches a callback for pushing session lifecycle events to UI clients.
func (s *Supervisor) SetEventEmitter(fn func(event string, payload any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onEvent = fn
}

// ReconcileOnStartup cleans stale .lock files and resets orphaned running profiles after an unclean exit.
func (s *Supervisor) ReconcileOnStartup() error {
	profiles, err := s.store.ListProfiles()
	if err != nil {
		return err
	}
	for _, p := range profiles {
		lockPath := filepath.Join(p.StorageDir, ".lock")
		_ = os.Remove(lockPath)
		if p.Status == core.StatusRunning || p.Status == core.StatusStarting || p.Status == core.StatusStopping {
			_ = s.store.UpdateProfileStatus(p.ID, core.StatusStopped, "recovered from unclean shutdown")
		}
	}
	return nil
}

// KernelStatuses returns installation status for all registered browser engines.
func (s *Supervisor) KernelStatuses() []core.KernelStatus {
	out := make([]core.KernelStatus, 0, len(s.drivers))
	for _, d := range s.drivers {
		out = append(out, d.Status())
	}
	return out
}

// Start launches a profile after verifying upstream proxy health (fail-closed) and acquiring directory lock.
func (s *Supervisor) Start(ctx context.Context, profileID string, openURL string) (*core.Session, error) {
	s.mu.Lock()
	if sid, exists := s.byProf[profileID]; exists {
		sess := s.sessions[sid].session
		s.mu.Unlock()
		return &sess, nil
	}
	s.mu.Unlock()

	profile, err := s.store.GetProfile(profileID)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateTransition(profile.Status, core.StatusStarting); err != nil {
		return nil, err
	}

	drv, ok := s.drivers[profile.Engine]
	if !ok {
		return nil, fmt.Errorf("unsupported kernel engine: %s", profile.Engine)
	}

	_ = s.store.UpdateProfileStatus(profile.ID, core.StatusStarting, "")

	lockFile := filepath.Join(profile.StorageDir, ".lock")
	if err := acquireDirLock(lockFile); err != nil {
		_ = s.store.UpdateProfileStatus(profile.ID, core.StatusError, err.Error())
		return nil, err
	}

	var localProxyPort int
	var exitIP string

	if profile.ProxyID != "" {
		upstream, err := s.store.GetProxyWithSecret(profile.ProxyID)
		if err != nil {
			_ = os.Remove(lockFile)
			_ = s.store.UpdateProfileStatus(profile.ID, core.StatusError, err.Error())
			return nil, fmt.Errorf("load profile proxy: %w", err)
		}

		// Fail-closed pre-flight check before launching any browser process.
		probe := proxygw.ProbeUpstream(ctx, upstream)
		if !probe.Reachable {
			_ = os.Remove(lockFile)
			msg := fmt.Sprintf("proxy pre-flight failed: %s", probe.Error)
			_ = s.store.UpdateProfileStatus(profile.ID, core.StatusError, msg)
			return nil, errors.New(msg)
		}
		exitIP = probe.ExitIP
		_ = s.store.UpdateProxyProbe(upstream.ID, probe.ExitIP, probe.Country, probe.Timezone, probe.LatencyMs)

		if profile.GeoIPAuto {
			var loc *geoip.Location
			if probe.Timezone != "" || probe.Country != "" {
				cc := probe.Country
				if cc == "" {
					cc = "US"
				}
				loc = &geoip.Location{
					IP:        exitIP,
					Country:   cc,
					Timezone:  probe.Timezone,
					Languages: geoip.LanguagesForCountry(cc),
				}
			} else if exitIP != "" && s.geo != nil {
				loc, _ = s.geo.Lookup(exitIP)
			}
			if loc != nil {
				if aligned, err := fingerprint.ApplyGeoAlignment(profile.FingerprintJSON, loc); err == nil {
					profile.FingerprintJSON = aligned
				}
			}
		}

		gwInst, err := s.proxyMgr.StartForProfile(profile.ID, upstream)
		if err != nil {
			_ = os.Remove(lockFile)
			_ = s.store.UpdateProfileStatus(profile.ID, core.StatusError, err.Error())
			return nil, err
		}
		localProxyPort = gwInst.Port
	}

	browserDataDir := filepath.Join(profile.StorageDir, "browser_data")
	handle, err := drv.Launch(ctx, LaunchOptions{
		Profile:        profile,
		BrowserDataDir: browserDataDir,
		LocalProxyPort: localProxyPort,
		Headless:       s.headless,
		OpenURL:        openURL,
	})
	if err != nil {
		s.proxyMgr.StopForProfile(profile.ID)
		_ = os.Remove(lockFile)
		_ = s.store.UpdateProfileStatus(profile.ID, core.StatusError, err.Error())
		return nil, err
	}

	_ = writeLockPID(lockFile, handle.PID)

	sess := core.Session{
		ID:             uuid.NewString(),
		ProfileID:      profile.ID,
		Engine:         string(profile.Engine),
		PID:            handle.PID,
		LocalProxyPort: localProxyPort,
		DebugPort:      handle.DebugPort,
		DebugWSURL:     handle.DebugWSURL,
		ExitIP:         exitIP,
		StartedAt:      time.Now().UTC(),
	}

	s.mu.Lock()
	s.sessions[sess.ID] = &activeSession{
		session:  sess,
		driver:   drv,
		handle:   handle,
		lockFile: lockFile,
	}
	s.byProf[profile.ID] = sess.ID
	emitter := s.onEvent
	s.mu.Unlock()

	_ = s.store.UpdateProfileStatus(profile.ID, core.StatusRunning, "")
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: profile.ID,
		Action:    "profile.start",
		Target:    profile.Name,
		IP:        exitIP,
		Result:    "ok",
		Detail:    fmt.Sprintf("pid=%d proxy_port=%d", handle.PID, localProxyPort),
	})
	if emitter != nil {
		emitter("session.started", sess)
	}

	go s.watchExit(sess.ID, profile.ID, handle)

	return &sess, nil
}

// StopByProfile stops the running session for a profile and releases its proxy gateway and directory lock.
func (s *Supervisor) StopByProfile(profileID string) error {
	s.mu.Lock()
	sid, ok := s.byProf[profileID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	active := s.sessions[sid]
	delete(s.sessions, sid)
	delete(s.byProf, profileID)
	emitter := s.onEvent
	s.mu.Unlock()

	_ = s.store.UpdateProfileStatus(profileID, core.StatusStopping, "")
	if err := active.driver.Stop(active.handle); err != nil {
		_ = s.store.UpdateProfileStatus(profileID, core.StatusError, err.Error())
		return err
	}
	s.proxyMgr.StopForProfile(profileID)
	_ = os.Remove(active.lockFile)
	_ = s.store.UpdateProfileStatus(profileID, core.StatusStopped, "")
	_ = s.store.WriteAudit(core.AuditLog{
		ActorID:   "local-user",
		ProfileID: profileID,
		Action:    "profile.stop",
		Result:    "ok",
	})
	if emitter != nil {
		emitter("session.stopped", map[string]string{"profile_id": profileID, "session_id": sid})
	}
	return nil
}

// StopAll terminates all running browser sessions and local proxy gateways.
func (s *Supervisor) StopAll() {
	s.mu.RLock()
	profileIDs := make([]string, 0, len(s.byProf))
	for pid := range s.byProf {
		profileIDs = append(profileIDs, pid)
	}
	s.mu.RUnlock()

	for _, pid := range profileIDs {
		_ = s.StopByProfile(pid)
	}
	s.proxyMgr.StopAll()
}

// ListSessions returns snapshots of all active sessions.
func (s *Supervisor) ListSessions() []core.Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]core.Session, 0, len(s.sessions))
	for _, a := range s.sessions {
		out = append(out, a.session)
	}
	return out
}

// ProxyStats returns relayed byte counters from the local proxy gateway manager.
func (s *Supervisor) ProxyStats() []proxygw.TrafficStats {
	return s.proxyMgr.Stats()
}

func (s *Supervisor) watchExit(sessionID, profileID string, handle *ProcessHandle) {
	err := <-handle.Done

	s.mu.Lock()
	active, stillTracked := s.sessions[sessionID]
	if stillTracked {
		delete(s.sessions, sessionID)
		delete(s.byProf, profileID)
	}
	emitter := s.onEvent
	s.mu.Unlock()

	if !stillTracked {
		// Already stopped explicitly via StopByProfile.
		return
	}

	s.proxyMgr.StopForProfile(profileID)
	_ = os.Remove(active.lockFile)

	nextStatus := core.StatusStopped
	errMsg := ""
	if err != nil {
		nextStatus = core.StatusError
		errMsg = fmt.Sprintf("browser exited unexpectedly: %v", err)
	}
	_ = s.store.UpdateProfileStatus(profileID, nextStatus, errMsg)
	if emitter != nil {
		emitter("session.exited", map[string]string{
			"profile_id": profileID,
			"session_id": sessionID,
			"error":      errMsg,
		})
	}
}

func acquireDirLock(lockPath string) error {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			raw, _ := os.ReadFile(lockPath)
			return fmt.Errorf("profile directory is locked by active process (%s)", strings.TrimSpace(string(raw)))
		}
		return err
	}
	_ = f.Close()
	return nil
}

func writeLockPID(lockPath string, pid int) error {
	return os.WriteFile(lockPath, []byte(strconv.Itoa(pid)), 0o644)
}
