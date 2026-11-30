package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

type Moodle struct {
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
	Mock    bool   `json:"mock"`
}

type Config struct {
	Addr             string        `json:"addr"`
	DataDir          string        `json:"data_dir"`
	ReadToken        string        `json:"read_token"`
	WriteToken       string        `json:"write_token"`
	FrontendPassword string        `json:"frontend_password"`
	FrontendDir      string        `json:"frontend_dir"`
	SyncInterval     time.Duration `json:"-"`
	SyncIntervalMin  int           `json:"sync_interval_minutes"`
	LogLevel         string        `json:"log_level"`
	Moodle           Moodle        `json:"moodle"`
}

func Default() Config {
	return Config{
		Addr:            "127.0.0.1:19080",
		DataDir:         "./data",
		FrontendDir:     "../frontend",
		SyncIntervalMin: 30,
		LogLevel:        "info",
		Moodle:          Moodle{Mock: true},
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
	envString("DS_MOODLE_BASE_URL", &cfg.Moodle.BaseURL)
	envString("DS_MOODLE_TOKEN", &cfg.Moodle.Token)
	envBool("DS_MOODLE_MOCK", &cfg.Moodle.Mock)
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
	if !c.Moodle.Mock && (c.Moodle.BaseURL == "" || c.Moodle.Token == "") {
		return errors.New("moodle.base_url and moodle.token are required unless moodle.mock is set")
	}
	return nil
}

func envString(key string, target *string) {
	if v, ok := os.LookupEnv(key); ok {
		*target = v
	}
}

func envBool(key string, target *bool) {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			*target = b
		}
	}
}

func envInt(key string, target *int) {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			*target = n
		}
	}
}
