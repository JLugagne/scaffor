package commands_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JLugagne/scaffor/internal/scaffor/app/commands"
	"github.com/JLugagne/scaffor/internal/scaffor/config"
	"github.com/JLugagne/scaffor/internal/scaffor/domain"
	"github.com/JLugagne/scaffor/internal/scaffor/outbound/filesystem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReview_PreFlightRespectsDir(t *testing.T) {
	ctx := context.Background()

	t.Run("existing injection target under Dir passes pre-flight", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: wire
    injections:
      - target: registry.go
        anchor: "// anchor"
        content: "injected"
`),
			"proj/registry.go": []byte("package r\n// anchor\n"),
		}}
		handler := newHandler(fs)
		_, err := handler.Execute(ctx, "tmpl", "wire", map[string]string{}, domain.ExecuteOptions{Dir: "proj"})
		require.NoError(t, err)
		assert.Contains(t, string(fs.files["proj/registry.go"]), "injected")
	})

	t.Run("existing destination under Dir fails pre-flight before any writes", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: make
    files:
      - destination: "a.txt"
      - destination: "out.txt"
`),
			"proj/out.txt": []byte("existing"),
		}}
		handler := newHandler(fs)
		_, err := handler.Execute(ctx, "tmpl", "make", map[string]string{}, domain.ExecuteOptions{Dir: "proj"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "pre-flight check failed")
		assert.Contains(t, err.Error(), "proj/out.txt")
		_, written := fs.files["proj/a.txt"]
		assert.False(t, written, "pre-flight failure must not leave partial files")
	})

	t.Run("existing cwd file does not block execution into Dir", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: make
    files:
      - destination: "out.txt"
`),
			"out.txt": []byte("cwd-file"),
		}}
		handler := newHandler(fs)
		_, err := handler.Execute(ctx, "tmpl", "make", map[string]string{}, domain.ExecuteOptions{Dir: "proj"})
		require.NoError(t, err)
		assert.Equal(t, []byte("cwd-file"), fs.files["out.txt"])
		_, created := fs.files["proj/out.txt"]
		assert.True(t, created)
	})
}

func TestReview_DirShellCommandsUseWorkingDirPaths(t *testing.T) {
	ctx := context.Background()

	t.Run("dry-run renders relative paths for relative Dir", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: make
    files:
      - destination: "f.txt"
shell_commands:
  - command: "echo {{ .Files }}"
`),
		}}
		handler := newHandler(fs)
		out := captureInjectionStdout(t, func() {
			_, err := handler.Execute(ctx, "tmpl", "make", map[string]string{}, domain.ExecuteOptions{Dir: "proj", DryRun: true})
			require.NoError(t, err)
		})
		assert.Contains(t, out, "echo f.txt")
		assert.NotContains(t, out, "echo proj/f.txt")
	})

	t.Run("relative Dir shell command finds file in its working directory", func(t *testing.T) {
		base := t.TempDir()
		t.Chdir(base)
		tmplDir := filepath.Join(".scaffor-templates", "t")
		require.NoError(t, os.MkdirAll(tmplDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(tmplDir, "manifest.yaml"), []byte(`name: t
commands:
  - command: make
    files:
      - source: f.txt.tmpl
        destination: "f.txt"
shell_commands:
  - command: "test -f {{ .File }}"
    mode: per-file
    pattern: "*.txt"
`), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(tmplDir, "f.txt.tmpl"), []byte("hello"), 0o644))

		handler := commands.NewScaffolderHandler(filesystem.NewFileSystem(), config.NewResolverForDir(".scaffor-templates"))
		_ = captureInjectionStdout(t, func() {
			_, err := handler.Execute(ctx, "t", "make", map[string]string{}, domain.ExecuteOptions{Dir: "proj"})
			require.NoError(t, err)
		})
		_, err := os.Stat(filepath.Join("proj", "f.txt"))
		require.NoError(t, err)
	})
}

func TestReview_CommandLevelShellCommandsHonorModeAndPattern(t *testing.T) {
	ctx := context.Background()
	fs := &mockFS{files: map[string][]byte{
		".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: do
    files:
      - destination: "a.go"
      - destination: "b.txt"
    shell_commands:
      - command: "echo per:{{ .File }}"
        mode: per-file
        pattern: "*.go"
      - command: "echo all:{{ .Files }}"
        mode: all
        pattern: "*.go"
`),
	}}
	handler := newHandler(fs)
	out := captureInjectionStdout(t, func() {
		_, err := handler.Execute(ctx, "tmpl", "do", map[string]string{}, domain.ExecuteOptions{DryRun: true})
		require.NoError(t, err)
	})
	assert.Contains(t, out, "echo per:a.go")
	assert.NotContains(t, out, "echo per:b.txt")
	assert.Contains(t, out, "echo all:a.go")
	assert.NotContains(t, out, "echo all:a.go b.txt")
}

func TestReview_LintDetectsPostCommandCycle(t *testing.T) {
	ctx := context.Background()
	fs := &mockFS{files: map[string][]byte{
		".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: A
    post_commands: [B]
  - command: B
    post_commands: [A]
`),
	}}
	handler := newHandler(fs)
	errs := handler.Lint(ctx, "tmpl", "")
	found := false
	for _, e := range errs {
		if e.Field == "post_commands" && strings.Contains(e.Message, "cycle") {
			found = true
		}
	}
	assert.True(t, found, "lint should report post_commands cycle, got: %v", errs)
}

func TestReview_UndefinedPostCommandErrors(t *testing.T) {
	ctx := context.Background()
	makeFS := func() *mockFS {
		return &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: A
    post_commands: [ghost]
`),
		}}
	}

	t.Run("pre-flight rejects undefined post_command", func(t *testing.T) {
		handler := newHandler(makeFS())
		_, err := handler.Execute(ctx, "tmpl", "A", map[string]string{}, domain.ExecuteOptions{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ghost")
		assert.Contains(t, err.Error(), "not defined")
	})

	t.Run("execution path rejects undefined post_command when pre-flight is skipped", func(t *testing.T) {
		handler := newHandler(makeFS())
		_, err := handler.Execute(ctx, "tmpl", "A", map[string]string{}, domain.ExecuteOptions{Force: true})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ghost")
		assert.Contains(t, err.Error(), "not defined")
	})
}

func TestReview_UnsafePathsAreRejected(t *testing.T) {
	ctx := context.Background()

	t.Run("lint flags parent traversal source", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: do
    files:
      - source: "../escape.tmpl"
        destination: "out.txt"
`),
		}}
		handler := newHandler(fs)
		errs := handler.Lint(ctx, "tmpl", "")
		found := false
		for _, e := range errs {
			if e.Field == "files.source" && strings.Contains(e.Message, "..") {
				found = true
			}
		}
		assert.True(t, found, "lint should reject unsafe source path, got: %v", errs)
	})

	t.Run("lint flags absolute destination", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: do
    files:
      - destination: "/etc/passwd"
`),
		}}
		handler := newHandler(fs)
		errs := handler.Lint(ctx, "tmpl", "")
		found := false
		for _, e := range errs {
			if e.Field == "files.destination" && strings.Contains(e.Message, "relative") {
				found = true
			}
		}
		assert.True(t, found, "lint should reject absolute destination, got: %v", errs)
	})

	t.Run("execute rejects traversal that escapes Dir after filepath.Join", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: do
    files:
      - destination: "../escape.txt"
`),
		}}
		handler := newHandler(fs)
		_, err := handler.Execute(ctx, "tmpl", "do", map[string]string{}, domain.ExecuteOptions{Dir: "proj"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "..")
		_, written := fs.files["escape.txt"]
		assert.False(t, written)
	})

	t.Run("execute rejects absolute destination", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: do
    files:
      - destination: "/tmp/evil.txt"
`),
		}}
		handler := newHandler(fs)
		_, err := handler.Execute(ctx, "tmpl", "do", map[string]string{}, domain.ExecuteOptions{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "relative")
	})

	t.Run("execute rejects unsafe source path", func(t *testing.T) {
		fs := &mockFS{files: map[string][]byte{
			".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: do
    files:
      - source: "../escape.tmpl"
        destination: "out.txt"
`),
		}}
		handler := newHandler(fs)
		_, err := handler.Execute(ctx, "tmpl", "do", map[string]string{}, domain.ExecuteOptions{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "source path")
		assert.Contains(t, err.Error(), "..")
	})
}

func TestReview_InjectionDefaultGuardIsLineBased(t *testing.T) {
	ctx := context.Background()
	fs := &mockFS{files: map[string][]byte{
		".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: wire
    injections:
      - target: registry.go
        anchor: "// anchor"
        content: "guard-token"
`),
		// The token appears inside an unrelated comment; it must not count as
		// an exact injected line.
		"registry.go": []byte("package r\n// guard-token\n// anchor\n"),
	}}
	handler := newHandler(fs)

	events1, err := handler.Execute(ctx, "tmpl", "wire", map[string]string{}, domain.ExecuteOptions{})
	require.NoError(t, err)
	require.Len(t, events1, 1)
	assert.Equal(t, "injected", events1[0].Action)

	events2, err := handler.Execute(ctx, "tmpl", "wire", map[string]string{}, domain.ExecuteOptions{})
	require.NoError(t, err)
	require.Len(t, events2, 1)
	assert.Equal(t, "injection-skipped", events2[0].Action)
}

func TestReview_SkippedPostCommandCount(t *testing.T) {
	ctx := context.Background()
	fs := &mockFS{files: map[string][]byte{
		".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: root
    post_commands: [leaf, leaf]
  - command: leaf
    files:
      - destination: "leaf.txt"
shell_commands:
  - command: "true"
`),
	}}
	handler := newHandler(fs)
	out := captureInjectionStdout(t, func() {
		_, err := handler.Execute(ctx, "tmpl", "root", map[string]string{}, domain.ExecuteOptions{DryRun: true})
		require.NoError(t, err)
	})
	require.Contains(t, out, "2 commands, 1 skipped")
}

func TestReview_ParamsMapNotMutated(t *testing.T) {
	ctx := context.Background()
	fs := &mockFS{files: map[string][]byte{
		".scaffor-templates/tmpl/manifest.yaml": []byte(`name: tmpl
commands:
  - command: make
    variables:
      - key: Name
        description: name
        default: DefaultName
    files:
      - destination: "{{ .Name }}.txt"
`),
	}}
	handler := newHandler(fs)
	params := map[string]string{"Other": "keep"}
	_, err := handler.Execute(ctx, "tmpl", "make", params, domain.ExecuteOptions{DryRun: true})
	require.NoError(t, err)
	_, mutated := params["Name"]
	assert.False(t, mutated, "Execute must not add defaults to the caller's map")
	assert.Equal(t, "keep", params["Other"])
	_, created := fs.files["DefaultName.txt"]
	assert.True(t, created)
}

func TestReview_TestDoesNotChangeWorkingDirectory(t *testing.T) {
	ctx := context.Background()
	project := t.TempDir()
	tmplDir := filepath.Join(project, ".scaffor-templates", "t")
	require.NoError(t, os.MkdirAll(tmplDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(tmplDir, "manifest.yaml"), []byte(`name: t
commands:
  - command: make
    variables:
      - key: Name
        description: name
    files:
      - source: f.txt.tmpl
        destination: "out/{{ .Name }}.txt"
test:
  - command: make
    params:
      Name: demo
validate:
  - "test -f out/demo.txt"
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tmplDir, "f.txt.tmpl"), []byte("hello"), 0o644))

	before, err := os.Getwd()
	require.NoError(t, err)

	handler := commands.NewScaffolderHandler(
		filesystem.NewFileSystem(),
		config.NewResolverForDir(filepath.Join(project, ".scaffor-templates")),
	)
	var testErr error
	_ = captureInjectionStdout(t, func() {
		testErr = handler.Test(ctx, "t")
	})
	require.NoError(t, testErr)

	after, err := os.Getwd()
	require.NoError(t, err)
	assert.Equal(t, before, after, "Test must not change the process working directory")
}

func TestReview_StrictManifestYAML(t *testing.T) {
	ctx := context.Background()
	fs := &mockFS{files: map[string][]byte{
		".scaffor-templates/tmpl/manifest.yaml": []byte("name: tmpl\nunknown_field: true\ncommands: []\n"),
	}}
	handler := newHandler(fs)

	t.Run("GetTemplate rejects unknown field", func(t *testing.T) {
		_, err := handler.GetTemplate(ctx, "tmpl")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown_field")
	})

	t.Run("Lint reports unknown field as manifest error", func(t *testing.T) {
		errs := handler.Lint(ctx, "tmpl", "")
		require.NotEmpty(t, errs)
		assert.Equal(t, "manifest", errs[0].Field)
		assert.Contains(t, errs[0].Message, "unknown_field")
	})
}
