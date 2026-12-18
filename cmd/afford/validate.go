package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/nyimbi/afford/internal/config"
)

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var configPath, baseURL, profile, failOn string
	fs.StringVar(&configPath, "config", "", "TOML configuration file")
	fs.StringVar(&configPath, "c", "", "alias for --config")
	fs.StringVar(&baseURL, "base-url", "", "target application")
	fs.StringVar(&baseURL, "u", "", "alias for --base-url")
	fs.StringVar(&profile, "profile", "", "thorough | ci-standard | ci-smoke")
	fs.StringVar(&failOn, "fail-on", "critical", "blocker|critical|major|minor|info|never")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if baseURL != "" {
		cfg.Run.BaseURL = baseURL
	}
	if profile != "" {
		cfg.Run.Profile = profile
	}
	if err := cfg.ApplyProfile(cfg.Run.Profile); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if !validFailOn(failOn) {
		fmt.Fprintln(os.Stderr, "afford: --fail-on must be one of blocker, critical, major, minor, info, never")
		return 2
	}
	if err := cfg.CheckMutationGuard(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: warning: %v\n", err)
	}
	fmt.Println("ok: config is valid")
	fmt.Printf("base_url: %s\n", cfg.Run.BaseURL)
	fmt.Printf("profile: %s\n", cfg.Run.Profile)
	fmt.Printf("depth: %s\n", cfg.Run.Depth)
	fmt.Printf("max_pages: %d\n", cfg.Limits.MaxPages)
	fmt.Printf("max_depth: %d\n", cfg.Limits.MaxDepth)
	fmt.Printf("concurrency: %d\n", cfg.Limits.Concurrency)
	fmt.Printf("fail_on: %s\n", failOn)
	fmt.Printf("fail_on_incomplete: %v\n", cfg.Run.FailOnIncomplete)
	return 0
}
