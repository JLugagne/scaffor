package commands

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appcommands "github.com/JLugagne/scaffor/internal/scaffor/app/commands"
	"github.com/JLugagne/scaffor/internal/scaffor/config"
	"github.com/JLugagne/scaffor/internal/scaffor/domain/service"
	"github.com/JLugagne/scaffor/internal/scaffor/outbound/filesystem"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatalf("creating stdout capture file: %v", err)
	}
	old := os.Stdout
	os.Stdout = f
	defer func() {
		os.Stdout = old
		_ = f.Close()
	}()

	fn()

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("seeking stdout capture file: %v", err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("reading stdout capture file: %v", err)
	}
	return string(data)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating directory for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func TestExecuteCommandSetPreservesCommasAndRepeatedFlags(t *testing.T) {
	projectDir := t.TempDir()
	t.Chdir(projectDir)

	writeTestFile(t, ".scaffor-templates/t/manifest.yaml", `name: t
commands:
  - command: mk
    description: make a file
    variables:
      - key: V
        description: value
    files:
      - source: out.txt.tmpl
        destination: out.txt
  - command: multi
    description: make a file with two variables
    variables:
      - key: A
        description: first value
      - key: B
        description: second value
    files:
      - source: multi.txt.tmpl
        destination: multi.txt
`)
	writeTestFile(t, ".scaffor-templates/t/out.txt.tmpl", "{{ .V }}")
	writeTestFile(t, ".scaffor-templates/t/multi.txt.tmpl", "{{ .A }}|{{ .B }}")

	factory := func() (service.ScaffolderCommands, error) {
		return appcommands.NewScaffolderHandler(
			filesystem.NewFileSystem(),
			config.NewResolverForDir(".scaffor-templates"),
		), nil
	}

	t.Run("comma in value is preserved", func(t *testing.T) {
		cmd := NewExecuteCommand(factory)
		cmd.SetArgs([]string{"t", "mk", "--set", "V=a,b"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("execute failed: %v", err)
		}
		got, err := os.ReadFile("out.txt")
		if err != nil {
			t.Fatalf("reading out.txt: %v", err)
		}
		if string(got) != "a,b" {
			t.Fatalf("out.txt = %q, want %q", string(got), "a,b")
		}
	})

	t.Run("repeated --set flags", func(t *testing.T) {
		cmd := NewExecuteCommand(factory)
		cmd.SetArgs([]string{"t", "multi", "--set", "A=1", "--set", "B=2"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("execute failed: %v", err)
		}
		got, err := os.ReadFile("multi.txt")
		if err != nil {
			t.Fatalf("reading multi.txt: %v", err)
		}
		if string(got) != "1|2" {
			t.Fatalf("multi.txt = %q, want %q", string(got), "1|2")
		}
	})
}

func TestLintCommandAllWithDirDiscoversTemplatesInDir(t *testing.T) {
	templatesDir := t.TempDir()

	writeTestFile(t, filepath.Join(templatesDir, "good", "manifest.yaml"), `name: good
commands:
  - command: create
    description: create a file
    files:
      - source: out.txt.tmpl
        destination: out.txt
`)
	writeTestFile(t, filepath.Join(templatesDir, "good", "out.txt.tmpl"), "hello")

	writeTestFile(t, filepath.Join(templatesDir, "bad", "manifest.yaml"), `name: bad
commands:
  - command: broken
    description: broken command
    variables: []
    files:
      - source: out.txt.tmpl
        destination: "{{ .Missing }}/out.txt"
`)
	writeTestFile(t, filepath.Join(templatesDir, "bad", "out.txt.tmpl"), "hello")

	// A non-directory entry directly under the templates dir must be ignored.
	writeTestFile(t, filepath.Join(templatesDir, "README.md"), "not a template")

	factory := func() (service.ScaffolderCommands, error) {
		return appcommands.NewScaffolderHandler(
			filesystem.NewFileSystem(),
			config.NewResolverForDir(filepath.Join(t.TempDir(), "no-such-templates")),
		), nil
	}

	var execErr error
	output := captureStdout(t, func() {
		cmd := NewLintCommand(factory)
		cmd.SetArgs([]string{"--all", "-d", templatesDir})
		execErr = cmd.Execute()
	})

	if execErr == nil {
		t.Fatalf("expected lint to fail for invalid template, got nil error\noutput:\n%s", output)
	}
	if !strings.Contains(output, "OK: good has no issues") {
		t.Errorf("expected output to mention valid template good, got:\n%s", output)
	}
	if !strings.Contains(output, "LINT ERRORS in bad") {
		t.Errorf("expected output to mention invalid template bad, got:\n%s", output)
	}
	if !strings.Contains(output, "Missing") {
		t.Errorf("expected output to include lint error details, got:\n%s", output)
	}
	if strings.Contains(output, "All 0 template(s) OK") {
		t.Errorf("expected templates to be discovered, got:\n%s", output)
	}
	if !strings.Contains(execErr.Error(), "1 issue(s) in 1 template(s)") {
		t.Errorf("error = %q, want it to report 1 issue in 1 template", execErr.Error())
	}
}
