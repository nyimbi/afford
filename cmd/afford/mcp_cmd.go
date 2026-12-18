package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/mcpserver"
)

func cmdMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var baseURL, configPath, out, profile, authMode, loginURL, storageState string
	var allowDestructive, allowDelete, allowSideEffects, allowAnyHost bool

	fs.StringVar(&baseURL, "base-url", "", "origin the server may open")
	fs.StringVar(&baseURL, "u", "", "alias for --base-url")
	fs.StringVar(&configPath, "config", "", "TOML configuration file")
	fs.StringVar(&configPath, "c", "", "alias for --config")
	fs.StringVar(&out, "out", "", "artifact directory")
	fs.StringVar(&out, "o", "", "alias for --out")
	fs.StringVar(&profile, "profile", "", "thorough | ci-standard | ci-smoke")
	fs.StringVar(&authMode, "auth", "", "none | form | basic | bearer | storage")
	fs.StringVar(&loginURL, "login-url", "", "login page path")
	fs.StringVar(&storageState, "storage-state", "", "reuse a saved session")
	fs.BoolVar(&allowDestructive, "allow-destructive", false, "let the agent click destructive controls (both grants below)")
	fs.BoolVar(&allowDelete, "allow-delete", false, "let the agent click controls that delete or erase data")
	fs.BoolVar(&allowSideEffects, "allow-side-effects", false, "let the agent click pay/send/publish/logout controls")
	fs.BoolVar(&allowAnyHost, "allow-any-host", false, "drop the SSRF host allowlist")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if profile != "" {
		cfg.Run.Profile = profile
	}
	if err := cfg.ApplyProfile(cfg.Run.Profile); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if baseURL != "" {
		cfg.Run.BaseURL = baseURL
	}
	if out != "" {
		cfg.Run.Out = out
	}
	if authMode != "" {
		cfg.Auth.Mode = authMode
	}
	if loginURL != "" {
		cfg.Auth.LoginURL = loginURL
	}
	if storageState != "" {
		cfg.Auth.StorageState = storageState
	}
	if allowDestructive {
		cfg.Safety.AllowDestructive = true
	}
	if allowDelete {
		cfg.Safety.AllowDelete = true
	}
	if allowSideEffects {
		cfg.Safety.AllowSideEffects = true
	}
	if allowAnyHost {
		cfg.MCP.AllowAnyHost = true
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	server := mcpserver.New(cfg, version)
	if err := server.Run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "afford: mcp server: %v\n", err)
		return 3
	}
	return 0
}
