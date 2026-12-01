package storage

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// CookieItem represents a normalized browser cookie for JSON/Netscape import and export.
type CookieItem struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Expires  int64  `json:"expires"` // Unix seconds; 0 = session cookie
	HTTPOnly bool   `json:"httpOnly"`
	Secure   bool   `json:"secure"`
	SameSite string `json:"sameSite,omitempty"` // none | lax | strict
}

const mozCookiesSchema = `
CREATE TABLE IF NOT EXISTS moz_cookies (
	id INTEGER PRIMARY KEY,
	originAttributes TEXT NOT NULL DEFAULT '',
	name TEXT,
	value TEXT,
	host TEXT,
	path TEXT,
	expiry INTEGER,
	lastAccessed INTEGER,
	creationTime INTEGER,
	isSecure INTEGER,
	isHttpOnly INTEGER,
	inBrowserElement INTEGER DEFAULT 0,
	sameSite INTEGER DEFAULT 0,
	schemeMap INTEGER DEFAULT 0,
	CONSTRAINT moz_uniqueid UNIQUE (name, host, path, originAttributes)
);`

// ImportCookies parses JSON, Netscape cookies.txt, or "name=val; ..." strings and writes them
// into the Firefox/Camoufox cookies.sqlite inside browserDataDir.
func ImportCookies(browserDataDir, format, raw string, defaultDomain string) (int, error) {
	items, err := ParseCookies(format, raw, defaultDomain)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(browserDataDir, 0o755); err != nil {
		return 0, err
	}

	dbPath := filepath.Join(browserDataDir, "cookies.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return 0, err
	}
	defer db.Close()

	if _, err := db.Exec(mozCookiesSchema); err != nil {
		return 0, fmt.Errorf("ensure moz_cookies schema: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	nowMicro := time.Now().UTC().UnixMicro()
	defaultExpiry := time.Now().UTC().Add(365 * 24 * time.Hour).Unix()
	inserted := 0

	stmt, err := tx.Prepare(`
		INSERT INTO moz_cookies (
			originAttributes, name, value, host, path, expiry, lastAccessed, creationTime,
			isSecure, isHttpOnly, inBrowserElement, sameSite, schemeMap
		) VALUES ('', ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 2)
		ON CONFLICT(name, host, path, originAttributes) DO UPDATE SET
			value = excluded.value,
			expiry = excluded.expiry,
			lastAccessed = excluded.lastAccessed,
			isSecure = excluded.isSecure,
			isHttpOnly = excluded.isHttpOnly,
			sameSite = excluded.sameSite`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, c := range items {
		if c.Name == "" || c.Domain == "" {
			continue
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		expiry := c.Expires
		if expiry <= 0 {
			expiry = defaultExpiry
		}
		if _, err := stmt.Exec(
			c.Name, c.Value, c.Domain, path, expiry, nowMicro, nowMicro,
			boolToInt(c.Secure), boolToInt(c.HTTPOnly), sameSiteToInt(c.SameSite),
		); err != nil {
			return 0, err
		}
		inserted++
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

// ExportCookies reads cookies from browserDataDir/cookies.sqlite and formats them as JSON or Netscape text.
func ExportCookies(browserDataDir, format string) (string, int, error) {
	dbPath := filepath.Join(browserDataDir, "cookies.sqlite")
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		if strings.EqualFold(format, "netscape") {
			return "# Netscape HTTP Cookie File\n", 0, nil
		}
		return "[]", 0, nil
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return "", 0, err
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT name, value, host, path, expiry, isHttpOnly, isSecure, sameSite
		FROM moz_cookies ORDER BY host, name`)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()

	var items []CookieItem
	for rows.Next() {
		var item CookieItem
		var httpOnly, secure, sameSite int
		if err := rows.Scan(
			&item.Name, &item.Value, &item.Domain, &item.Path,
			&item.Expires, &httpOnly, &secure, &sameSite,
		); err != nil {
			return "", 0, err
		}
		item.HTTPOnly = httpOnly != 0
		item.Secure = secure != 0
		item.SameSite = intToSameSite(sameSite)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return "", 0, err
	}

	if strings.EqualFold(format, "netscape") {
		var b strings.Builder
		b.WriteString("# Netscape HTTP Cookie File\n")
		for _, c := range items {
			includeSub := "FALSE"
			if strings.HasPrefix(c.Domain, ".") {
				includeSub = "TRUE"
			}
			sec := "FALSE"
			if c.Secure {
				sec = "TRUE"
			}
			b.WriteString(fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
				c.Domain, includeSub, c.Path, sec, c.Expires, c.Name, c.Value))
		}
		return b.String(), len(items), nil
	}

	if items == nil {
		items = []CookieItem{}
	}
	encoded, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return "", 0, err
	}
	return string(encoded), len(items), nil
}

// ParseCookies supports "json", "netscape", "header" (or "auto" detection).
func ParseCookies(format, raw, defaultDomain string) ([]CookieItem, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	fmtMode := strings.ToLower(strings.TrimSpace(format))
	if fmtMode == "" || fmtMode == "auto" {
		if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
			fmtMode = "json"
		} else if strings.Contains(trimmed, "\t") {
			fmtMode = "netscape"
		} else {
			fmtMode = "header"
		}
	}

	switch fmtMode {
	case "json":
		// Support either array of cookies or {"cookies": [...]} wrapper.
		if strings.HasPrefix(trimmed, "{") {
			var wrapper struct {
				Cookies []CookieItem `json:"cookies"`
			}
			if err := json.Unmarshal([]byte(trimmed), &wrapper); err != nil {
				return nil, fmt.Errorf("parse cookie json object: %w", err)
			}
			return wrapper.Cookies, nil
		}
		var list []CookieItem
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("parse cookie json array: %w", err)
		}
		return list, nil

	case "netscape":
		var list []CookieItem
		scanner := bufio.NewScanner(strings.NewReader(trimmed))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			cols := strings.Split(line, "\t")
			if len(cols) < 7 {
				continue
			}
			exp, _ := strconv.ParseInt(cols[4], 10, 64)
			list = append(list, CookieItem{
				Domain:  cols[0],
				Path:    cols[2],
				Secure:  strings.EqualFold(cols[3], "TRUE"),
				Expires: exp,
				Name:    cols[5],
				Value:   cols[6],
			})
		}
		return list, scanner.Err()

	case "header":
		if defaultDomain == "" {
			return nil, fmt.Errorf("default_domain is required for Name=Value header cookie import")
		}
		var list []CookieItem
		for _, pair := range strings.Split(trimmed, ";") {
			kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
			if len(kv) != 2 {
				continue
			}
			list = append(list, CookieItem{
				Name:   strings.TrimSpace(kv[0]),
				Value:  strings.TrimSpace(kv[1]),
				Domain: defaultDomain,
				Path:   "/",
				Secure: true,
			})
		}
		return list, nil

	default:
		return nil, fmt.Errorf("unsupported cookie format: %s", format)
	}
}

func sameSiteToInt(v string) int {
	switch strings.ToLower(v) {
	case "lax":
		return 1
	case "strict":
		return 2
	default:
		return 0
	}
}

func intToSameSite(v int) string {
	switch v {
	case 1:
		return "lax"
	case 2:
		return "strict"
	default:
		return "none"
	}
}
