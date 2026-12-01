package config

import (
	"os"
	"path/filepath"
)

// Config holds runtime paths and server parameters for nicebrowser-agent.
type Config struct {
	ListenAddr     string
	AgentToken     string
	DataDir        string
	ProfilesDir    string
	BinDir         string
	CamoufoxDir    string
	LogsDir        string
	DBPath         string
	FPGeneratorCmd string
	GeoIPDBPath    string
	MasterKey      string
	Headless       bool
	ServerURL      string
	ServerToken    string
	NodeID         string
}

// LoadFromEnv constructs Config from environment variables and defaults,
// and ensures required data directories exist.
func LoadFromEnv() (*Config, error) {
	dataDir := getEnv("NB_DATA_DIR", filepath.Join(".", "data", "v2"))
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	hostName, _ := os.Hostname()
	if hostName == "" {
		hostName = "local-node"
	}

	cfg := &Config{
		ListenAddr:     getEnv("NB_LISTEN_ADDR", "127.0.0.1:17890"),
		AgentToken:     getEnv("NB_AGENT_TOKEN", ""),
		DataDir:        absDataDir,
		ProfilesDir:    filepath.Join(absDataDir, "profiles"),
		BinDir:         filepath.Join(absDataDir, "bin"),
		CamoufoxDir:    filepath.Join(absDataDir, "bin", "camoufox"),
		LogsDir:        filepath.Join(absDataDir, "logs"),
		DBPath:         filepath.Join(absDataDir, "nicebrowser.db"),
		FPGeneratorCmd: getEnv("NB_FP_GENERATOR_CMD", ""),
		GeoIPDBPath:    getEnv("NB_GEOIP_DB", filepath.Join(absDataDir, "bin", "GeoLite2-City.mmdb")),
		MasterKey:      getEnv("NB_MASTER_KEY", ""),
		Headless:       getEnv("NB_HEADLESS", "false") == "true",
		ServerURL:      getEnv("NB_SERVER_URL", ""),
		ServerToken:    getEnv("NB_SERVER_TOKEN", ""),
		NodeID:         getEnv("NB_NODE_ID", hostName),
	}

	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// EnsureDirs creates all required runtime directories if they do not exist.
func (c *Config) EnsureDirs() error {
	dirs := []string{
		c.DataDir,
		c.ProfilesDir,
		c.BinDir,
		c.CamoufoxDir,
		c.LogsDir,
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
