// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed skills/pull-packager/SKILL.md
var agentSkill []byte

const skillPointer = "Please use `pull-packager hydrate skill`\n"

// Skill is a subcommand `pull-packager skill` -- Please use pull-packager hydrate skill.
func Skill() error {
	_, err := io.WriteString(os.Stdout, skillPointer)
	return err
}

// HydrateSkill is a subcommand `pull-packager hydrate skill` -- Export the canonical agent skill.
//
// Flags:
//
//	output: --output (default: "") New directory for SKILL.md; omit to print to stdout.
func HydrateSkill(output string) error {
	return exportSkill(os.Stdout, output)
}

func exportSkill(w io.Writer, output string) error {
	if output == "" {
		_, err := w.Write(agentSkill)
		return err
	}
	root, err := openOutput(output)
	if err != nil {
		return err
	}
	defer root.Close()
	return writeOutput(root, "SKILL.md", agentSkill)
}

// InstallSkill is a subcommand `pull-packager skill install` -- Install the bundled agent skill.
//
// Flags:
//
//	scope: --scope (default: "project") Install in the working directory (project) or home directory (user).
//	agent: --agent (default: "common") Target agent (common, codex, claude, copilot, cursor).
//	args: ... This command accepts no positional arguments.
func InstallSkill(scope, agent string, args ...string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected argument %q", args[0])
	}
	baseDir := os.Getwd
	switch scope {
	case "project":
	case "user":
		baseDir = os.UserHomeDir
	default:
		return fmt.Errorf("invalid scope %q: use project or user", scope)
	}
	base, err := baseDir()
	if err != nil {
		return err
	}

	var agentDir string
	switch agent {
	case "common", "codex":
		agentDir = ".agents"
	case "claude":
		agentDir = ".claude"
	case "cursor":
		agentDir = ".cursor"
	case "copilot":
		agentDir = ".github"
		if scope == "user" {
			agentDir = ".copilot"
		}
	default:
		return fmt.Errorf("unsupported agent %q: use common, codex, claude, copilot, or cursor", agent)
	}
	return installSkill(os.Stdout, base, filepath.Join(agentDir, "skills"))
}

func installSkill(w io.Writer, base, skillsDir string) error {
	const name = "pull-packager"
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(skillsDir, 0755); err != nil {
		return err
	}
	parent, err := root.OpenRoot(skillsDir)
	if err != nil {
		return err
	}
	defer parent.Close()

	destination := filepath.Join(base, skillsDir, name)
	if err := parent.Mkdir(name, 0755); err != nil {
		return fmt.Errorf("install requires a new skill directory at %s: %w", destination, err)
	}
	installed, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	err = writeOutput(installed, "SKILL.md", agentSkill)
	if err != nil {
		_ = installed.Remove("SKILL.md")
		_ = installed.Close()
		_ = parent.Remove(name)
		return err
	}
	_ = installed.Close()
	_, err = fmt.Fprintf(w, "Installed pull-packager skill at %s\n", destination)
	return err
}
