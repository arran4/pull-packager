// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"io/fs"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type goReleaserNFPM struct {
	PackageName string      `yaml:"package_name"`
	Contents    []yaml.Node `yaml:"contents"`
	Maintainer  yaml.Node   `yaml:"maintainer"`
	Overrides   yaml.Node   `yaml:"overrides"`
}

type declaredArchiveFile struct {
	Src         string `yaml:"src"`
	Dst         string `yaml:"dst"`
	StripParent bool   `yaml:"strip_parent"`
}

type declaredNFPMFile struct {
	Src      string    `yaml:"src"`
	Dst      string    `yaml:"dst"`
	Type     string    `yaml:"type"`
	Packager yaml.Node `yaml:"packager"`
}

// Only literal paths are interpreted. GoReleaser templates, globs, symlinks,
// hooks and native-packager-specific install operations remain explicit.
func literalMember(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.HasPrefix(name, "-") && !strings.ContainsAny(name, "*?[]{}\\\r\n\t")
}

func declaredArchiveMembers(a goReleaserArchive) map[string]string {
	members := map[string]string{}
	for _, node := range a.Files {
		var f declaredArchiveFile
		if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
			f.Src = node.Value
		} else if node.Kind != yaml.MappingNode || node.Decode(&f) != nil {
			continue
		}
		if !literalMember(f.Src) {
			continue
		}
		dst := strings.TrimSuffix(f.Dst, "/")
		if dst != "" && !literalMember(dst) {
			continue
		}
		member := f.Src
		if f.StripParent {
			member = path.Base(member)
		}
		member = path.Join(dst, member)
		if previous, exists := members[f.Src]; exists && previous != member {
			// Repeated or conflicting paths are not a safe inference.
			members[f.Src] = ""
		} else {
			members[f.Src] = member
		}
	}
	return members
}

func applyGoReleaserDocumentation(h goReleaserHints, project string, cfg *Target) {
	if len(h.Archives) != 1 || (cfg.Dodoc != nil && cfg.Doman != nil) {
		return
	}
	if h.Project != "" {
		project = h.Project
	}
	members := declaredArchiveMembers(h.Archives[0])
	man, doc := map[string]bool{}, map[string]bool{}
	for _, pkg := range h.NFPMS {
		name := pkg.PackageName
		if name == "" {
			name = project
		}
		if !namePattern.MatchString(name) {
			continue
		}
		for _, node := range pkg.Contents {
			var f declaredNFPMFile
			if node.Kind != yaml.MappingNode || node.Decode(&f) != nil {
				continue
			}
			if f.Packager.Kind != 0 || (f.Type != "" && f.Type != "doc" && f.Type != "man") {
				continue
			}
			member := members[f.Src]
			if member == "" || path.Base(member) != path.Base(f.Dst) {
				continue
			}
			base := path.Base(member)
			uncompressed := strings.TrimSuffix(base, ".gz")
			section := strings.TrimPrefix(path.Ext(uncompressed), ".")
			if len(section) == 1 && section[0] >= '1' && section[0] <= '9' &&
				f.Dst == path.Join("/usr/share/man", "man"+section, base) {
				man[member] = true
			} else if f.Dst == path.Join("/usr/share/doc", name, base) {
				doc[member] = true
			}
		}
	}
	sorted := func(set map[string]bool) []string {
		var out []string
		for name := range set {
			out = append(out, name)
		}
		sort.Strings(out)
		return out
	}
	if cfg.Doman == nil {
		cfg.Doman = sorted(man)
	}
	if cfg.Dodoc == nil {
		cfg.Dodoc = sorted(doc)
	}
}
