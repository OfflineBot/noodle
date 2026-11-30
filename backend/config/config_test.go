package config

import "testing"

func TestLoadRequiresTokens(t *testing.T) {
	t.Setenv("DS_READ_TOKEN", "")
	t.Setenv("DS_WRITE_TOKEN", "")
	if _, err := Load(""); err == nil {
		t.Fatal("expected missing tokens to fail")
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("DS_READ_TOKEN", "read")
	t.Setenv("DS_WRITE_TOKEN", "write")
	t.Setenv("DS_FRONTEND_PASSWORD", "pw")
	t.Setenv("DS_SYNC_INTERVAL_MINUTES", "5")

	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyncInterval.Minutes() != 5 {
		t.Fatalf("interval = %v, want 5m", cfg.SyncInterval)
	}
	if cfg.Addr != "127.0.0.1:19080" {
		t.Fatalf("addr = %q", cfg.Addr)
	}
}

func TestEqualTokensRejected(t *testing.T) {
	t.Setenv("DS_READ_TOKEN", "same")
	t.Setenv("DS_WRITE_TOKEN", "same")
	t.Setenv("DS_FRONTEND_PASSWORD", "pw")
	if _, err := Load(""); err == nil {
		t.Fatal("read and write token must not be equal")
	}
}
