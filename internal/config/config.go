// Package config loads afford.toml over built-in defaults and applies CLI overrides.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/nyimbi/afford/internal/model"
)

type Config struct {
	Run     RunConfig     `toml:"run"`
	Scope   ScopeConfig   `toml:"scope"`
	Auth    AuthConfig    `toml:"auth"`
	Safety  SafetyConfig  `toml:"safety"`
	Limits  LimitsConfig  `toml:"limits"`
	MCP     MCPConfig     `toml:"mcp"`
	Uploads UploadsConfig `toml:"uploads"`
	Fields  FieldsConfig  `toml:"fields"`
	Actions ActionsConfig `toml:"actions"`
	Popups  PopupsConfig  `toml:"popups"`
	Visual  VisualConfig  `toml:"visual"`

	Readiness ReadinessConfig `toml:"readiness"`
	Policy    PolicyConfig    `toml:"policy"`
	Baseline  BaselineConfig  `toml:"baseline"`
	Privacy   PrivacyConfig   `toml:"privacy"`
	Fixtures  FixturesConfig  `toml:"fixtures"`
	Routes    RoutesConfig    `toml:"routes"`
}

// ActionsConfig runs a small fixed script before a page is scanned. It exists for
// state the crawler cannot infer: open a menu, fill a tenant field, wait for a
// shell. It never runs arbitrary JavaScript.
type ActionsConfig struct {
	Before []BeforeAction `toml:"before"`
}

type BeforeAction struct {
	Route     string `toml:"route"`
	WaitFor   string `toml:"wait_for"`
	Click     string `toml:"click"`
	Fill      string `toml:"fill"` // selector=value
	TimeoutMS int    `toml:"timeout_ms"`
}

// PrivacyConfig controls what a screenshot may show. Password fields are always
// masked; screenshots land in CI artifacts that more people can open than can
// open the app.
type PrivacyConfig struct {
	Mask []string `toml:"mask"`
}

// ScreenshotMasks returns every selector masked in every screenshot.
func (c Config) ScreenshotMasks() []string {
	out := []string{"input[type=password]"}
	out = append(out, c.Privacy.Mask...)
	return out
}

// Profile is one role in a multi-role run. The first authentication in
// [auth] is the primary role; each profile is replayed against the pages it
// found, with its own session.
type Profile struct {
	Name         string   `toml:"name"`
	Mode         string   `toml:"mode"`
	UsernameEnv  string   `toml:"username_env"`
	PasswordEnv  string   `toml:"password_env"`
	StorageState string   `toml:"storage_state"`
	Deny         []string `toml:"deny"`
}

// FixturesConfig names commands that seed and clean the data a run needs. Both
// receive AFFORD_RUN_ID and AFFORD_BASE_URL in their environment.
type FixturesConfig struct {
	Setup       string `toml:"setup"`
	Teardown    string `toml:"teardown"`
	TimeoutSecs int    `toml:"timeout_secs"`
}

// RoutesConfig enumerates URLs a link crawl cannot reach.
type RoutesConfig struct {
	Sitemap  bool     `toml:"sitemap"`
	Manifest bool     `toml:"manifest"`
	Extra    []string `toml:"extra"`
}

// ReadinessConfig tells afford when a page is done rendering. The default
// heuristic (load, quiet network, stable node count) measures a page mid-render
// whenever data arrives late; a selector is the app's own statement that it is
// ready.
type ReadinessConfig struct {
	// Selector must be visible before the page counts as ready.
	Selector string `toml:"selector"`
	// Loading selectors must be gone (hidden or detached) before the page is ready.
	Loading []string `toml:"loading"`
	// Routes overrides Selector per path glob.
	Routes    map[string]string `toml:"routes"`
	TimeoutMS int               `toml:"timeout_ms"`
}

// PolicyConfig adjusts what counts as a finding without editing the catalogue.
type PolicyConfig struct {
	// Severity maps a finding code to blocker|critical|major|minor|info|off.
	Severity map[string]string `toml:"severity"`
	// IgnoreConsole and IgnoreRequests are regexes; a console message or request
	// URL that matches never reaches an oracle (third-party noise).
	IgnoreConsole  []string `toml:"ignore_console"`
	IgnoreRequests []string `toml:"ignore_requests"`
}

// BaselineConfig is the findings baseline: known defects that must not fail the
// gate, so the gate can be switched on for an app that already has some.
type BaselineConfig struct {
	File         string `toml:"file"`
	SuppressFile string `toml:"suppress_file"`
	Disabled     bool   `toml:"disabled"`
	// Accept is set by --accept: write the current findings as the baseline.
	Accept bool `toml:"-"`
}

// VisualConfig governs screenshot comparison. Off by default: a visual gate is
// only meaningful once you have decided what a baseline is and where it lives.
type VisualConfig struct {
	Enabled            bool     `toml:"enabled"`
	UpdateBaseline     bool     `toml:"update_baseline"`
	ThresholdPct       float64  `toml:"threshold_pct"`
	Tolerance          int      `toml:"tolerance"`
	MaxDiffPixels      int      `toml:"max_diff_pixels"`
	IgnoreAntialiasing bool     `toml:"ignore_antialiasing"`
	Mask               []string `toml:"mask"`
	Ignore             []string `toml:"ignore"`
	Dir                string   `toml:"dir"`
	// UpdatePages limits baseline updates to routes matching these globs; empty
	// means --update-baseline updates every page.
	UpdatePages []string `toml:"update_pages"`
	// MaxAgeDays notes baselines older than this (0 turns it off).
	MaxAgeDays int `toml:"max_age_days"`
}

// PopupsConfig controls what happens to pages a control opens in a new tab.
type PopupsConfig struct {
	Mode         string `toml:"mode"` // capture | off
	Max          int    `toml:"max"`
	CaptureEarly bool   `toml:"capture_early"`
}

// UploadsConfig maps a file input to a fixture. Every rule is a local path or
// a name inside Dir; the browser never receives a path the operator did not
// choose, and a missing fixture degrades to a synthesized file.
type UploadsConfig struct {
	Dir        string            `toml:"dir"`
	Default    string            `toml:"default"`
	ByName     map[string]string `toml:"by_name"`
	ByAccept   map[string]string `toml:"by_accept"`
	BySelector map[string]string `toml:"by_selector"`
}

// FieldsConfig overrides the value afford submits for a field. Values are
// explicit; afford never runs JavaScript from config.
type FieldsConfig struct {
	ByName     map[string]string `toml:"by_name"`
	BySelector map[string]string `toml:"by_selector"`
}

// MCPConfig governs the agent-facing server. An agent can name any URL, so the
// host allowlist is the default; widening it is an explicit act.
type MCPConfig struct {
	AllowAnyHost    bool `toml:"allow_any_host"`
	CallTimeoutSecs int  `toml:"call_timeout_secs"`
	MaxControls     int  `toml:"max_controls"`
	DefaultReadOnly bool `toml:"default_read_only"`
}

type RunConfig struct {
	BaseURL     string `toml:"base_url"`
	Out         string `toml:"out"`
	Profile     string `toml:"profile"`
	Depth       string `toml:"depth"`
	Headful     bool   `toml:"headful"`
	Viewport    []int  `toml:"viewport"`
	Seed        int64  `toml:"seed"`
	EmbedImages bool   `toml:"embed_images"`
	Browser     string `toml:"browser"`
	TimeoutSecs int    `toml:"timeout_secs"`
	// FailOnIncomplete turns a partial run (budget or deadline) into exit 3.
	FailOnIncomplete bool `toml:"fail_on_incomplete"`
	// ReadOnly captures and crawls without probing controls or submitting forms.
	ReadOnly bool `toml:"read_only"`
	// AttachCDP reuses a running Chrome over the DevTools protocol instead of
	// launching a browser. It is read-only and loopback-only.
	AttachCDP string `toml:"attach_cdp"`
	// WaitForURL and WaitTimeoutSecs poll the app before the browser starts.
	WaitForURL      string `toml:"wait_for_url"`
	WaitTimeoutSecs int    `toml:"wait_timeout_secs"`
	WaitIntervalMS  int    `toml:"wait_interval_ms"`
	// Capture switches control per-page work.
	Screenshot     bool `toml:"screenshot"`
	ScrollCapture  bool `toml:"scroll_capture"`
	StabilityCheck bool `toml:"stability_check"`
	TextAudit      bool `toml:"text_audit"`
	ImageAudit     bool `toml:"image_audit"`
	CheckLinks     bool `toml:"check_links"`
	// DedupeLinks verifies a repeated equivalent link over HTTP instead of
	// clicking it once per page.
	DedupeLinks bool `toml:"dedupe_links"`
	// Audit sampling; 0 means every unique template.
	A11ySample      int      `toml:"a11y_sample"`
	KeyboardSample  int      `toml:"keyboard_sample"`
	KeyboardMaxTabs int      `toml:"keyboard_max_tabs"`
	AxeTags         []string `toml:"axe_tags"`
	ScrollWaitMS    int      `toml:"scroll_wait_ms"`
	ActionSettleMS  int      `toml:"action_settle_ms"`
	// Diff-targeted scans and sharding.
	ChangedRoutesFile string `toml:"changed_routes_file"`
	MaxRoutesFromDiff int    `toml:"max_routes_from_diff"`
	Discover          bool   `toml:"discover"`
	ShardIndex        int    `toml:"shard_index"`
	ShardTotal        int    `toml:"shard_total"`
	// Network controls.
	Proxy             string            `toml:"proxy"`
	IgnoreHTTPSErrors *bool             `toml:"ignore_https_errors"`
	BlockHosts        []string          `toml:"block_hosts"`
	ExtraHeaders      map[string]string `toml:"extra_headers"`
	// Confirm re-probes a control that produced a suspect finding once from a
	// fresh load; a finding that does not reproduce is reported as unconfirmed
	// and does not fail the gate.
	Confirm bool `toml:"confirm"`
	// Reveal is how many newly visible controls a single click may add to the
	// probe queue (menu items, dialog buttons). 0 turns the rescan off.
	Reveal int `toml:"reveal"`
	// ScrollSteps bounds scroll-to-load before each scan; 0 turns it off.
	ScrollSteps int `toml:"scroll_steps"`
	// A11y runs the bounded axe-core rule set on each page; Keyboard runs the
	// Tab pass; Text and Images run the rendered-text and broken-image oracles.
	A11y     bool `toml:"a11y"`
	Keyboard bool `toml:"keyboard"`
	// Viewports are extra [width, height] pairs captured after the primary
	// viewport: screenshot, overflow and visual baseline only, no probing.
	Viewports [][]int `toml:"viewports"`
}

type ScopeConfig struct {
	Include    []string `toml:"include"`
	Exclude    []string `toml:"exclude"`
	AllowHosts []string `toml:"allow_hosts"`
}

type AuthConfig struct {
	Mode               string            `toml:"mode"`
	RefreshLimit       int               `toml:"refresh_limit"`
	RefreshOnStatuses  []int             `toml:"refresh_on_statuses"`
	LoginURL           string            `toml:"login_url"`
	UsernameField      string            `toml:"username_field"`
	PasswordField      string            `toml:"password_field"`
	SubmitSelector     string            `toml:"submit_selector"`
	StorageState       string            `toml:"storage_state"`
	Script             string            `toml:"script"`
	SuccessURLContains string            `toml:"success_url_contains"`
	UsernameEnv        string            `toml:"username_env"`
	PasswordEnv        string            `toml:"password_env"`
	ExtraHeaders       map[string]string `toml:"extra_headers"`
	LoginPathPatterns  []string          `toml:"login_path_patterns"`
	Profiles           []Profile         `toml:"profiles"`
}

type SafetyConfig struct {
	// AllowDestructive is the umbrella grant: it covers both classes below,
	// and remains the shorthand for "I know what this will do".
	AllowDestructive bool `toml:"allow_destructive"`
	// AllowDelete permits controls that delete or erase data.
	AllowDelete bool `toml:"allow_delete"`
	// AllowSideEffects permits irreversible actions that are not deletion:
	// paying, sending, publishing, approving, logging out.
	AllowSideEffects bool     `toml:"allow_side_effects"`
	SubmitForms      bool     `toml:"submit_forms"`
	ExtraDestructive []string `toml:"extra_destructive"`
	// MutationHosts lists host globs where afford may submit forms or click
	// granted controls. Empty means the built-in non-production set; "*" lifts
	// the guard.
	MutationHosts []string `toml:"mutation_hosts"`
}

// DefaultMutationHosts are hosts a test run may safely write to: loopback,
// private networks, and conventionally non-production names.
var DefaultMutationHosts = []string{
	"localhost", "127.*", "[::1]", "10.*", "192.168.*", "172.16.*", "172.17.*", "172.18.*",
	"172.19.*", "172.2?.*", "172.30.*", "172.31.*", "*.localhost", "*.test", "*.local",
	"*.internal", "*.lan", "staging.*", "*.staging.*", "stage.*", "*.stage.*", "dev.*",
	"*.dev.*", "qa.*", "*.qa.*", "uat.*", "*.uat.*", "test.*", "*.test.*", "preview.*",
	"*-staging.*", "*-stage.*", "*-dev.*", "*-qa.*", "*-uat.*", "*-test.*",
}

// Mutates reports whether this configuration would write to the application:
// submit forms or click anything in a granted class.
func (s SafetyConfig) Mutates() bool {
	return s.SubmitForms || s.AllowDestructive || s.AllowDelete || s.AllowSideEffects
}

// MutationAllowed reports whether host (no port) may be written to.
func (s SafetyConfig) MutationAllowed(host string) bool {
	list := s.MutationHosts
	if len(list) == 0 {
		list = DefaultMutationHosts
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, pat := range list {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if pat == "*" {
			return true
		}
		if ok, _ := path.Match(pat, host); ok {
			return true
		}
	}
	return false
}

// CheckMutationGuard returns an error when the config would write to a host
// the allowlist does not cover. This is the production guard: a crawl that
// submits forms against a live site creates real rows.
func (c Config) CheckMutationGuard() error {
	if !c.Safety.Mutates() {
		return nil
	}
	u, err := url.Parse(c.Run.BaseURL)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	if c.Safety.MutationAllowed(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("refusing to write to %s: it is not in [safety] mutation_hosts "+
		"(default: localhost, private ranges, *.test, *.local, staging/dev/qa names). "+
		"Use --no-submit for a read-only run, or set mutation_hosts = [\"%s\"] to allow this host, "+
		"or [\"*\"] to lift the guard", u.Hostname(), u.Hostname())
}

// Permits reports whether the configured grants cover a permission class.
func (s SafetyConfig) Permits(kind string) bool {
	if s.AllowDestructive {
		return true
	}
	switch kind {
	case "delete":
		return s.AllowDelete
	case "side_effect":
		return s.AllowSideEffects
	}
	return false
}

type LimitsConfig struct {
	MaxPages                int `toml:"max_pages"`
	MaxDepth                int `toml:"max_depth"`
	MaxInstancesPerTemplate int `toml:"max_instances_per_template"`
	MaxControlsPerPage      int `toml:"max_controls_per_page"`
	MaxFormsPerPage         int `toml:"max_forms_per_page"`
	Concurrency             int `toml:"concurrency"`
	NavigationTimeoutMS     int `toml:"navigation_timeout_ms"`
	ProbeTimeoutMS          int `toml:"probe_timeout_ms"`
	SettleMS                int `toml:"settle_ms"`
	QuietMS                 int `toml:"quiet_ms"`
	NetworkIdleMS           int `toml:"network_idle_ms"`
	MaxLinkChecks           int `toml:"max_link_checks"`
	ProbeConcurrency        int `toml:"probe_concurrency"`
}

func Default() Config {
	return Config{
		Run: RunConfig{
			Out: ".afford", Profile: "thorough", Depth: "standard", Viewport: []int{1280, 900},
			Browser: "chromium", TimeoutSecs: 900, Confirm: true,
			Reveal: 4, ScrollSteps: 5, A11y: true, Keyboard: true,
			WaitIntervalMS: 1000, Screenshot: true, ScrollCapture: true,
			StabilityCheck: true, TextAudit: true, ImageAudit: true,
			KeyboardMaxTabs: 120, ScrollWaitMS: 250, ActionSettleMS: 1000, DedupeLinks: true,
			MaxRoutesFromDiff: 50,
			AxeTags:           []string{"wcag2a", "wcag2aa", "wcag21a", "wcag21aa"},
		},
		Scope: ScopeConfig{
			Include: []string{"/**"},
			Exclude: []string{"/logout", "/signout", "/sign-out", "/api/**"},
		},
		Auth: AuthConfig{
			Mode: "none", LoginURL: "/login", RefreshLimit: 3,
			RefreshOnStatuses: []int{401, 403},
			UsernameEnv:       "AFFORD_USERNAME", PasswordEnv: "AFFORD_PASSWORD",
			LoginPathPatterns: []string{"login", "signin", "sign-in", "auth", "sso"},
		},
		Safety: SafetyConfig{SubmitForms: true},
		Limits: LimitsConfig{
			MaxPages: 200, MaxDepth: 4, MaxInstancesPerTemplate: 3,
			MaxControlsPerPage: 80, MaxFormsPerPage: 8, Concurrency: 3,
			NavigationTimeoutMS: 15000, ProbeTimeoutMS: 8000,
			SettleMS: 1200, QuietMS: 350, NetworkIdleMS: 1200,
			MaxLinkChecks: 200, ProbeConcurrency: 1,
		},
		MCP:       MCPConfig{CallTimeoutSecs: 120, MaxControls: 40},
		Uploads:   UploadsConfig{},
		Popups:    PopupsConfig{Mode: "capture", Max: 5, CaptureEarly: true},
		Visual:    VisualConfig{ThresholdPct: 0.1, Tolerance: 12, IgnoreAntialiasing: true, Dir: ".afford/baselines", MaxAgeDays: 90},
		Readiness: ReadinessConfig{TimeoutMS: 8000},
		Baseline:  BaselineConfig{File: ".afford/findings-baseline.json", SuppressFile: "afford.suppress.toml"},
	}
}

func isLoopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ApplyProfile applies a named preset. Explicit CLI flags are applied after
// this so they still win.
func (c *Config) ApplyProfile(profile string) error {
	c.Run.Profile = profile
	switch profile {
	case "", "thorough":
		c.Run.Profile = "thorough"
		return nil
	case "ci-standard":
		c.Run.Depth = "standard"
		c.Run.Confirm = true
		c.Run.ScrollSteps = 2
		c.Run.A11y = true
		c.Run.Keyboard = true
		c.Run.TimeoutSecs = 900
		c.Run.FailOnIncomplete = false
		c.Run.StabilityCheck = false
		c.Run.ScrollCapture = true
		c.Run.KeyboardMaxTabs = 60
		c.Limits.MaxPages = 100
		c.Limits.MaxDepth = 3
		c.Limits.MaxControlsPerPage = 50
		c.Limits.MaxFormsPerPage = 5
		c.Limits.Concurrency = 6
		c.Limits.SettleMS = 800
		c.Limits.QuietMS = 200
		c.Limits.NavigationTimeoutMS = 12000
		c.Limits.ProbeTimeoutMS = 6000
		c.Limits.NetworkIdleMS = 800
		c.Limits.ProbeConcurrency = 2
		c.Run.ScrollWaitMS = 150
		c.Run.ActionSettleMS = 700
		return nil
	case "ci-smoke":
		c.Run.Depth = "smoke"
		c.Run.Confirm = false
		c.Run.ScrollSteps = 0
		c.Run.A11y = false
		c.Run.Keyboard = false
		c.Run.TimeoutSecs = 300
		c.Run.FailOnIncomplete = true
		c.Run.StabilityCheck = false
		c.Run.ScrollCapture = false
		c.Limits.MaxPages = 25
		c.Limits.MaxDepth = 2
		c.Limits.MaxControlsPerPage = 25
		c.Limits.MaxFormsPerPage = 3
		c.Limits.Concurrency = 6
		c.Limits.SettleMS = 500
		c.Limits.QuietMS = 100
		c.Limits.NavigationTimeoutMS = 10000
		c.Limits.ProbeTimeoutMS = 5000
		c.Limits.NetworkIdleMS = 0
		c.Limits.ProbeConcurrency = 2
		c.Run.ScrollWaitMS = 0
		c.Run.ActionSettleMS = 500
		return nil
	}
	return fmt.Errorf("unknown run.profile %q (thorough, ci-standard, ci-smoke)", profile)
}

func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		md, err := toml.DecodeFile(path, &cfg)
		if err != nil {
			return cfg, fmt.Errorf("read %s: %w", path, err)
		}
		// A key in the wrong table is a setting that reads as applied and is
		// not: `[run] concurrency` was inert for months because the field lives
		// under [limits]. Refuse it by name instead of silently ignoring it.
		if keys := md.Undecoded(); len(keys) > 0 {
			names := make([]string, 0, len(keys))
			for _, k := range keys {
				names = append(names, k.String())
			}
			return cfg, fmt.Errorf("%s: unknown key(s): %s", path, strings.Join(names, ", "))
		}
	}
	// Validation is the caller's job: CLI flags such as --base-url are applied
	// after loading, and a config with no base_url is valid until they run.
	return cfg, nil
}

func (c *Config) Validate() error {
	var problems []string
	c.Run.BaseURL = strings.TrimRight(strings.TrimSpace(c.Run.BaseURL), "/")
	if !strings.HasPrefix(c.Run.BaseURL, "http://") && !strings.HasPrefix(c.Run.BaseURL, "https://") {
		problems = append(problems, "run.base_url must be an http(s) URL")
	}
	switch c.Run.Depth {
	case "smoke", "standard", "deep":
	default:
		problems = append(problems, "run.depth must be smoke, standard or deep")
	}
	switch strings.ToLower(c.Run.Browser) {
	case "", "chromium", "firefox", "webkit":
	default:
		problems = append(problems, "run.browser must be chromium, firefox or webkit")
	}
	switch c.Popups.Mode {
	case "capture", "off":
	default:
		problems = append(problems, "popups.mode must be capture or off")
	}
	switch c.Auth.Mode {
	case "none", "form", "basic", "bearer", "storage", "script":
	default:
		problems = append(problems, "auth.mode must be none|form|basic|bearer|storage|script")
	}
	switch c.Run.Profile {
	case "thorough", "ci-standard", "ci-smoke":
	default:
		problems = append(problems, "run.profile must be thorough|ci-standard|ci-smoke")
	}
	if c.Auth.Mode == "script" && strings.TrimSpace(c.Auth.Script) == "" {
		problems = append(problems, "auth.script is required when auth.mode = \"script\"")
	}
	if c.Run.AttachCDP != "" {
		u, err := url.Parse(c.Run.AttachCDP)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			problems = append(problems, "run.attach_cdp must be an absolute http(s) URL")
		} else if !isLoopbackHost(u.Hostname()) {
			problems = append(problems, "run.attach_cdp must point at a loopback host")
		}
		if !c.Run.ReadOnly {
			problems = append(problems, "run.attach_cdp requires run.read_only = true")
		}
		if c.Auth.Mode != "none" {
			problems = append(problems, "run.attach_cdp requires auth.mode = none")
		}
		if len(c.Run.Viewports) > 0 {
			problems = append(problems, "run.attach_cdp does not support run.viewports")
		}
		if len(c.Auth.Profiles) > 0 {
			problems = append(problems, "run.attach_cdp does not support auth.profiles")
		}
	}
	if c.Run.WaitTimeoutSecs < 0 {
		problems = append(problems, "run.wait_timeout_secs must be >= 0")
	}
	if c.Run.WaitTimeoutSecs > 0 && c.Run.WaitIntervalMS <= 0 {
		problems = append(problems, "run.wait_interval_ms must be > 0 when wait_timeout_secs is set")
	}
	if c.Run.WaitForURL != "" {
		u, err := url.Parse(c.Run.WaitForURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			problems = append(problems, "run.wait_for_url must be an absolute http(s) URL")
		}
	}
	if c.Run.ShardTotal > 0 {
		if c.Run.ShardIndex < 0 {
			problems = append(problems, "run.shard_index must be >= 0 when run.shard_total is set")
		}
		if c.Run.ShardIndex >= c.Run.ShardTotal {
			problems = append(problems, "run.shard_index must be less than run.shard_total")
		}
	} else if c.Run.ShardIndex > 0 {
		problems = append(problems, "run.shard_total must be set when run.shard_index is used")
	}
	if c.Run.WaitForURL != "" {
		target, terr := url.Parse(c.Run.WaitForURL)
		base, berr := url.Parse(c.Run.BaseURL)
		if terr == nil && berr == nil && !strings.EqualFold(target.Host, base.Host) {
			allowed := false
			for _, host := range c.Scope.AllowHosts {
				if strings.EqualFold(host, target.Host) {
					allowed = true
					break
				}
			}
			if !allowed {
				problems = append(problems, "run.wait_for_url must share the base URL host or appear in scope.allow_hosts")
			}
		}
	}
	if c.Limits.NetworkIdleMS < 0 || c.Run.ScrollWaitMS < 0 || c.Run.ActionSettleMS < 0 {
		problems = append(problems, "settle timings must be >= 0")
	}
	if len(c.Run.Viewport) != 2 || c.Run.Viewport[0] < 320 || c.Run.Viewport[1] < 320 {
		problems = append(problems, "run.viewport must be [width, height] of at least 320")
	}
	if c.Limits.Concurrency < 1 {
		problems = append(problems, "limits.concurrency must be at least 1")
	}
	if c.Limits.MaxPages < 1 {
		problems = append(problems, "limits.max_pages must be at least 1")
	}
	if c.Run.TimeoutSecs < 0 {
		problems = append(problems, "run.timeout_secs must be >= 0")
	}
	if c.MCP.CallTimeoutSecs < 0 {
		problems = append(problems, "mcp.call_timeout_secs must be >= 0")
	}
	if c.Visual.ThresholdPct < 0 {
		problems = append(problems, "visual.threshold_pct must be >= 0")
	}
	for code, level := range c.Policy.Severity {
		if _, ok := model.Catalogue[code]; !ok {
			problems = append(problems, "policy.severity: unknown finding code "+code)
		}
		switch level {
		case "blocker", "critical", "major", "minor", "info", "off":
		default:
			problems = append(problems, "policy.severity."+code+" must be blocker|critical|major|minor|info|off")
		}
	}
	for _, pat := range append(append([]string(nil), c.Policy.IgnoreConsole...), c.Policy.IgnoreRequests...) {
		if _, err := regexp.Compile(pat); err != nil {
			problems = append(problems, "policy ignore pattern "+pat+": "+err.Error())
		}
	}
	if c.Readiness.TimeoutMS < 0 {
		problems = append(problems, "readiness.timeout_ms must be >= 0")
	}
	if c.MCP.MaxControls < 1 {
		problems = append(problems, "mcp.max_controls must be at least 1")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

const Example = `# afford.toml — copy next to the app you are testing.

[run]
base_url = "http://localhost:3000"
profile = "thorough"     # thorough | ci-standard | ci-smoke
depth = "standard"        # smoke | standard | deep
concurrency = 3
timeout_secs = 900        # hard wall for CI
# fail_on_incomplete = false
# wait_timeout_secs = 0
# wait_for_url = "http://localhost:3000/health"
# wait_interval_ms = 1000
# viewport = [1280, 900]

[scope]
include = ["/**"]
exclude = ["/logout", "/signout", "/api/**"]

[auth]
mode = "none"             # none | form | basic | bearer | storage | script
# script = "scripts/login.sh"   # mode=script: must write $AFFORD_STORAGE_STATE
# login_url = "/login"
# username_field = "input[name=email]"
# password_field = "input[type=password]"
# storage_state = ".afford/state/session.json"

[safety]
submit_forms = true       # may create or change data by submitting forms
allow_delete = false      # click controls that delete or erase data
allow_side_effects = false # click pay/send/publish/logout/approve controls
allow_destructive = false  # umbrella: sets both grants above
extra_destructive = []

[visual]
enabled = false           # compare screenshots against .afford/baselines
threshold_pct = 0.1       # percent of pixels that may differ
tolerance = 12            # per-channel difference treated as identical
ignore_antialiasing = true
# max_diff_pixels = 100
# mask = [".timestamp", ".live-indicator"]
# ignore = ["/admin/**"]
# dir = ".afford/baselines"

[readiness]
# The app's own statement that it has finished rendering.
# selector = "[data-ready]"
# loading = [".spinner", "[aria-busy=true]"]
# timeout_ms = 8000
# [readiness.routes]
# "/reports/**" = "#chart-rendered"

[policy]
# Re-label or silence a check for this app.
# [policy.severity]
# E_UUID_EXPOSED = "major"
# E_NO_TITLE = "off"
# ignore_console = ["googletagmanager", "Failed to load resource.*analytics"]
# ignore_requests = ["^https://(www\\.)?google-analytics\\.com/"]

[baseline]
# afford run --accept writes this file; later runs fail only on new findings.
file = ".afford/findings-baseline.json"
suppress_file = "afford.suppress.toml"

[popups]
mode = "capture"          # capture | off
max = 5

[actions]
# [[actions.before]]
# route = "/checkout/**"
# wait_for = "#ready"
# click = "#open-details"
# fill = "#email=qa@example.com"

[fields]
# Explicit valid values for fields the derived battery cannot satisfy.
# [fields.by_name]
# email = "qa@example.com"
# [fields.by_selector]
# "#tenant" = "acme"

[uploads]
# dir = "fixtures/uploads"
# default = "sample.pdf"
# [uploads.by_name]
# avatar = "avatar.png"
# [uploads.by_accept]
# "application/pdf" = "sample.pdf"
# [uploads.by_selector]
# "#avatar" = "avatar.png"

[mcp]
# The agent-facing server refuses URLs outside the configured origin unless
# this is true. Do not widen it for a server an LLM can drive.
allow_any_host = false
call_timeout_secs = 120
max_controls = 40
`

// Save writes the effective configuration, for `afford resume` and for CI
// artifacts that need to show exactly what was run.
func Save(path string, cfg Config) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := toml.NewEncoder(f)
	enc.Indent = ""
	return enc.Encode(cfg)
}
