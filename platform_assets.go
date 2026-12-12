// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// selectPlatformAssets selects exactly one release asset per declared platform.
// An explicit declaration supplies absent filename metadata, not permission to
// contradict a detected platform. Native verification remains necessary.
func selectPlatformAssets(assets []Asset, selectors map[string]string, target string) ([]string, map[string]Asset, error) {
	var names []string
	selected := map[string]Asset{}
	for key, pattern := range selectors {
		os, arch, ok := strings.Cut(key, "/")
		if !ok || (arch != "x86_64" && arch != "aarch64") || pattern == "" || strings.ContainsAny(pattern, "/\\") {
			return nil, nil, fmt.Errorf("invalid platform selector %q", key)
		}
		switch arch {
		case "x86_64":
			arch = "intel"
		case "aarch64":
			arch = "arm"
		}
		valid := (target == "cask" || target == "homebrew") && (os == "macos" || os == "linux") ||
			(target == "scoop" || target == "winget" || target == "chocolatey") && os == "windows" ||
			(target == "arch" || target == "nix") && os == "linux"
		if !valid {
			return nil, nil, fmt.Errorf("invalid platform %q for %s", key, target)
		}
		var matches []Asset
		for _, asset := range assets {
			match, err := path.Match(pattern, asset.Name)
			if err != nil {
				return nil, nil, err
			}
			if match {
				matches = append(matches, asset)
			}
		}
		if len(matches) != 1 {
			return nil, nil, fmt.Errorf("platform selector %q must match exactly one asset, got %d", pattern, len(matches))
		}
		a := platform(matches[0])
		if a.OS != "" && a.OS != os || a.Arch != "" && a.Arch != arch {
			return nil, nil, fmt.Errorf("asset %s conflicts with declared platform %s", a.Name, key)
		}
		// Reject recognized unsupported CPU names rather than overriding them.
		for _, part := range DecodeFilename(GroupAndSort(GenerateWordMeanings("", nil, nil)), a.Name) {
			if part.Keyword != "" && part.Keyword != "~amd64" && part.Keyword != "~arm64" {
				return nil, nil, fmt.Errorf("asset %s has unsupported architecture %s", a.Name, part.Keyword)
			}
		}
		if _, exists := selected[a.Name]; exists {
			return nil, nil, fmt.Errorf("asset %s selected for multiple platforms", a.Name)
		}
		a.OS, a.Arch = os, arch
		selected[a.Name] = a
		names = append(names, a.Name)
	}
	sort.Strings(names)
	return names, selected, nil
}
