// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"strings"
)

// Select only equivalent ARM32 archives. A Gentoo keyword is not a GOARM
// variant; retain the filename token until selection is complete.
func selectGentooARMVariant(assets []Asset, names []string, project, tag, preference string) ([]string, error) {
	rank := map[string]int{"armv5": 5, "armv6": 6, "armv7": 7}
	if preference != "" && rank[preference] == 0 {
		return nil, fmt.Errorf("unsupported ARM variant %q", preference)
	}
	var selected, family, variant string
	var armNames []string
	var result []string
	for _, name := range names {
		a, err := chooseAsset(assets, name)
		if err != nil {
			return nil, err
		}
		a, err = gentooPlatform(a, project, tag)
		if err != nil {
			return nil, err
		}
		if a.GentooArch != "arm" {
			result = append(result, name)
			continue
		}
		armNames = append(armNames, name)
		meanings := GenerateWordMeanings(project, []string{strings.TrimPrefix(tag, "v")}, []string{tag})
		meanings["armv5"] = &FilenamePartMeaning{Keyword: "~arm"}
		token := ""
		for _, part := range DecodeFilename(GroupAndSort(meanings), name) {
			if !part.ProjectName && !part.Version && !part.Tag && rank[part.Captured] != 0 && gentooFilenameToken(name, part.Captured) {
				if token != "" {
					return nil, fmt.Errorf("ambiguous ARM variant in %s", name)
				}
				token = part.Captured
			}
		}
		if token == "" {
			continue
		}
		// A differing build name or ABI must not be hidden by the preference.
		stem := strings.Replace(name, token, "{GOARM}", 1)
		if family != "" && family != stem {
			return nil, fmt.Errorf("distinct ARM archive families; select assets explicitly")
		}
		family = stem
		if preference != "" {
			if token == preference {
				if selected != "" {
					return nil, fmt.Errorf("duplicate preferred ARM variant")
				}
				selected, variant = name, token
			}
		} else if selected == "" || rank[token] < rank[variant] {
			selected, variant = name, token
		} else if token == variant {
			return nil, fmt.Errorf("duplicate ARM variant %s", token)
		}
	}
	if len(armNames) == 0 {
		if preference != "" {
			return nil, fmt.Errorf("requested ARM variant has no matching archive")
		}
		return result, nil
	}
	if len(armNames) == 1 && preference == "" {
		return append(result, armNames[0]), nil
	}
	if selected == "" {
		return nil, fmt.Errorf("requested or unambiguous ARM variant not found; select assets explicitly")
	}
	for _, name := range armNames {
		matched := false
		for token := range rank {
			if strings.Replace(name, token, "{GOARM}", 1) == family {
				matched = true
			}
		}
		if !matched {
			return nil, fmt.Errorf("ambiguous ARM archive %s; select assets explicitly", name)
		}
	}
	return append(result, selected), nil
}
