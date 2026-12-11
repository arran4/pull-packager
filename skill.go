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
	// Mkdir is exclusive: never modify an existing directory or symlink.
	if err := os.Mkdir(output, 0755); err != nil {
		return fmt.Errorf("create new skill directory: %w", err)
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile("SKILL.md", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(agentSkill)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return fmt.Errorf("close %s: %w", filepath.Join(output, "SKILL.md"), closeErr)
	}
	return nil
}
