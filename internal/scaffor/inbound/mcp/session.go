package mcp

// Session manages a per-MCP-session JSONL log stored in .scaffor/<uuid>.jsonl.
// Every tool call is appended as a single JSON line. The status tool reads
// all lines back as plain text.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	sessionDir        = ".scaffor"
	sessionMaxAge     = 7 * 24 * time.Hour
	sessionMaxFiles   = 50
	redactedValueText = "[REDACTED]"
)

var sensitiveKeyFragments = []string{
	"password",
	"passwd",
	"secret",
	"token",
	"api_key",
	"apikey",
	"private_key",
	"credential",
}

// ToolCall is a single logged entry written to the session JSONL file.
type ToolCall struct {
	Timestamp  time.Time      `json:"timestamp"`
	Tool       string         `json:"tool"`
	Parameters map[string]any `json:"parameters,omitempty"`
	FileEvents []FileEvent    `json:"file_events,omitempty"`
}

// FileEvent records what happened to a single file during execution.
type FileEvent struct {
	Path   string `json:"path"`
	Action string `json:"action"` // "created", "overwritten", "skipped"
}

// Session holds the path to the JSONL log and a mutex to serialise writes.
type Session struct {
	path string
	mu   sync.Mutex
}

// NewSession returns a Session whose log file will be created under .scaffor/ on the first call to Log. The directory is not created until then.
func NewSession() (*Session, error) {
	cleanupOldSessions(sessionDir, sessionMaxAge, time.Now())
	id := uuid.New().String()
	return &Session{path: filepath.Join(sessionDir, id+".jsonl")}, nil
}

// cleanupOldSessions removes stale session logs from dir. It deletes *.jsonl
// files older than maxAge and caps the remaining files to sessionMaxFiles,
// keeping the newest by modification time. Errors are ignored: cleanup is
// best-effort and must never prevent session creation.
func cleanupOldSessions(dir string, maxAge time.Duration, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	type sessionFile struct {
		path    string
		modTime time.Time
	}
	var kept []sessionFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if now.Sub(info.ModTime()) > maxAge {
			_ = os.Remove(path)
			continue
		}
		kept = append(kept, sessionFile{path: path, modTime: info.ModTime()})
	}

	if len(kept) <= sessionMaxFiles {
		return
	}
	sort.Slice(kept, func(i, j int) bool {
		return kept[i].modTime.After(kept[j].modTime)
	})
	for _, f := range kept[sessionMaxFiles:] {
		_ = os.Remove(f.path)
	}
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, fragment := range sensitiveKeyFragments {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

// redactParams returns a copy of params with sensitive string values replaced
// by [REDACTED]. The caller's map and any nested maps/slices are not mutated.
func redactParams(params map[string]any) map[string]any {
	if params == nil {
		return nil
	}
	out := make(map[string]any, len(params))
	for k, v := range params {
		out[k] = redactValueForKey(k, v)
	}
	return out
}

func redactValueForKey(key string, v any) any {
	switch v.(type) {
	case map[string]any, map[string]string, []any:
		return redactValue(v)
	}
	if isSensitiveKey(key) {
		return redactedValueText
	}
	return redactValue(v)
}

func redactValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, child := range val {
			out[k] = redactValueForKey(k, child)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(val))
		for k, child := range val {
			if isSensitiveKey(k) {
				out[k] = redactedValueText
			} else {
				out[k] = child
			}
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, child := range val {
			out[i] = redactValue(child)
		}
		return out
	default:
		return v
	}
}

// Log appends a tool call entry to the JSONL file.
func (s *Session) Log(tool string, params map[string]any, events []FileEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry := ToolCall{
		Timestamp:  time.Now().UTC(),
		Tool:       tool,
		Parameters: redactParams(params),
		FileEvents: events,
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return fmt.Errorf("creating session directory: %w", err)
	}

	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = f.Write(data)
	return err
}

// Status reads the entire JSONL file and returns it as plain text.
func (s *Session) Status() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return "No tool calls recorded yet.", nil
		}
		return "", err
	}
	if len(data) == 0 {
		return "No tool calls recorded yet.", nil
	}
	return string(data), nil
}
