package report

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nyimbi/afford/internal/model"
)

// writeAgentCard leaves the run directory with a paste-ready observation card.
// It is read-only guidance; the card never contains credentials or a token.
func writeAgentCard(baseDir string, summary model.Summary) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# afford run %s\n\n", summary.RunID)
	fmt.Fprintf(&b, "Base URL: %s\n\n", summary.BaseURL)
	b.WriteString("This run is **read-only** to observe. The agent can read evidence, ")
	b.WriteString("watch progress, and fetch screenshots, but cannot start a browser or mutate the app.\n\n")
	b.WriteString("## Observe with curl\n\n")
	b.WriteString("```sh\n")
	outRoot := filepath.Dir(filepath.Dir(baseDir))
	fmt.Fprintf(&b, "afford serve --out %s\n", outRoot)
	b.WriteString("# paste the printed URL; it is tokenized and read-only\n")
	fmt.Fprintf(&b, "# events:  GET <url>/runs/%s/events?since=0\n", summary.RunID)
	fmt.Fprintf(&b, "# wait:    GET <url>/runs/%s/wait?since=0&timeout=60\n", summary.RunID)
	b.WriteString("```\n\n")
	b.WriteString("## Or use MCP\n\n")
	b.WriteString("```sh\nafford mcp --config afford.toml\n```\n\n")
	b.WriteString("## Artifacts\n\n")
	for _, name := range []string{"report.html", "report.json", "summary.json", "junit.xml", "results.sarif"} {
		if _, err := os.Stat(filepath.Join(baseDir, name)); err == nil {
			fmt.Fprintf(&b, "- `%s`\n", name)
		}
	}
	b.WriteString("\n## Counts\n\n")
	for _, level := range []model.Severity{model.Blocker, model.Critical, model.Major, model.Minor, model.Info} {
		fmt.Fprintf(&b, "- %s: %d\n", level, summary.Counts[level])
	}
	return os.WriteFile(filepath.Join(baseDir, "agent.md"), []byte(b.String()), 0o644)
}
