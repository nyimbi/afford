package config

import (
	"net/url"
	"strings"
)

// AllowsHost is the shared host-allowlist decision. An agent can name any URL;
// the MCP server and the checker both call this so they cannot drift.
func (c Config) AllowsHost(raw string) bool {
	if c.MCP.AllowAnyHost {
		return true
	}
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" {
		return false
	}
	base, err := url.Parse(c.Run.BaseURL)
	if err == nil && strings.EqualFold(target.Host, base.Host) && target.Scheme == base.Scheme {
		return true
	}
	for _, host := range c.Scope.AllowHosts {
		if strings.EqualFold(host, target.Host) {
			return true
		}
	}
	return false
}

// AllowsMutation wraps the production mutation guard.
func (c Config) AllowsMutation(host string) bool { return c.Safety.MutationAllowed(host) }

// AllowsDestructive reports whether the configured grants cover a class.
func (c Config) AllowsDestructive(kind string) bool { return c.Safety.Permits(kind) }
