package mcp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionLog_FileAndDirPermissions(t *testing.T) {
	tmp := t.TempDir()
	s := &Session{path: filepath.Join(tmp, sessionDir, "session.jsonl")}

	require.NoError(t, s.Log("list", nil, nil))

	dirInfo, err := os.Stat(filepath.Join(tmp, sessionDir))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0700), dirInfo.Mode().Perm())

	fileInfo, err := os.Stat(s.path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), fileInfo.Mode().Perm())
}

func TestSessionLog_RedactsSensitiveParamsWithoutMutatingCaller(t *testing.T) {
	tmp := t.TempDir()
	s := &Session{path: filepath.Join(tmp, sessionDir, "session.jsonl")}

	original := map[string]any{
		"template":     "service",
		"Password":     "hunter2",
		"db_secret":    "s3cr3t",
		"API_KEY":      "key-123",
		"authToken":    "tok-456",
		"credentials":  "cred-789",
		"nested":       map[string]any{"passwd": "pw", "name": "keep-me"},
		"stringMap":    map[string]string{"private_key": "pk", "Region": "eu"},
		"list":         []any{map[string]any{"token": "list-tok", "ok": "yes"}, "plain"},
		"safe_string":  "visible",
		"nonStringPwd": map[string]any{"password": map[string]any{"secret": "deep"}},
	}

	require.NoError(t, s.Log("execute", original, nil))

	data, err := os.ReadFile(s.path)
	require.NoError(t, err)
	text := string(data)

	assert.Contains(t, text, `"template":"service"`)
	assert.Contains(t, text, `"safe_string":"visible"`)
	assert.Contains(t, text, `"name":"keep-me"`)
	assert.Contains(t, text, `"Region":"eu"`)
	assert.Contains(t, text, `"ok":"yes"`)
	assert.NotContains(t, text, "hunter2")
	assert.NotContains(t, text, "s3cr3t")
	assert.NotContains(t, text, "key-123")
	assert.NotContains(t, text, "tok-456")
	assert.NotContains(t, text, "cred-789")
	assert.NotContains(t, text, "pw")
	assert.NotContains(t, text, "list-tok")
	assert.NotContains(t, text, "deep")

	// The caller's map and nested maps must remain untouched.
	assert.Equal(t, "hunter2", original["Password"])
	assert.Equal(t, "s3cr3t", original["db_secret"])
	nested := original["nested"].(map[string]any)
	assert.Equal(t, "pw", nested["passwd"])
	stringMap := original["stringMap"].(map[string]string)
	assert.Equal(t, "pk", stringMap["private_key"])
	list := original["list"].([]any)
	assert.Equal(t, "list-tok", list[0].(map[string]any)["token"])
}

func TestCleanupOldSessions_DeletesOldAndKeepsRecentAndNonJSONL(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	oldFile := filepath.Join(dir, "old.jsonl")
	recentFile := filepath.Join(dir, "recent.jsonl")
	otherFile := filepath.Join(dir, "notes.txt")
	oldDir := filepath.Join(dir, "old-dir.jsonl")

	for _, p := range []string{oldFile, recentFile, otherFile} {
		require.NoError(t, os.WriteFile(p, []byte("{}\n"), 0600))
	}
	require.NoError(t, os.Mkdir(oldDir, 0700))

	oldTime := now.Add(-8 * 24 * time.Hour)
	require.NoError(t, os.Chtimes(oldFile, oldTime, oldTime))
	require.NoError(t, os.Chtimes(otherFile, oldTime, oldTime))
	require.NoError(t, os.Chtimes(oldDir, oldTime, oldTime))

	cleanupOldSessions(dir, 7*24*time.Hour, now)

	_, err := os.Stat(oldFile)
	assert.True(t, os.IsNotExist(err), "old jsonl should be deleted")

	_, err = os.Stat(recentFile)
	assert.NoError(t, err, "recent jsonl should be kept")

	_, err = os.Stat(otherFile)
	assert.NoError(t, err, "non-jsonl file should be kept")

	_, err = os.Stat(oldDir)
	assert.NoError(t, err, "directories should be kept")
}

func TestCleanupOldSessions_CapsToNewestFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	base := now.Add(-time.Hour)

	const total = 60
	for i := 0; i < total; i++ {
		p := filepath.Join(dir, "session-"+string(rune('a'+i%26))+string(rune('0'+i/26))+".jsonl")
		require.NoError(t, os.WriteFile(p, []byte("{}\n"), 0600))
		ts := base.Add(time.Duration(i) * time.Second)
		require.NoError(t, os.Chtimes(p, ts, ts))
	}

	cleanupOldSessions(dir, 7*24*time.Hour, now)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, sessionMaxFiles)
}
