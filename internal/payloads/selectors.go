package payloads

import (
	"strings"

	"github.com/nyimbi/afford/internal/model"
)

// MatchesSelector covers the small selector subset useful for field/upload
// overrides: #id, [name="x"], input[name="x"], tag#id, and tag[name="x"].
// Anything else is treated as an exact name/id match.
func MatchesSelector(el model.Element, selector string) bool {
	s := strings.TrimSpace(selector)
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "#") {
		return el.ID != "" && el.ID == strings.TrimPrefix(s, "#")
	}
	name := ""
	if i := strings.Index(s, "name="); i >= 0 {
		name = strings.Trim(s[i+5:], `"' ]`)
		if j := strings.IndexAny(name, `"'`); j >= 0 {
			name = name[:j]
		}
		if name != "" && (name == el.NameAttr || name == el.ID) {
			return true
		}
	}
	if name := strings.Trim(s, `"'`); name == el.NameAttr || name == el.ID {
		return true
	}
	return false
}
