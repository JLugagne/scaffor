package commands

import (
	"context"
	"testing"

	"github.com/JLugagne/scaffor/internal/scaffor/domain"
	"github.com/JLugagne/scaffor/internal/scaffor/domain/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type captureScaffolder struct {
	gotOpts domain.ExecuteOptions
}

func (c *captureScaffolder) ListTemplates(_ context.Context) ([]domain.Template, error) {
	return nil, nil
}

func (c *captureScaffolder) GetTemplate(_ context.Context, name string) (domain.Template, error) {
	return domain.Template{
		Name: name,
		Commands: []domain.TemplateCommand{
			{Command: "create"},
		},
	}, nil
}

func (c *captureScaffolder) Execute(_ context.Context, _, _ string, _ map[string]string, opts domain.ExecuteOptions) ([]domain.FileEvent, error) {
	c.gotOpts = opts
	return nil, nil
}

func (c *captureScaffolder) Lint(_ context.Context, _, _ string) []domain.LintError {
	return nil
}

func (c *captureScaffolder) Test(_ context.Context, _ string) error {
	return nil
}

func TestExecuteCommand_DirFlag(t *testing.T) {
	capture := &captureScaffolder{}
	factory := func() (service.ScaffolderCommands, error) {
		return capture, nil
	}

	cmd := NewExecuteCommand(factory)
	cmd.SetArgs([]string{"tmpl", "create", "--dir", "out/project"})
	require.NoError(t, cmd.Execute())

	assert.Equal(t, "out/project", capture.gotOpts.Dir)
}

func TestExecuteCommand_DirFlagDefaultsToEmpty(t *testing.T) {
	capture := &captureScaffolder{}
	factory := func() (service.ScaffolderCommands, error) {
		return capture, nil
	}

	cmd := NewExecuteCommand(factory)
	cmd.SetArgs([]string{"tmpl", "create"})
	require.NoError(t, cmd.Execute())

	assert.Empty(t, capture.gotOpts.Dir)
}
