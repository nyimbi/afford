package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
)

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var configPath, baseURL, profile string
	fs.StringVar(&configPath, "config", "", "TOML configuration file")
	fs.StringVar(&configPath, "c", "", "alias for --config")
	fs.StringVar(&baseURL, "base-url", "", "target application")
	fs.StringVar(&baseURL, "u", "", "alias for --base-url")
	fs.StringVar(&profile, "profile", "", "thorough | ci-standard | ci-smoke")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Printf("FAIL config: %v\n", err)
		return 3
	}
	if baseURL != "" {
		cfg.Run.BaseURL = baseURL
	}
	if profile != "" {
		cfg.Run.Profile = profile
	}
	if err := cfg.ApplyProfile(cfg.Run.Profile); err != nil {
		fmt.Printf("FAIL profile: %v\n", err)
		return 3
	}
	if err := cfg.Validate(); err != nil {
		fmt.Printf("FAIL config: %v\n", err)
		return 3
	}
	failed := false
	pass := func(name, detail string) { fmt.Printf("PASS %-10s %s\n", name, detail) }
	fail := func(name, detail string) {
		failed = true
		fmt.Printf("FAIL %-10s %s\n", name, detail)
	}

	host, err := browser.New(cfg)
	if err != nil {
		fail("browser", err.Error())
	} else {
		host.Close()
		pass("browser", fmt.Sprintf("%s launched", cfg.Run.Browser))
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(cfg.Run.BaseURL)
	if err != nil {
		fail("app", fmt.Sprintf("%s: %v", cfg.Run.BaseURL, err))
	} else {
		_ = resp.Body.Close()
		pass("app", fmt.Sprintf("%s returned HTTP %d", cfg.Run.BaseURL, resp.StatusCode))
	}

	dir := cfg.Run.Out
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail("output", err.Error())
	} else {
		probe := filepath.Join(dir, ".doctor-write-test")
		if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
			fail("output", err.Error())
		} else {
			_ = os.Remove(probe)
			pass("output", dir+" is writable")
		}
	}
	if failed {
		return 3
	}
	return 0
}
