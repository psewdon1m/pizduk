package core

import (
	"path/filepath"
	"testing"
)

func TestEnvironmentUsesCanonicalSettings(t *testing.T) {
	legacy, current := t.TempDir(), t.TempDir()
	t.Setenv("SINDRI_DATA_DIR", legacy)
	t.Setenv("PIZDUK_DATA_DIR", current)
	t.Setenv("SINDRI_LOG_DIR", legacy)
	t.Setenv("PIZDUK_LOG_DIR", "")
	t.Setenv("PIZDUK_CONFIG_DIR", current)
	t.Setenv("PIZDUK_HOST_ROOT", filepath.Join(current, "host")+string(filepath.Separator))
	env := NewEnvironment("test", "1", "test")
	if env.DataDir != current || env.LogDir == legacy || env.ConfigDir != current || env.HostRoot != filepath.Join(current, "host") {
		t.Fatalf("unexpected runtime paths: %+v", env)
	}
}
