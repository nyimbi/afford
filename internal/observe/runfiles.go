// Package observe serves a read-only HTTP view of afford run artifacts.
package observe

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/report"
)

var runIDPattern = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

type RunStore struct{ Out string }

// Resolve finds a run under out/runs or out/mcp/runs. The id is a name, never a
// path.
func (s RunStore) Resolve(id string) (string, error) {
	if !runIDPattern.MatchString(id) {
		return "", fmt.Errorf("run_id %q is not a run id", id)
	}
	for _, candidate := range []string{
		filepath.Join(s.Out, "runs", id),
		filepath.Join(s.Out, "mcp", "runs", id),
	} {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no run %s", id)
}

type EventPage struct {
	Data      []byte
	Next      int64
	Limit     int
	Truncated bool
}

// ReadEvents returns complete JSONL lines from a byte offset. A partial final
// line is never returned. A since value inside a line advances to the next
// newline.
func ReadEvents(runDir string, since int64, limit int) (EventPage, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	f, err := os.Open(filepath.Join(runDir, "run.jsonl"))
	if err != nil {
		return EventPage{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return EventPage{}, err
	}
	size := info.Size()
	if since < 0 {
		since = 0
	}
	truncated := since > size
	if truncated {
		// The caller's offset predates the file we have (a rotated or
		// replaced log). Say so instead of silently returning nothing.
		since = size
	}
	start := since
	if start > 0 {
		var prev [1]byte
		if _, err := f.ReadAt(prev[:], start-1); err == nil && prev[0] != '\n' {
			// The offset is inside a line: discard to the next newline.
			reader := bufio.NewReader(io.NewSectionReader(f, start, size-start))
			for {
				b, err := reader.ReadByte()
				if err != nil {
					start = size
					break
				}
				start++
				if b == '\n' {
					break
				}
			}
		}
	}
	reader := bufio.NewReader(io.NewSectionReader(f, start, size-start))
	var out bytes.Buffer
	pos := start
	for lines := 0; lines < limit; lines++ {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			// EOF with a partial line: leave it for the next request.
			break
		}
		out.Write(line)
		pos += int64(len(line))
	}
	return EventPage{Data: out.Bytes(), Next: pos, Limit: limit, Truncated: truncated}, nil
}

func RunFinished(runDir string) bool {
	_, err := os.Stat(filepath.Join(runDir, "summary.json"))
	return err == nil
}

func RunSummary(runDir string) (model.Summary, error) {
	blob, err := os.ReadFile(filepath.Join(runDir, "summary.json"))
	if err == nil {
		var summary model.Summary
		err = json.Unmarshal(blob, &summary)
		return summary, err
	}
	blob, err = os.ReadFile(filepath.Join(runDir, "report.json"))
	if err != nil {
		return model.Summary{}, err
	}
	var payload report.Payload
	if err := json.Unmarshal(blob, &payload); err != nil {
		return model.Summary{}, err
	}
	return payload.Summary, nil
}

// RunPayload reads report.json, optionally limiting findings.
func RunPayload(runDir string, limit int) (report.Payload, int, error) {
	blob, err := os.ReadFile(filepath.Join(runDir, "report.json"))
	if err != nil {
		summary, serr := RunSummary(runDir)
		if serr != nil {
			return report.Payload{}, 0, err
		}
		return report.Payload{Summary: summary, Pages: []model.Page{}, Findings: []model.Finding{}, Links: []model.LinkRecord{}}, 0, nil
	}
	var payload report.Payload
	if err := json.Unmarshal(blob, &payload); err != nil {
		return payload, 0, err
	}
	if limit <= 0 {
		limit = 25
	}
	omitted := 0
	if len(payload.Findings) > limit {
		omitted = len(payload.Findings) - limit
		payload.Findings = payload.Findings[:limit]
	}
	if payload.Pages == nil {
		payload.Pages = []model.Page{}
	}
	if payload.Findings == nil {
		payload.Findings = []model.Finding{}
	}
	if payload.Links == nil {
		payload.Links = []model.LinkRecord{}
	}
	return payload, omitted, nil
}

// SafeScreenshot resolves a path inside runDir and refuses traversal or a
// non-PNG file.
func SafeScreenshot(runDir, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("path is required")
	}
	root, err := filepath.Abs(runDir)
	if err != nil {
		return "", err
	}
	root, _ = filepath.EvalSymlinks(root)
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("no such screenshot")
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path is outside the run directory")
	}
	if strings.ToLower(filepath.Ext(path)) != ".png" {
		return "", errors.New("only .png screenshots are served")
	}
	return path, nil
}
