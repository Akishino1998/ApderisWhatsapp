package config_test

import (
	"os"
	"testing"

	"whatsapp.apderis.com/gateway/internal/config"
)

func TestLocalConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, key := range []string{"OWAFS_PORT", "OWAFS_DB_PORT", "OWAFS_BIND_HOST", "OWAFS_DB_HOST", "OWAFS_APP_PASSWORD"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := config.Load(); err == nil {
		t.Fatal("missing password accepted")
	}
	if err := os.WriteFile(".env", []byte("OWAFS_APP_PASSWORD=test-only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil || cfg.Address != "127.0.0.1:8080" || cfg.DBAddress != "127.0.0.1:15432" {
		t.Fatal("unexpected local defaults", err)
	}
	t.Setenv("OWAFS_PORT", "9090")
	t.Setenv("OWAFS_APP_PASSWORD", "override")
	cfg, err = config.Load()
	if err != nil || cfg.Address != "127.0.0.1:9090" || cfg.Password != "override" {
		t.Fatal("environment override failed", err)
	}
}

func TestInvalidPorts(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("OWAFS_APP_PASSWORD", "test")
	for _, key := range []string{"OWAFS_PORT", "OWAFS_DB_PORT"} {
		t.Setenv(key, "8080")
	}
	for _, key := range []string{"OWAFS_PORT", "OWAFS_DB_PORT"} {
		for _, port := range []string{"0", "-1", "65536", "abc"} {
			t.Setenv(key, port)
			if _, err := config.Load(); err == nil {
				t.Errorf("%s accepted %q", key, port)
			}
		}
		t.Setenv(key, "8080")
	}
}

func TestProductionRequiresVerifiedTLSAndMediaKey(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("OWAFS_APP_PASSWORD", "test-only")
	t.Setenv("OWAFS_ENV", "production")
	t.Setenv("OWAFS_DB_SSLMODE", "disable")
	t.Setenv("OWAFS_MEDIA_KEY", "")
	if _, err := config.Load(); err == nil {
		t.Fatal("insecure production accepted")
	}
	t.Setenv("OWAFS_DB_SSLMODE", "verify-full")
	if _, err := config.Load(); err == nil {
		t.Fatal("missing media key accepted")
	}
	t.Setenv("OWAFS_MEDIA_KEY", "test-only-key")
	if _, err := config.Load(); err != nil {
		t.Fatal(err)
	}
}
