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
	Addr       string `json:"addr"`
	DataDir    string `json:"data_dir"`
	ReadToken  string `json:"read_token"`
	WriteToken string `json:"write_token"`
	// FrontendPassword is what POST /api/login takes; the token it returns may
	// read and write.
	FrontendPassword string `json:"frontend_password"`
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
	envString("DS_READ_TOKEN", &cfg.ReadToken)
	envString("DS_WRITE_TOKEN", &cfg.WriteToken)
	envString("DS_FRONTEND_PASSWORD", &cfg.FrontendPassword)
	envString("DS_FRONTEND_DIR", &cfg.FrontendDir)
	envString("DS_LOG_LEVEL", &cfg.LogLevel)
	envList("DS_CORS_ORIGINS", &cfg.CORSOrigins)
	envString("DS_MOODLE_BASE_URL", &cfg.Moodle.BaseURL)
	envInt("DS_SYNC_INTERVAL_MINUTES", &cfg.SyncIntervalMin)

	cfg.SyncInterval = time.Duration(cfg.SyncIntervalMin) * time.Minute
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	if c.ReadToken == "" || c.WriteToken == "" {
		return errors.New("read_token and write_token must be set")
	}
	if c.FrontendPassword == "" {
		return errors.New("frontend_password must be set")
	}
	if c.ReadToken == c.WriteToken {
		return errors.New("read_token and write_token must differ")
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
