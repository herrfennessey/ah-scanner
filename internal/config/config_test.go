package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAlertURLFromEnvOverridesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("alert:\n  url: https://ntfy.sh/from-file\n  click: http://nuc:4653/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AHC_ALERT_URL", "")
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Alert.URL != "https://ntfy.sh/from-file" || c.Alert.Click != "http://nuc:4653" {
		t.Fatalf("without env: %+v", c.Alert)
	}
	t.Setenv("AHC_ALERT_URL", "https://ntfy.sh/secret-topic")
	if c, err = Load(p); err != nil {
		t.Fatal(err)
	}
	if c.Alert.URL != "https://ntfy.sh/secret-topic" {
		t.Fatalf("env must override the file: %q", c.Alert.URL)
	}
}
