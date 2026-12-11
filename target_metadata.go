// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import "path"

// targetMetadata overlays nonempty per-target fields without mutating global defaults.
func targetMetadata(c Config, t Target) Config {
	if t.Name != "" {
		c.Name = t.Name
	}
	if t.Description != "" {
		c.Description = t.Description
	}
	if t.Homepage != "" {
		c.Homepage = t.Homepage
	}
	if t.License != "" {
		c.License = t.License
	}
	return c
}

// prefixedTemplate names a virtual directory within TXTAR. Legacy flat overrides
// are still accepted; an explicit prefixed override takes precedence.
func prefixedTemplate(target, kind, legacy, filename string) string {
	if target == "winget" {
		switch legacy {
		case "winget-version.tmpl":
			filename = "version.yaml"
		case "winget-installer.tmpl":
			filename = "installer.yaml"
		case "winget-locale.tmpl":
			filename = "locale.en-US.yaml"
		}
	}
	return path.Join(target+"-"+kind, filename+".tmpl")
}
