// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	_ "embed"
	"io"
	"os"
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
