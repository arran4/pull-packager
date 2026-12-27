// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arran4/g2"
)

const (
	gentooKeepLatest      = "keep_latest"
	gentooKeepPrereleases = "keep_prereleases"
)

// gentooRetentionPolicy preserves the original GoReleaser Gentoo contract.
// A zero count disables version retirement. This planner is deliberately not
// wired to publication until the receiver supports independently verified deletions.
type gentooRetentionPolicy struct {
	Keep     int
	Strategy string
}

func (p gentooRetentionPolicy) validate() error {
	if p.Keep < 0 {
		return fmt.Errorf("keep_versions must be nonnegative")
	}
	if p.Strategy != "" && p.Strategy != gentooKeepLatest && p.Strategy != gentooKeepPrereleases {
		return fmt.Errorf("invalid version_retention_strategy %q", p.Strategy)
	}
	if p.Keep > 0 && p.Strategy == "" {
		return fmt.Errorf("version_retention_strategy required with keep_versions > 0")
	}
	return nil
}

// Metadata must be verified by the caller: Owned means exact per-version
// producer provenance, not merely package-directory ownership. Slot and
// Keywords must be authoritative literal values, empty when uncertain.
type gentooRetentionItem struct {
	Name     string
	PVR      string
	Slot     string
	Keywords string
	Owned    bool
	Incoming bool
	Live     bool
}

func gentooRetentionBucket(v g2.GentooVersion) int {
	// Match the original GoReleaser and shared publisher contract: the
	// final PMS suffix determines the prerelease bucket; _p is stable.
	if len(v.Suffixes) == 0 {
		return 4
	}
	switch v.Suffixes[len(v.Suffixes)-1].Name {
	case "alpha":
		return 0
	case "beta":
		return 1
	case "pre":
		return 2
	case "rc":
		return 3
	default:
		return 4
	}
}

// planGentooRetention is a pure selection operation: no filesystem changes or
// remote writes. Preserve incoming versions even during an older backfill, as
// in the original GoReleaser planner. Never select unowned, live, or
// metadata-uncertain ebuilds for deletion. Group by slot and keyword coverage
// to avoid replacing a stable or architecture-specific ebuild with a version
// that cannot serve its users.
func planGentooRetention(policy gentooRetentionPolicy, items []gentooRetentionItem) ([]string, error) {
	if err := policy.validate(); err != nil {
		return nil, err
	}
	if policy.Keep == 0 {
		return nil, nil
	}
	type groupKey struct {
		Slot     string
		Keywords string
	}
	groups := map[groupKey][]gentooRetentionItem{}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.Name] {
			return nil, fmt.Errorf("duplicate retention item %q", item.Name)
		}
		seen[item.Name] = true
		v := g2.ParseGentooVersion(item.PVR)
		if !item.Owned || item.Live || !v.IsValid || item.Slot == "" || item.Keywords == "" {
			continue
		}
		keywords := strings.Fields(item.Keywords)
		slices.Sort(keywords)
		keywords = slices.Compact(keywords)
		key := groupKey{item.Slot, strings.Join(keywords, " ")}
		groups[key] = append(groups[key], item)
	}
	var deletes []string
	for _, group := range groups {
		slices.SortFunc(group, func(a, b gentooRetentionItem) int {
			if order := g2.CompareVersions(b.PVR, a.PVR); order != 0 {
				return order
			}
			return strings.Compare(a.Name, b.Name)
		})
		var maxima [5]string
		if policy.Strategy == gentooKeepPrereleases {
			for _, item := range group {
				bucket := gentooRetentionBucket(g2.ParseGentooVersion(item.PVR))
				if maxima[bucket] == "" {
					maxima[bucket] = item.PVR
				}
			}
		}
		var counts [5]int
		for _, item := range group {
			bucket := 0
			superseded := false
			if policy.Strategy == gentooKeepPrereleases {
				bucket = gentooRetentionBucket(g2.ParseGentooVersion(item.PVR))
				for _, later := range maxima[bucket+1:] {
					if later != "" && g2.CompareVersions(later, item.PVR) >= 0 {
						superseded = true
						break
					}
				}
			}
			keep := !superseded && counts[bucket] < policy.Keep
			if keep {
				counts[bucket]++
			}
			if !keep && !item.Incoming {
				deletes = append(deletes, item.Name)
			}
		}
	}
	slices.Sort(deletes)
	return deletes, nil
}
