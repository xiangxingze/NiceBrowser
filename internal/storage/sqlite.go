package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/audit"
	"github.com/nicebrowser/fingerprint-browser/internal/core"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("record not found")

// Store manages SQLite WAL persistence for profiles, proxies, snapshots, and audit logs.
type Store struct {
	db     *sql.DB
	cipher *Cipher
}

// OpenSQLite opens the SQLite database in WAL mode and runs initial schema migrations.
func OpenSQLite(dbPath string, cipher *Cipher) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// Keep SQLite single-writer friendly.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	s := &Store{db: db, cipher: cipher}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS proxies (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	scheme TEXT NOT NULL,
	host TEXT NOT NULL,
	port INTEGER NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	password_enc TEXT NOT NULL DEFAULT '',
	exit_ip TEXT NOT NULL DEFAULT '',
	country TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT '',
	latency_ms INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS profiles (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	engine TEXT NOT NULL DEFAULT 'camoufox',
	os_target TEXT NOT NULL DEFAULT 'windows',
	group_id TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	proxy_id TEXT NOT NULL DEFAULT '',
	fingerprint_json TEXT NOT NULL DEFAULT '',
	geoip_auto INTEGER NOT NULL DEFAULT 1,
	humanize INTEGER NOT NULL DEFAULT 0,
	storage_dir TEXT NOT NULL,
	snapshot_version INTEGER NOT NULL DEFAULT 0,
	lease_owner TEXT NOT NULL DEFAULT '',
	lease_expires_at DATETIME NULL,
	status TEXT NOT NULL DEFAULT 'stopped',
	last_error TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS snapshots (
	id TEXT PRIMARY KEY,
	profile_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	file_path TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(profile_id) REFERENCES profiles(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp DATETIME NOT NULL,
	actor_id TEXT NOT NULL,
	profile_id TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT ''
);`
	_, err := s.db.Exec(schema)
	return err
}

// CreateProxy persists a new proxy configuration (encrypting password at rest).
func (s *Store) CreateProxy(p *core.ProxyConfig) error {
	encPass, err := s.cipher.EncryptString(p.Password)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	p.CreatedAt = now
	p.UpdatedAt = now
	p.HasPassword = p.Password != ""

	_, err = s.db.Exec(`
		INSERT INTO proxies (id, name, scheme, host, port, username, password_enc, exit_ip, country, timezone, latency_ms, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Scheme, p.Host, p.Port, p.Username, encPass,
		p.ExitIP, p.Country, p.Timezone, p.LatencyMs, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

// ListProxies returns all saved proxies with passwords redacted for API presentation.
func (s *Store) ListProxies() ([]core.ProxyConfig, error) {
	rows, err := s.db.Query(`
		SELECT id, name, scheme, host, port, username, password_enc, exit_ip, country, timezone, latency_ms, created_at, updated_at
		FROM proxies ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []core.ProxyConfig
	for rows.Next() {
		var p core.ProxyConfig
		var encPass string
		if err := rows.Scan(
			&p.ID, &p.Name, &p.Scheme, &p.Host, &p.Port,
			&p.Username, &encPass, &p.ExitIP, &p.Country, &p.Timezone, &p.LatencyMs,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		p.HasPassword = encPass != ""
		result = append(result, p)
	}
	return result, rows.Err()
}

// GetProxyWithSecret loads a proxy including its decrypted password for gateway dialing.
func (s *Store) GetProxyWithSecret(id string) (*core.ProxyConfig, error) {
	var p core.ProxyConfig
	var encPass string
	err := s.db.QueryRow(`
		SELECT id, name, scheme, host, port, username, password_enc, exit_ip, country, timezone, latency_ms, created_at, updated_at
		FROM proxies WHERE id = ?`, id).Scan(
		&p.ID, &p.Name, &p.Scheme, &p.Host, &p.Port,
		&p.Username, &encPass, &p.ExitIP, &p.Country, &p.Timezone, &p.LatencyMs,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.HasPassword = encPass != ""
	if encPass != "" {
		plain, err := s.cipher.DecryptString(encPass)
		if err != nil {
			return nil, err
		}
		p.Password = plain
	}
	return &p, nil
}

// DeleteProxy removes a proxy by ID.
func (s *Store) DeleteProxy(id string) error {
	res, err := s.db.Exec(`DELETE FROM proxies WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateProxyProbe persists detected exit IP, country, timezone, and latency for a proxy.
func (s *Store) UpdateProxyProbe(id, exitIP, country, timezone string, latencyMs int64) error {
	_, err := s.db.Exec(`
		UPDATE proxies SET exit_ip = ?, country = ?, timezone = ?, latency_ms = ?, updated_at = ?
		WHERE id = ?`,
		exitIP, country, timezone, latencyMs, time.Now().UTC(), id,
	)
	return err
}

// UpdateProxy updates editable proxy fields and re-encrypts password if provided.
func (s *Store) UpdateProxy(p *core.ProxyConfig) error {
	p.UpdatedAt = time.Now().UTC()
	if p.Password != "" {
		encPass, err := s.cipher.EncryptString(p.Password)
		if err != nil {
			return err
		}
		res, err := s.db.Exec(`
			UPDATE proxies
			SET name = ?, scheme = ?, host = ?, port = ?, username = ?, password_enc = ?, updated_at = ?
			WHERE id = ?`,
			p.Name, p.Scheme, p.Host, p.Port, p.Username, encPass, p.UpdatedAt, p.ID,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	}
	res, err := s.db.Exec(`
		UPDATE proxies
		SET name = ?, scheme = ?, host = ?, port = ?, username = ?, updated_at = ?
		WHERE id = ?`,
		p.Name, p.Scheme, p.Host, p.Port, p.Username, p.UpdatedAt, p.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateProfile persists a new browser profile.
func (s *Store) CreateProfile(p *core.Profile) error {
	tagsRaw, _ := json.Marshal(p.Tags)
	now := time.Now().UTC()
	p.CreatedAt = now
	p.UpdatedAt = now
	if p.Status == "" {
		p.Status = core.StatusStopped
	}
	_, err := s.db.Exec(`
		INSERT INTO profiles (
			id, name, engine, os_target, group_id, tags_json, proxy_id, fingerprint_json,
			geoip_auto, humanize, storage_dir, snapshot_version, status, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, string(p.Engine), p.OSTarget, p.GroupID, string(tagsRaw), p.ProxyID, p.FingerprintJSON,
		boolToInt(p.GeoIPAuto), boolToInt(p.Humanize), p.StorageDir, p.SnapshotVersion,
		string(p.Status), p.LastError, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

// ListProfiles returns all profiles sorted by creation time.
func (s *Store) ListProfiles() ([]core.Profile, error) {
	rows, err := s.db.Query(`
		SELECT id, name, engine, os_target, group_id, tags_json, proxy_id, fingerprint_json,
		       geoip_auto, humanize, storage_dir, snapshot_version, status, last_error, created_at, updated_at
		FROM profiles ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []core.Profile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *p)
	}
	return result, rows.Err()
}

// GetProfile fetches a single profile by ID.
func (s *Store) GetProfile(id string) (*core.Profile, error) {
	row := s.db.QueryRow(`
		SELECT id, name, engine, os_target, group_id, tags_json, proxy_id, fingerprint_json,
		       geoip_auto, humanize, storage_dir, snapshot_version, status, last_error, created_at, updated_at
		FROM profiles WHERE id = ?`, id)
	p, err := scanProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// UpdateProfileStatus updates lifecycle status and error detail.
func (s *Store) UpdateProfileStatus(id string, status core.ProfileStatus, lastErr string) error {
	_, err := s.db.Exec(`
		UPDATE profiles SET status = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		string(status), lastErr, time.Now().UTC(), id,
	)
	return err
}

// UpdateProfileMetadata updates mutable fields (name, group, tags, proxy, humanize, geoip, fingerprint).
func (s *Store) UpdateProfileMetadata(p *core.Profile) error {
	tagsRaw, _ := json.Marshal(p.Tags)
	p.UpdatedAt = time.Now().UTC()
	res, err := s.db.Exec(`
		UPDATE profiles
		SET name = ?, group_id = ?, tags_json = ?, proxy_id = ?, fingerprint_json = ?, geoip_auto = ?, humanize = ?, updated_at = ?
		WHERE id = ?`,
		p.Name, p.GroupID, string(tagsRaw), p.ProxyID, p.FingerprintJSON, boolToInt(p.GeoIPAuto), boolToInt(p.Humanize), p.UpdatedAt, p.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteProfile deletes a profile record by ID.
func (s *Store) DeleteProfile(id string) error {
	res, err := s.db.Exec(`DELETE FROM profiles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordSnapshot saves snapshot metadata and bumps the profile snapshot_version.
func (s *Store) RecordSnapshot(snap *core.Snapshot) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`
		INSERT INTO snapshots (id, profile_id, version, file_path, size_bytes, sha256, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		snap.ID, snap.ProfileID, snap.Version, snap.FilePath, snap.SizeBytes, snap.SHA256, snap.Note, snap.CreatedAt,
	)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE profiles SET snapshot_version = ?, updated_at = ? WHERE id = ?`,
		snap.Version, time.Now().UTC(), snap.ProfileID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ListSnapshots returns snapshots for a profile ordered newest first.
func (s *Store) ListSnapshots(profileID string) ([]core.Snapshot, error) {
	rows, err := s.db.Query(`
		SELECT id, profile_id, version, file_path, size_bytes, sha256, note, created_at
		FROM snapshots WHERE profile_id = ? ORDER BY version DESC`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []core.Snapshot
	for rows.Next() {
		var sn core.Snapshot
		if err := rows.Scan(&sn.ID, &sn.ProfileID, &sn.Version, &sn.FilePath, &sn.SizeBytes, &sn.SHA256, &sn.Note, &sn.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, sn)
	}
	return result, rows.Err()
}

// GetSnapshot returns a single snapshot by ID.
func (s *Store) GetSnapshot(snapshotID string) (*core.Snapshot, error) {
	var sn core.Snapshot
	err := s.db.QueryRow(`
		SELECT id, profile_id, version, file_path, size_bytes, sha256, note, created_at
		FROM snapshots WHERE id = ?`, snapshotID).Scan(
		&sn.ID, &sn.ProfileID, &sn.Version, &sn.FilePath, &sn.SizeBytes, &sn.SHA256, &sn.Note, &sn.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &sn, err
}

// WriteAudit appends an audit log entry with secret masking applied.
func (s *Store) WriteAudit(entry core.AuditLog) error {
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	_, err := s.db.Exec(`
		INSERT INTO audit_logs (timestamp, actor_id, profile_id, action, target, ip, result, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.Timestamp, entry.ActorID, entry.ProfileID, entry.Action,
		audit.MaskSecrets(entry.Target), entry.IP, entry.Result, audit.MaskSecrets(entry.Detail),
	)
	return err
}

// ListAuditLogs returns the most recent audit entries.
func (s *Store) ListAuditLogs(limit int) ([]core.AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, timestamp, actor_id, profile_id, action, target, ip, result, detail
		FROM audit_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []core.AuditLog
	for rows.Next() {
		var l core.AuditLog
		if err := rows.Scan(&l.ID, &l.Timestamp, &l.ActorID, &l.ProfileID, &l.Action, &l.Target, &l.IP, &l.Result, &l.Detail); err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProfile(r rowScanner) (*core.Profile, error) {
	var p core.Profile
	var engine, tagsJSON, status string
	var geoipInt, humanizeInt int
	if err := r.Scan(
		&p.ID, &p.Name, &engine, &p.OSTarget, &p.GroupID, &tagsJSON, &p.ProxyID, &p.FingerprintJSON,
		&geoipInt, &humanizeInt, &p.StorageDir, &p.SnapshotVersion, &status, &p.LastError, &p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	p.Engine = core.EngineType(engine)
	p.Status = core.ProfileStatus(status)
	p.GeoIPAuto = geoipInt != 0
	p.Humanize = humanizeInt != 0
	if tagsJSON != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &p.Tags)
	}
	return &p, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
