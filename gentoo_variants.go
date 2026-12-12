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
	if preference != "" && preference != "ignore" && rank[preference] == 0 {
		return nil, fmt.Errorf("unsupported ARM variant %q", preference)
	}
	var selected, family string
	var armNames []string
	seen := map[string]bool{}
	unknown := false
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
		if preference == "ignore" {
			continue
		}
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
			unknown = true
			continue
		}
		if seen[token] {
			return nil, fmt.Errorf("duplicate ARM variant %s", token)
		}
		seen[token] = true
		// A differing build name or ABI must not be hidden by the preference.
		stem := strings.Replace(name, token, "{GOARM}", 1)
		if family != "" && family != stem {
			return nil, fmt.Errorf("distinct ARM archive families; select assets explicitly")
		}
		family = stem
		if token == preference {
			selected = name
		}
	}
	if preference == "ignore" {
		return result, nil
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
	if preference == "" {
		return nil, fmt.Errorf("multiple ARM32 archives; set arm-variant to armv5, armv6, armv7 or ignore, or select assets explicitly: %s", strings.Join(armNames, ", "))
	}
	if selected == "" {
		return nil, fmt.Errorf("requested or unambiguous ARM variant not found; select assets explicitly")
	}
	if unknown {
		return nil, fmt.Errorf("ambiguous ARM archive without explicit GOARM; select assets explicitly")
	}
	return append(result, selected), nil
}
