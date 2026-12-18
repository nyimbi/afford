package auth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nyimbi/afford/internal/config"
)

func scriptConfig(t *testing.T, body string) config.Config {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "login.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test/"
	cfg.Auth.Mode = "script"
	cfg.Auth.Script = script
	cfg.Auth.StorageState = filepath.Join(dir, "state.json")
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestScriptAuthWritesStorageState(t *testing.T) {
	cfg := scriptConfig(t, `printf '{"cookies":[],"origins":[]}' > "$AFFORD_STORAGE_STATE"`)
	state, err := runAuthScript(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if state != cfg.Auth.StorageState {
		t.Fatalf("state path = %q, want %q", state, cfg.Auth.StorageState)
	}
	if info, err := os.Stat(state); err != nil || info.Size() == 0 {
		t.Fatalf("script auth did not write usable storage state: %v", err)
	}
}

func TestScriptAuthRequiresStorageState(t *testing.T) {
	cfg := scriptConfig(t, `exit 0`)
	if _, err := runAuthScript(cfg); err == nil {
		t.Fatal("a script that writes no storage state must fail")
	}
}

func TestScriptModeAuthenticate(t *testing.T) {
	cfg := scriptConfig(t, `printf '{"cookies":[],"origins":[]}' > "$AFFORD_STORAGE_STATE"`)
	result, err := Authenticate(nil, cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.StatePath != cfg.Auth.StorageState || result.Refresh == nil {
		t.Fatalf("script mode did not return a usable session: %+v", result)
	}
	if _, err := os.Stat(result.StatePath); err != nil {
		t.Fatal(err)
	}
	refreshed, err := result.Refresh()
	if err != nil || refreshed.StatePath != cfg.Auth.StorageState {
		t.Fatalf("script refresh failed: %+v %v", refreshed, err)
	}
}
