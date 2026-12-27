package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/JLugagne/scaffor/internal/scaffor/domain"
	"github.com/JLugagne/scaffor/internal/scaffor/domain/service"
	scafformlcp "github.com/JLugagne/scaffor/internal/scaffor/inbound/mcp"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingScaffolder struct {
	mu         sync.Mutex
	linted     []string
	dirs       []string
	listCalled bool
}

func (r *recordingScaffolder) ListTemplates(_ context.Context) ([]domain.Template, error) {
	r.mu.Lock()
	r.listCalled = true
	r.mu.Unlock()
	return nil, nil
}

func (r *recordingScaffolder) GetTemplate(_ context.Context, name string) (domain.Template, error) {
	return domain.Template{}, &templateNotFoundError{name: name}
}

func (r *recordingScaffolder) Execute(_ context.Context, _, _ string, _ map[string]string, _ domain.ExecuteOptions) ([]domain.FileEvent, error) {
	return nil, nil
}

func (r *recordingScaffolder) Lint(_ context.Context, templateName string, templateDir string) []domain.LintError {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.linted = append(r.linted, templateName)
	r.dirs = append(r.dirs, templateDir)
	return nil
}

func (r *recordingScaffolder) Test(_ context.Context, _ string) error {
	return nil
}

func connectRecordingServer(t *testing.T, scaffolder service.ScaffolderCommands) *sdkmcp.ClientSession {
	t.Helper()
	t.Chdir(t.TempDir())
	ctx := context.Background()

	server := scafformlcp.NewServer(func(_ string) (service.ScaffolderCommands, error) {
		return scaffolder, nil
	})
	cTransport, sTransport := sdkmcp.NewInMemoryTransports()

	ss, err := server.Connect(ctx, sTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, cTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	return cs
}

func TestMCP_Lint_AllWithDir_LintsSubdirectories(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "alpha"), 0755))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "beta"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file.txt"), []byte("ignored"), 0644))

	rec := &recordingScaffolder{}
	cs := connectRecordingServer(t, rec)

	text, isError := callTool(t, cs, "lint", map[string]any{
		"all": true,
		"dir": dir,
	})

	assert.False(t, isError)
	assert.Contains(t, text, "OK: alpha has no issues")
	assert.Contains(t, text, "OK: beta has no issues")
	assert.ElementsMatch(t, []string{"alpha", "beta"}, rec.linted)
	assert.Equal(t, []string{dir, dir}, rec.dirs)
	assert.False(t, rec.listCalled, "ListTemplates must not be used when dir is provided")
}

func TestMCP_Lint_AllWithMissingDir_ReturnsError(t *testing.T) {
	rec := &recordingScaffolder{}
	cs := connectRecordingServer(t, rec)

	text, isError := callTool(t, cs, "lint", map[string]any{
		"all": true,
		"dir": filepath.Join(t.TempDir(), "does-not-exist"),
	})

	assert.True(t, isError)
	assert.NotEmpty(t, text)
	assert.Empty(t, rec.linted)
}
