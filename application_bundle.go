// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"io/fs"
	"strings"
)

// ApplicationBundle describes an existing desktop application archive, not
// a build tool. It is explicitly enabled for a target.
type ApplicationBundle struct {
	App        string `json:"app,omitempty"`
	DesktopID  string `json:"desktop-id,omitempty"`
	Icon       string `json:"icon,omitempty"`
	Categories string `json:"categories,omitempty"`
	GTK        bool   `json:"gtk,omitempty"`
}

func validateApplicationBundle(target string, cfg Target, metadata Config, assets []Asset) error {
	b := cfg.Bundle
	if b == nil {
		return nil
	}
	safePath := func(p string) bool {
		return p != "." && fs.ValidPath(p) && !strings.ContainsAny(p, "\\\r\n\x00")
	}
	if target == "cask" {
		if !safePath(b.App) || !strings.HasSuffix(b.App, ".app") || b.DesktopID != "" || b.Icon != "" || b.Categories != "" || b.GTK {
			return fmt.Errorf("cask bundle requires a relative .app path only")
		}
		for _, a := range assets {
			if a.OS != "macos" || !strings.HasSuffix(strings.ToLower(a.Name), ".dmg") {
				return fmt.Errorf("cask app bundle requires macOS DMG assets")
			}
		}
		return nil
	}
	if target != "arch" && target != "nix" {
		return fmt.Errorf("bundle unsupported for %s", target)
	}
	if b.App != "" || !namePattern.MatchString(b.DesktopID) || !safePath(b.Icon) || !strings.HasSuffix(b.Icon, ".png") ||
		strings.ContainsAny(metadata.Name+metadata.Description+b.Categories, "\r\n\x00") || !namePattern.MatchString(cfg.Binary) {
		return fmt.Errorf("invalid Linux application bundle metadata")
	}
	if len(cfg.BinaryNames()) != 1 {
		return fmt.Errorf("Linux bundle requires one primary executable")
	}
	for _, a := range assets {
		n := strings.ToLower(a.Name)
		if a.OS != "linux" || !(strings.HasSuffix(n, ".zip") || strings.HasSuffix(n, ".tar.gz")) {
			return fmt.Errorf("Linux bundle requires a ZIP or tar.gz archive")
		}
	}
	return nil
}
