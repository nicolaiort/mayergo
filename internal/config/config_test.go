package config

import (
	"testing"
	"time"
)

func TestEnvironment(t *testing.T) {
	t.Setenv("TZ", "UTC")
	t.Setenv("KOMGA_URL", "https://host/path/")
	t.Setenv("SYNC_INTERVAL", "")
	t.Setenv("SYNC_CREATE_MISSING", "true")
	t.Setenv("SYNC_APPLY", "")
	c, err := Load()
	if err != nil || c.URL != "https://host/path" || c.Interval != 30*time.Minute || !c.Create || c.Apply {
		t.Fatal(c, err)
	}
	t.Setenv("SYNC_APPLY", "true")
	t.Setenv("SYNC_CREATE_MISSING", "false")
	if c, err := Load(); err != nil || !c.Apply || c.Create {
		t.Fatal(c, err)
	}
	for name, value := range map[string]string{"KOMGA_URL": "ftp://host", "SYNC_CREATE_MISSING": "sometimes", "SYNC_INTERVAL": "0s", "SYNC_APPLY": "maybe", "TZ": "Invalid/Zone"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if _, err := Load(); err == nil {
				t.Fatal("accepted invalid value")
			}
		})
	}
}
