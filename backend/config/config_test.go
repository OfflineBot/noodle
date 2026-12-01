package config

import "testing"

func TestLoadRequiresTheToken(t *testing.T) {
	t.Setenv("DS_TOKEN", "")
	t.Setenv("DS_WRITE_TOKEN", "")
	if _, err := Load(""); err == nil {
		t.Fatal("expected a missing token to fail")
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("DS_TOKEN", "secret")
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

// A deployment that still sets the old name keeps working.
func TestWriteTokenStillCounts(t *testing.T) {
	t.Setenv("DS_TOKEN", "")
	t.Setenv("DS_WRITE_TOKEN", "from-the-old-name")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "from-the-old-name" {
		t.Fatalf("token = %q", cfg.Token)
	}
}
