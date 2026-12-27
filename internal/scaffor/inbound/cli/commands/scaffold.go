package commands

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/JLugagne/scaffor/internal/scaffor/domain"
	"github.com/JLugagne/scaffor/internal/scaffor/domain/service"
	"github.com/spf13/cobra"
)

// ScaffolderFactory builds a ScaffolderCommands on demand. Commands invoke it
// in RunE so the resolver is constructed after global flags are parsed.
type ScaffolderFactory func() (service.ScaffolderCommands, error)

func NewListTemplatesCommand(factory ScaffolderFactory) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all available scaffolding templates",
		Long: `List all templates found in .scaffor-templates/ and in every directory
declared by template_sources in your global config (~/.config/scaffor/config.yml).

Each template is a YAML manifest (manifest.yaml) inside its own subdirectory.
The output shows each template's name, origin, and description so you can decide
which one fits your use case, then explore it further with "scaffor doc <template>".`,
		Example: `  # Show all templates available in this project
  scaffor list`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			scaffolder, err := factory()
			if err != nil {
				return err
			}
			templates, err := scaffolder.ListTemplates(ctx)
			if err != nil {
				return err
			}

			if len(templates) == 0 {
				fmt.Println("No templates found.")
				return nil
			}

			fmt.Println("Available Templates:")
			for _, tmpl := range templates {
				fmt.Printf("\n- %s", tmpl.Name)
				if tmpl.Source != "" {
					fmt.Printf(" (from %s)", tmpl.Source)
				}
				fmt.Println(":")
				if len(tmpl.Commands) == 0 && tmpl.Description == "" {
					fmt.Println("    (manifest has errors — run scaffor lint to see details)")
					continue
				}
				desc := strings.TrimSpace(tmpl.Description)
				if desc != "" {
					for _, line := range strings.Split(desc, "\n") {
						fmt.Printf("    %s\n", line)
					}
				}
			}
			return nil
		},
	}
}

func printCommandDetail(cmd domain.TemplateCommand) {
	fmt.Printf("Command: %s\n", cmd.Command)
	fmt.Printf("  %s\n\n", cmd.Description)
	if len(cmd.Variables) > 0 {
		fmt.Println("  Variables:")
		for _, v := range cmd.Variables {
			tag := ""
			switch {
			case v.Default != "":
				tag = fmt.Sprintf(" (optional, default: %q)", v.Default)
			case v.Optional:
				tag = " (optional)"
			}
			fmt.Printf("    --set %s%s\t%s\n", v.Key, tag, v.Description)
		}
	} else {
		fmt.Println("  Variables: None")
	}
	if len(cmd.PostCommands) > 0 {
		fmt.Println("\n  Post-commands (chains to other template commands):")
		for _, pc := range cmd.PostCommands {
			fmt.Printf("    → %s\n", pc)
		}
	}
	if len(cmd.Injections) > 0 {
		fmt.Println("\n  Injections:")
		for _, inj := range cmd.Injections {
			pos := inj.Position
			if pos == "" {
				pos = "after"
			}
			line := fmt.Sprintf("    %s (%s anchor: %s)", inj.Target, pos, inj.Anchor)
			if inj.OnMissing != "" {
				line += fmt.Sprintf(" [on_missing: %s]", inj.OnMissing)
			}
			fmt.Println(line)
		}
	}
	if len(cmd.ShellCommands) > 0 {
		fmt.Println("\n  Shell commands:")
		for _, sc := range cmd.ShellCommands {
			mode := sc.Mode
			if mode == "" {
				mode = "all"
			}
			fmt.Printf("    [%s] $ %s\n", mode, sc.Command)
		}
	}
}

func NewDocCommand(factory ScaffolderFactory) *cobra.Command {
	var showAll bool

	cmd := &cobra.Command{
		Use:   "doc <template> [command]",
		Short: "Show documentation for a template or specific command",
		Long: `Show documentation for a template or one of its commands.

When called with only a template name, lists all commands the template exposes
along with their descriptions.

When called with --all/-a, shows full details (variables, post_commands) for
every command in the template at once.

When called with a template name and a command name, shows the full details for
that command: its description, the variables you must supply via --set, and
the post_commands that will run after scaffolding.`,
		Example: `  # List all commands in the "service" template
  scaffor doc service

  # Show full details for every command at once
  scaffor doc service --all

  # Show variables required by the "create" command in the "service" template
  scaffor doc service create`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			scaffolder, err := factory()
			if err != nil {
				return err
			}
			tmpl, err := scaffolder.GetTemplate(ctx, args[0])
			if err != nil {
				return err
			}

			if len(args) == 1 && !showAll {
				fmt.Printf("Template: %s\n", tmpl.Name)
				fmt.Printf("%s\n\n", tmpl.Description)
				fmt.Println("Commands:")
				for _, c := range tmpl.Commands {
					fmt.Printf("  %s - %s\n", c.Command, c.Description)
				}
				if len(tmpl.ShellCommands) > 0 {
					fmt.Println("\nShell commands (run after any execute):")
					for _, sc := range tmpl.ShellCommands {
						mode := sc.Mode
						if mode == "" {
							mode = "all"
						}
						fmt.Printf("  [%s] %s\n", mode, sc.Command)
					}
				}
				fmt.Printf("\nRun 'scaffor doc %s <command>' or 'scaffor doc %s --all' for details.\n", tmpl.Name, tmpl.Name)
				return nil
			}

			if showAll {
				fmt.Printf("Template: %s\n", tmpl.Name)
				fmt.Printf("%s\n\n", tmpl.Description)
				for i, c := range tmpl.Commands {
					if i > 0 {
						fmt.Println()
					}
					printCommandDetail(c)
				}
				if len(tmpl.ShellCommands) > 0 {
					fmt.Println("\nShell commands (run after any execute):")
					for _, sc := range tmpl.ShellCommands {
						mode := sc.Mode
						if mode == "" {
							mode = "all"
						}
						fmt.Printf("  [%s] %s\n", mode, sc.Command)
					}
				}
				return nil
			}

			commandName := args[1]
			cmdMap := make(map[string]domain.TemplateCommand)
			for _, c := range tmpl.Commands {
				cmdMap[c.Command] = c
			}

			targetCmd, ok := cmdMap[commandName]
			if !ok {
				return fmt.Errorf("command '%s' not found in template '%s'", commandName, tmpl.Name)
			}

			printCommandDetail(targetCmd)
			return nil
		},
	}

	cmd.Flags().BoolVarP(&showAll, "all", "a", false, "Show full details for every command in the template.")
	return cmd
}

func NewExecuteCommand(factory ScaffolderFactory) *cobra.Command {
	var sets []string
	var dryRun bool
	var skip bool
	var force bool
	var outputDir string

	cmd := &cobra.Command{
		Use:   "execute <template> <command> [--set Key=Value ...]",
		Short: "Execute a template command",
		Long: `Execute a command defined in a template manifest.

A template command copies and renders files, substituting any declared variables
with the values you supply via --set.

By default the command refuses to run if any target file already exists. Use
--skip to silently skip existing files or --force to overwrite them.

Relative file destinations and shell_commands run in the current working
directory unless --dir is given.

After files are written, shell_commands defined in the manifest are executed
automatically. Pass --dry-run to print them without executing.`,
		Example: `  # Scaffold a new service named "catalog" using the "service" template
  scaffor execute service create --set Name=catalog

  # Multiple variables
  scaffor execute service create --set Name=catalog --set Port=8080

  # Print shell commands without executing them
  scaffor execute service create --set Name=catalog --dry-run

  # Skip files that already exist
  scaffor execute service create --set Name=catalog --skip

  # Overwrite files that already exist
  scaffor execute service create --set Name=catalog --force

  # Write output into a specific directory
  scaffor execute service create --set Name=catalog --dir ./services/catalog`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			templateName := args[0]
			commandName := args[1]

			scaffolder, err := factory()
			if err != nil {
				return err
			}
			tmpl, err := scaffolder.GetTemplate(ctx, templateName)
			if err != nil {
				return err
			}

			cmdMap := make(map[string]domain.TemplateCommand)
			for _, c := range tmpl.Commands {
				cmdMap[c.Command] = c
			}

			if _, ok := cmdMap[commandName]; !ok {
				return fmt.Errorf("command '%s' not found in template '%s'", commandName, templateName)
			}

			targetCmd := cmdMap[commandName]
			params := make(map[string]string)
			for _, set := range sets {
				parts := strings.SplitN(set, "=", 2)
				if len(parts) == 2 {
					params[parts[0]] = parts[1]
				}
			}

			// Resolve variables. Required vars must be present in params; optional vars
			// (Optional: true OR Default != "") may be absent — fill missing-with-default
			// from Default, and accept absent-without-default as "" (text/template's
			// missing-key default still produces "" for any direct reference).
			var missing []domain.TemplateVariable
			for _, v := range targetCmd.Variables {
				if _, ok := params[v.Key]; ok {
					continue
				}
				if v.Default != "" {
					params[v.Key] = v.Default
					continue
				}
				if v.Optional {
					continue
				}
				missing = append(missing, v)
			}

			if len(missing) > 0 {
				fmt.Printf("ERROR: missing required variables for %s/%s:\n\n", templateName, commandName)
				for _, v := range missing {
					fmt.Printf("  --set %s\t%s\n", v.Key, v.Description)
				}
				fmt.Printf("\nUsage: scaffor execute %s %s", templateName, commandName)
				for _, v := range targetCmd.Variables {
					if v.Optional || v.Default != "" {
						continue
					}
					fmt.Printf(" --set %s=\"value\"", v.Key)
				}
				fmt.Println()
				return fmt.Errorf("missing required variables")
			}

			opts := domain.ExecuteOptions{
				DryRun: dryRun,
				Skip:   skip,
				Force:  force,
				Dir:    outputDir,
			}
			_, err = scaffolder.Execute(ctx, templateName, commandName, params, opts)
			return err
		},
	}

	cmd.Flags().StringArrayVar(&sets, "set", nil, "Set a variable value (format: Key=Value). Repeat for multiple variables.")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print shell commands without executing them.")
	cmd.Flags().BoolVar(&skip, "skip", false, "Skip files that already exist instead of failing.")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite files that already exist instead of failing.")
	cmd.Flags().StringVar(&outputDir, "dir", "", "Directory to write files and run shell commands in (default: current working directory).")
	return cmd
}

func NewLintCommand(factory ScaffolderFactory) *cobra.Command {
	var templateDir string
	var lintAll bool

	cmd := &cobra.Command{
		Use:   "lint [template]",
		Short: "Lint a template manifest for issues",
		Long: `Validate a template manifest and report any issues.

Checks include:
  - Variables declared in commands actually exist
  - post_commands reference commands that exist in the same template
  - Required fields are present and non-empty`,
		Example: `  # Lint the "service" template
  scaffor lint service

  # Lint a template in a custom directory
  scaffor lint -d my-templates service

  # Lint all templates
  scaffor lint --all`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("all") {
				return cobra.MaximumNArgs(0)(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			scaffolder, err := factory()
			if err != nil {
				return err
			}

			if lintAll {
				var templateNames []string
				if templateDir != "" {
					entries, err := os.ReadDir(templateDir)
					if err != nil {
						return fmt.Errorf("reading templates directory %s: %w", templateDir, err)
					}
					for _, entry := range entries {
						if entry.IsDir() {
							templateNames = append(templateNames, entry.Name())
						}
					}
					sort.Strings(templateNames)
				} else {
					templates, err := scaffolder.ListTemplates(ctx)
					if err != nil {
						return fmt.Errorf("listing templates: %w", err)
					}
					for _, t := range templates {
						templateNames = append(templateNames, t.Name)
					}
				}

				totalIssues := 0
				failedTemplates := 0
				for _, name := range templateNames {
					errs := scaffolder.Lint(ctx, name, templateDir)
					if len(errs) == 0 {
						fmt.Printf("OK: %s has no issues\n", name)
						continue
					}

					failedTemplates++
					fmt.Printf("LINT ERRORS in %s:\n\n", name)
					for _, e := range errs {
						fmt.Printf("  %s\n", e.Error())
					}
					fmt.Println()
					totalIssues += len(errs)
				}

				if totalIssues > 0 {
					return fmt.Errorf("lint failed: %d issue(s) in %d template(s)", totalIssues, failedTemplates)
				}
				fmt.Printf("\nAll %d template(s) OK\n", len(templateNames))
				return nil
			}

			templateName := args[0]

			errs := scaffolder.Lint(ctx, templateName, templateDir)
			if len(errs) == 0 {
				fmt.Printf("OK: %s has no issues\n", templateName)
				return nil
			}

			fmt.Printf("LINT ERRORS in %s:\n\n", templateName)
			for _, e := range errs {
				fmt.Printf("  %s\n", e.Error())
			}
			fmt.Printf("\n%d issue(s) found\n", len(errs))
			return fmt.Errorf("lint failed with %d issue(s)", len(errs))
		},
	}

	cmd.Flags().StringVarP(&templateDir, "dir", "d", "", "Directory containing templates (default: .scaffor-templates)")
	cmd.Flags().BoolVar(&lintAll, "all", false, "Lint all templates in the directory")
	return cmd
}

func NewTestCommand(factory ScaffolderFactory) *cobra.Command {
	var testAll bool

	cmd := &cobra.Command{
		Use:   "test [template]",
		Short: "Validate templates by executing them in a temp directory",
		Long: `Execute a template's test block in a temporary directory and run validation commands.

Each template can define a test block (list of commands with params) and a validate
block (list of shell commands that must exit 0). This command runs them in a fresh
temp directory to verify the template produces valid output.`,
		Example: `  # Test a single template
  scaffor test service

  # Test all templates that have a test block
  scaffor test --all`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("all") {
				return cobra.MaximumNArgs(0)(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			scaffolder, err := factory()
			if err != nil {
				return err
			}

			if testAll {
				templates, err := scaffolder.ListTemplates(ctx)
				if err != nil {
					return fmt.Errorf("listing templates: %w", err)
				}

				failures := 0
				tested := 0
				for _, t := range templates {
					if len(t.Test) == 0 {
						continue
					}
					tested++
					if err := scaffolder.Test(ctx, t.Name); err != nil {
						fmt.Printf("FAIL: %s — %v\n", t.Name, err)
						failures++
					} else {
						fmt.Printf("PASS: %s\n", t.Name)
					}
				}

				if tested == 0 {
					fmt.Println("No templates with test blocks found.")
					return nil
				}

				if failures > 0 {
					return fmt.Errorf("%d of %d template(s) failed", failures, tested)
				}
				fmt.Printf("\nAll %d template(s) passed\n", tested)
				return nil
			}

			templateName := args[0]
			if err := scaffolder.Test(ctx, templateName); err != nil {
				fmt.Printf("FAIL: %s — %v\n", templateName, err)
				return err
			}
			fmt.Printf("PASS: %s\n", templateName)
			return nil
		},
	}

	cmd.Flags().BoolVar(&testAll, "all", false, "Test all templates that have a test block")
	return cmd
}
