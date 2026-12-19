package config

import (
	"os"
	"strings"
	"testing"
)

func TestPermitsIsClassBased(t *testing.T) {
	none := Default()
	if none.Safety.Permits("delete") {
		t.Error("deletion must be denied by default")
	}
	if none.Safety.Permits("side_effect") {
		t.Error("side effects must be denied by default")
	}

	del := Default()
	del.Safety.AllowDelete = true
	if !del.Safety.Permits("delete") {
		t.Error("allow_delete should permit deletion")
	}
	if del.Safety.Permits("side_effect") {
		t.Error("allow_delete must not permit side effects")
	}

	side := Default()
	side.Safety.AllowSideEffects = true
	if side.Safety.Permits("delete") {
		t.Error("allow_side_effects must not permit deletion")
	}
	if !side.Safety.Permits("side_effect") {
		t.Error("allow_side_effects should permit side effects")
	}

	umbrella := Default()
	umbrella.Safety.AllowDestructive = true
	if !umbrella.Safety.Permits("delete") || !umbrella.Safety.Permits("side_effect") {
		t.Error("allow_destructive should permit both classes")
	}
}

func TestUnknownClassIsDenied(t *testing.T) {
	cfg := Default()
	cfg.Safety.AllowDelete = true
	if cfg.Safety.Permits("") || cfg.Safety.Permits("nonsense") {
		t.Error("an unrecognised class must not be permitted")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cfg := Default()
	cfg.Run.BaseURL = "ftp://x.test"
	if err := cfg.Validate(); err == nil {
		t.Error("non-http base_url should be rejected")
	}
	cfg = Default()
	cfg.Run.BaseURL = "http://x.test"
	cfg.Limits.Concurrency = 0
	if err := cfg.Validate(); err == nil {
		t.Error("zero concurrency should be rejected")
	}
}

func TestUnknownKeyIsRefusedByName(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/afford.toml"
	// concurrency belongs under [limits]; under [run] it used to be ignored.
	blob := "run_base_url = \"http://x\"\n[run]\nbase_url = \"http://127.0.0.1:1\"\nconcurrency = 2\n"
	if err := os.WriteFile(path, []byte(blob), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "run.concurrency") {
		t.Fatalf("a key in the wrong table must be refused by name: %v", err)
	}
}

func TestProfilesApplyExpectedBudgets(t *testing.T) {
	cfg := Default()
	if err := cfg.ApplyProfile("ci-smoke"); err != nil {
		t.Fatal(err)
	}
	if cfg.Run.Depth != "smoke" || cfg.Limits.MaxPages != 25 || cfg.Limits.Concurrency != 6 {
		t.Fatalf("ci-smoke profile not applied: %+v", cfg.Run)
	}
	if !cfg.Run.FailOnIncomplete || cfg.Run.A11y || cfg.Run.Keyboard {
		t.Fatalf("ci-smoke must be fast and strict about incompleteness")
	}
	cfg = Default()
	if err := cfg.ApplyProfile("ci-standard"); err != nil {
		t.Fatal(err)
	}
	if cfg.Limits.MaxPages != 100 || cfg.Limits.ProbeConcurrency != 2 {
		t.Fatalf("ci-standard profile not applied: %+v", cfg.Limits)
	}
	if cfg.Limits.NetworkIdleMS != 800 || cfg.Run.ScrollWaitMS != 150 || cfg.Run.ActionSettleMS != 700 {
		t.Fatalf("ci-standard timings wrong: idle=%d scroll=%d action=%d",
			cfg.Limits.NetworkIdleMS, cfg.Run.ScrollWaitMS, cfg.Run.ActionSettleMS)
	}
	cfg = Default()
	if err := cfg.ApplyProfile("ci-smoke"); err != nil {
		t.Fatal(err)
	}
	if cfg.Limits.NetworkIdleMS != 0 || cfg.Run.ScrollWaitMS != 0 || cfg.Run.ActionSettleMS != 500 {
		t.Fatalf("ci-smoke timings wrong: idle=%d scroll=%d action=%d",
			cfg.Limits.NetworkIdleMS, cfg.Run.ScrollWaitMS, cfg.Run.ActionSettleMS)
	}
	if err := cfg.ApplyProfile("nonsense"); err == nil {
		t.Fatal("unknown profile must fail")
	}
}

func TestValidateWaitAndShard(t *testing.T) {
	cfg := Default()
	cfg.Run.BaseURL = "http://app.test"
	cfg.Run.WaitForURL = "http://evil.test"
	cfg.Run.WaitTimeoutSecs = 1
	cfg.Run.WaitIntervalMS = 10
	if err := cfg.Validate(); err == nil {
		t.Fatal("wait_for_url on another host must be refused")
	}
	cfg = Default()
	cfg.Run.BaseURL = "http://app.test"
	cfg.Run.ShardIndex = 2
	cfg.Run.ShardTotal = 2
	if err := cfg.Validate(); err == nil {
		t.Fatal("shard index outside the shard count must be refused")
	}
}

func TestAllowsHostIsOnePolicy(t *testing.T) {
	cfg := Default()
	cfg.Run.BaseURL = "http://app.test/"
	cfg.Scope.AllowHosts = []string{"other.test"}
	if !cfg.AllowsHost("http://app.test/a") {
		t.Fatal("the configured origin must be allowed")
	}
	if !cfg.AllowsHost("http://other.test/b") {
		t.Fatal("allow_hosts must be honored")
	}
	if cfg.AllowsHost("http://evil.test/") {
		t.Fatal("an unrelated host must be refused")
	}
	cfg.MCP.AllowAnyHost = true
	if !cfg.AllowsHost("http://evil.test/") {
		t.Fatal("allow_any_host must lift the host gate")
	}
}

func TestReadOnlyRoundTrip(t *testing.T) {
	cfg := Default()
	if cfg.Run.ReadOnly {
		t.Fatal("read_only must default to false")
	}
	cfg.Run.ReadOnly = true
	dir := t.TempDir()
	path := dir + "/afford.toml"
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Run.ReadOnly {
		t.Fatal("read_only did not survive a save/load round trip")
	}
}

func TestAttachCDPValidation(t *testing.T) {
	ok := Default()
	ok.Run.BaseURL = "http://app.test"
	ok.Run.AttachCDP = "http://127.0.0.1:9222"
	ok.Run.ReadOnly = true
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid attach refused: %v", err)
	}
	for name, mutate := range map[string]func(*Config){
		"no read_only": func(c *Config) { c.Run.ReadOnly = false },
		"form auth":    func(c *Config) { c.Auth.Mode = "form" },
		"non-loopback": func(c *Config) { c.Run.AttachCDP = "http://192.0.2.1:9222" },
		"viewports":    func(c *Config) { c.Run.Viewports = [][]int{{390, 800}} },
		"profiles":     func(c *Config) { c.Auth.Profiles = []Profile{{Name: "viewer"}} },
	} {
		cfg := Default()
		cfg.Run.BaseURL = "http://app.test"
		cfg.Run.AttachCDP = "http://127.0.0.1:9222"
		cfg.Run.ReadOnly = true
		mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: attach config was accepted", name)
		}
	}
}
