package config

import (
	"testing"
	"time"
)

func TestEnvironment(t *testing.T) {
	t.Setenv("KOMGA_URL", "https://host/path/")
	t.Setenv("SYNC_INTERVAL", "")
	t.Setenv("SYNC_CREATE_MISSING", "")
	c, err := Load()
	if err != nil || c.URL != "https://host/path" || c.Interval != 30*time.Minute || c.Create {
		t.Fatal(c, err)
	}
	for name, value := range map[string]string{"KOMGA_URL": "ftp://host", "SYNC_CREATE_MISSING": "sometimes", "SYNC_INTERVAL": "0s"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if _, err := Load(); err == nil {
				t.Fatal("accepted invalid value")
			}
		})
	}
}
