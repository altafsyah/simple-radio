package helper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEnvFileIsOptionalAndRejectsInvalidValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := LoadEnvFile(path); err != nil {
		t.Fatalf("missing .env: %v", err)
	}

	t.Setenv("RADIO_ENV_TEST", "")
	if err := os.Unsetenv("RADIO_ENV_TEST"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("RADIO_ENV_TEST=upstream\nRADIO_UPSTREAM_URL=\"private-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := LoadEnvFile(path)
	if err == nil || !strings.Contains(err.Error(), ".env:2:") || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("error = %v, want a line number without the configured value", err)
	}
	if _, ok := os.LookupEnv("RADIO_ENV_TEST"); ok {
		t.Fatal("a value was loaded before the entire file was validated")
	}
}
