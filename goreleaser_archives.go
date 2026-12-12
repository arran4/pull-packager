// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"strings"
)

func (a goReleaserArchive) archiveID() string {
	if a.ID == "" {
		return "default"
	}
	return a.ID
}

// A literal family prefix is enough for conventional archives such as
// project_VERSION_OS_ARCH and project-cgi_VERSION_OS_ARCH. Do not evaluate
// arbitrary GoReleaser templates or use archive contents to identify a build.
func (a goReleaserArchive) prefix(project string) (string, error) {
	if a.NameTemplate == "" {
		return project + "_", nil
	}
	t := strings.TrimSpace(a.NameTemplate)
	t = strings.NewReplacer("{{ .ProjectName }}", project, "{{.ProjectName}}", project).Replace(t)
	prefix, _, _ := strings.Cut(t, "{{")
	if !namePattern.MatchString(prefix) || !strings.ContainsAny(prefix[len(prefix)-1:], "_-.") {
		return "", fmt.Errorf("archive %q requires explicit assets: nonliteral family prefix", a.archiveID())
	}
	return prefix, nil
}

func selectGoReleaserArchive(h goReleaserHints, project string, cfg Target, assets []Asset) (goReleaserHints, []Asset, error) {
	if h.Project != "" {
		project = h.Project
	}
	explicitAssets := cfg.Asset != "" || len(cfg.Assets) != 0
	explicitBinaries := cfg.Binary != "" || len(cfg.Binaries) != 0
	if cfg.ArchiveID == "" && (len(h.Archives) <= 1 || explicitAssets && explicitBinaries) {
		return h, assets, nil
	}
	wanted := cfg.ArchiveID
	if wanted == "" {
		wanted = "default"
	}
	if len(h.Archives) == 0 {
		if wanted == "default" {
			return h, assets, nil
		}
		return h, nil, fmt.Errorf("GoReleaser archive %q not declared", wanted)
	}
	var chosen goReleaserArchive
	found := false
	ids := map[string]bool{}
	for _, a := range h.Archives {
		id := a.archiveID()
		if ids[id] {
			return h, nil, fmt.Errorf("duplicate GoReleaser archive ID %q", id)
		}
		ids[id] = true
		if id == wanted {
			chosen, found = a, true
		}
	}
	if !found {
		return h, nil, fmt.Errorf("GoReleaser archive %q not declared; specify archive-id", wanted)
	}
	if len(h.Archives) == 1 {
		return h, assets, nil
	}
	prefix, err := chosen.prefix(project)
	if err != nil {
		return h, nil, err
	}
	for _, other := range h.Archives {
		if other.archiveID() == wanted {
			continue
		}
		otherPrefix, err := other.prefix(project)
		if err != nil {
			return h, nil, err
		}
		if strings.HasPrefix(prefix, otherPrefix) || strings.HasPrefix(otherPrefix, prefix) {
			return h, nil, fmt.Errorf("overlapping GoReleaser archive prefixes %q and %q; specify assets and binaries", prefix, otherPrefix)
		}
	}
	var selected []Asset
	for _, a := range assets {
		if strings.HasPrefix(a.Name, prefix) {
			selected = append(selected, a)
		}
	}
	if len(selected) == 0 {
		return h, nil, fmt.Errorf("no release assets for GoReleaser archive %q", wanted)
	}
	for _, name := range append(append([]string(nil), cfg.Assets...), cfg.Asset) {
		if name == "" {
			continue
		}
		if _, err := chooseAsset(selected, name); err != nil {
			return h, nil, fmt.Errorf("explicit asset %q is not in GoReleaser archive %q", name, wanted)
		}
	}
	h.Archives = []goReleaserArchive{chosen}
	return h, selected, nil
}
