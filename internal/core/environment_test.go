package core

import (
	"path/filepath"
	"testing"
)

func TestTransitionEnvironmentUsesBothPrefixesWithNewNameFirst(t *testing.T) {
	legacy, current := t.TempDir(), t.TempDir()
	t.Setenv("SINDRI_DATA_DIR", legacy)
	t.Setenv("PIZDUK_DATA_DIR", current)
	t.Setenv("SINDRI_LOG_DIR", legacy)
	t.Setenv("PIZDUK_LOG_DIR", "")
	t.Setenv("PIZDUK_CONFIG_DIR", current)
	t.Setenv("SINDRI_HOST_ROOT", filepath.Join(legacy, "host")+string(filepath.Separator))
	t.Setenv("PIZDUK_HOST_ROOT", "")
	env := NewEnvironment("test", "1", "test")
	if env.DataDir != current || env.LogDir != legacy || env.ConfigDir != current || env.HostRoot != filepath.Join(legacy, "host") {
		t.Fatalf("unexpected transition paths: %+v", env)
	}
}
