package commands

import (
	scafformlcp "github.com/JLugagne/scaffor/internal/scaffor/inbound/mcp"
	"github.com/spf13/cobra"
)

func NewMCPCommand(factory scafformlcp.ScaffolderFactory) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start the scaffor MCP server over stdio",
		Long: `Start scaffor as an MCP (Model Context Protocol) server.

The server communicates over stdin/stdout using the MCP protocol and exposes
scaffor's scaffolding tools so that LLM clients can list, inspect, and execute
templates directly.

Tools exposed:
  list          – list all available templates
  doc           – show documentation for a template or command
  execute       – execute a template command
  batch_execute – execute multiple commands in one call (cuts N round-trips to 1)
  lint          – lint a template manifest
  test          – run a template's test block in a temp directory
  status        – return the log of tool calls made during this session

Configure your MCP client to run: scaffor mcp`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return scafformlcp.Serve(cmd.Context(), factory)
		},
	}
}
