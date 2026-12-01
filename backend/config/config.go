package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Moodle holds only what is not a credential: username and password are entered
// in the frontend and live in the database.
type Moodle struct {
	BaseURL string `json:"base_url"`
}

type Config struct {
	Addr    string `json:"addr"`
	DataDir string `json:"data_dir"`
	// Token unlocks writing, over the API and over MCP; reading needs nothing.
	Token string `json:"token"`
	// WriteToken is the former name of Token, still read so a deployment keeps
	// working until its environment is updated.
	WriteToken string `json:"write_token"`
	// FrontendDir is where a built frontend lies, if one is served from here.
	FrontendDir     string        `json:"frontend_dir"`
	SyncInterval    time.Duration `json:"-"`
	SyncIntervalMin int           `json:"sync_interval_minutes"`
	LogLevel        string        `json:"log_level"`
	// CORSOrigins are the origins a frontend of its own may call the API from;
	// empty means same origin only.
	CORSOrigins []string `json:"cors_origins"`
	Moodle      Moodle   `json:"moodle"`
}

func Default() Config {
	return Config{
		Addr:            "127.0.0.1:19080",
		DataDir:         "./data",
		FrontendDir:     "../frontend/dist",
		SyncIntervalMin: 30,
		LogLevel:        "info",
	}
}

// Load reads the config file when it exists, then lets DS_* environment
// variables override single fields.
func Load(path string) (Config, error) {
	cfg := Default()

	if path != "" {
		raw, err := os.ReadFile(path)
		switch {
		case err == nil:
			if err := json.Unmarshal(raw, &cfg); err != nil {
				return cfg, fmt.Errorf("parse %s: %w", path, err)
			}
		case !errors.Is(err, os.ErrNotExist):
			return cfg, fmt.Errorf("read %s: %w", path, err)
		}
	}

	envString("DS_ADDR", &cfg.Addr)
	envString("DS_DATA_DIR", &cfg.DataDir)
	envString("DS_TOKEN", &cfg.Token)
	envString("DS_WRITE_TOKEN", &cfg.WriteToken)
	envString("DS_FRONTEND_DIR", &cfg.FrontendDir)
	envString("DS_LOG_LEVEL", &cfg.LogLevel)
	envList("DS_CORS_ORIGINS", &cfg.CORSOrigins)
	envString("DS_MOODLE_BASE_URL", &cfg.Moodle.BaseURL)
	envInt("DS_SYNC_INTERVAL_MINUTES", &cfg.SyncIntervalMin)

	if cfg.Token == "" {
		cfg.Token = cfg.WriteToken
	}
	cfg.SyncInterval = time.Duration(cfg.SyncIntervalMin) * time.Minute
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	if c.Token == "" {
		return errors.New("token must be set (DS_TOKEN)")
	}
	if c.SyncIntervalMin < 1 {
		return errors.New("sync_interval_minutes must be at least 1")
	}
	return nil
}

func envString(key string, target *string) {
	if v, ok := os.LookupEnv(key); ok {
		*target = v
	}
}

// envList takes a comma separated list, as environments can only carry strings.
func envList(key string, target *[]string) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	*target = out
}

func envInt(key string, target *int) {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			*target = n
		}
	}
}
