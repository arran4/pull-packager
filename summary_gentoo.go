// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"sort"
	"strings"

	"github.com/arran4/g2"
)

// Gentoo publication supplies complete before/after package snapshots. Direct
// summarize callers may provide partial snapshots; only observed files count.
func summaryPackagePath(name string) string {
	parts := strings.SplitN(name, "/", 3)
	if len(parts) != 3 {
		return ""
	}
	switch parts[0] {
	case "packages", "manifests", "flatpak", "bucket", "Casks", "Formula":
		return ""
	}
	return parts[0] + "/" + parts[1]
}

func gentooCacheSummaryPath(name string) bool {
	return strings.HasPrefix(name, "metadata/md5-cache/")
}

func gentooSummary(before, after fs.FS, names []string) (map[string]PackageChange, error) {
	packages := map[string]PackageChange{}
	cacheRecipes := map[string]string{}
	for _, name := range names {
		if gentooCacheSummaryPath(name) {
			continue
		}
		pkg := summaryPackagePath(name)
		if pkg == "" {
			continue
		}
		rel := strings.TrimPrefix(name, pkg+"/")
		if rel == "Manifest" || rel == "metadata.xml" || strings.HasPrefix(rel, "files/") ||
			(!strings.Contains(rel, "/") && strings.HasPrefix(rel, path.Base(pkg)+"-") && strings.HasSuffix(rel, ".ebuild")) {
			packages[pkg] = PackageChange{Package: pkg, Gentoo: true}
		}
		if !strings.Contains(rel, "/") && strings.HasPrefix(rel, path.Base(pkg)+"-") && strings.HasSuffix(rel, ".ebuild") {
			cache := path.Join("metadata/md5-cache", path.Dir(pkg), strings.TrimSuffix(rel, ".ebuild"))
			if previous, exists := cacheRecipes[cache]; exists && previous != name {
				return nil, fmt.Errorf("ambiguous Gentoo cache recipe %s", cache)
			}
			cacheRecipes[cache] = name
		}
	}
	// Associate a cache only with an exact observed ebuild, not a guessed PF.
	for _, name := range names {
		if gentooCacheSummaryPath(name) && cacheRecipes[name] == "" {
			return nil, fmt.Errorf("Gentoo cache summary has no exact recipe: %s", name)
		}
	}
	for pkg, row := range packages {
		var oldVersions, newVersions, versions, notes, otherNotes []string
		var oldManifest, newManifest []byte
		var oldManifestPresent, newManifestPresent bool
		changed, versionDelta := false, false
		for _, name := range names {
			if recipe := cacheRecipes[name]; recipe != "" {
				if summaryPackagePath(recipe) != pkg {
					continue
				}
				old, oldErr := fs.ReadFile(before, name)
				next, nextErr := fs.ReadFile(after, name)
				if oldErr != nil && !errors.Is(oldErr, fs.ErrNotExist) {
					return nil, oldErr
				}
				if nextErr != nil && !errors.Is(nextErr, fs.ErrNotExist) {
					return nil, nextErr
				}
				status := summaryFileStatus(old, next, oldErr == nil, nextErr == nil)
				if status == "" {
					continue
				}
				changed = true
				// Cache transitions accompanying version additions/removals are
				// implicit. A retained recipe's cache-only repair is material.
				_, oldRecipeErr := fs.Stat(before, recipe)
				_, nextRecipeErr := fs.Stat(after, recipe)
				if oldRecipeErr != nil && !errors.Is(oldRecipeErr, fs.ErrNotExist) {
					return nil, oldRecipeErr
				}
				if nextRecipeErr != nil && !errors.Is(nextRecipeErr, fs.ErrNotExist) {
					return nil, nextRecipeErr
				}
				if oldRecipeErr == nil && nextRecipeErr == nil {
					version := strings.TrimSuffix(strings.TrimPrefix(path.Base(recipe), path.Base(pkg)+"-"), ".ebuild")
					note := "md5-cache " + version + " " + strings.ToLower(status)
					notes = append(notes, note)
					otherNotes = append(otherNotes, note)
				}
				continue
			}
			if summaryPackagePath(name) != pkg {
				continue
			}
			old, oldErr := fs.ReadFile(before, name)
			newData, newErr := fs.ReadFile(after, name)
			if oldErr != nil && !errors.Is(oldErr, fs.ErrNotExist) {
				return nil, oldErr
			}
			if newErr != nil && !errors.Is(newErr, fs.ErrNotExist) {
				return nil, newErr
			}
			same := oldErr == nil && newErr == nil && bytes.Equal(old, newData)
			changed = changed || !same
			rel := strings.TrimPrefix(name, pkg+"/")
			prefix := path.Base(pkg) + "-"
			switch {
			case !strings.Contains(rel, "/") && strings.HasPrefix(rel, prefix) && strings.HasSuffix(rel, ".ebuild"):
				version := strings.TrimSuffix(strings.TrimPrefix(rel, prefix), ".ebuild")
				if oldErr == nil {
					oldVersions = append(oldVersions, version)
				}
				if newErr == nil {
					newVersions = append(newVersions, version)
				}
				switch {
				case oldErr != nil:
					versions = append(versions, "+"+version)
					versionDelta = true
				case newErr != nil:
					versions = append(versions, "−"+version)
					versionDelta = true
				default:
					versions = append(versions, version)
					if !same {
						note := "ebuild " + version + " edited"
						notes = append(notes, note)
						otherNotes = append(otherNotes, note)
					}
				}
			case rel == "Manifest":
				oldManifest, newManifest = old, newData
				oldManifestPresent, newManifestPresent = oldErr == nil, newErr == nil
			case rel == "metadata.xml" && !same:
				details := metadataNotes(old, newData, oldErr == nil, newErr == nil)
				notes = append(notes, details...)
				// The status already records addition/removal; retain only the semantic detail here.
				if oldErr != nil || newErr != nil {
					details = details[1:]
				}
				row.Metadata = summaryFileCell(summaryFileStatus(old, newData, oldErr == nil, newErr == nil), details)
			case !same:
				action := " updated"
				if oldErr != nil {
					action = " added"
				} else if newErr != nil {
					action = " removed"
				}
				notes = append(notes, rel+action)
				otherNotes = append(otherNotes, rel+action)
			}
		}
		if changed {
			details := manifestNotes(oldManifest, newManifest, oldManifestPresent, newManifestPresent, len(oldVersions) > 0, len(newVersions) > 0, versionDelta)
			notes = append(notes, details...)
			row.Manifest = summaryFileCell(summaryFileStatus(oldManifest, newManifest, oldManifestPresent, newManifestPresent), details)
			row.OtherNotes = strings.Join(otherNotes, "; ")
			row.Before = strings.Join(oldVersions, ", ")
			row.After = strings.Join(newVersions, ", ")
			row.Versions = strings.Join(versions, ", ")
			row.Notes = strings.Join(notes, "; ")
			row.Change = row.Notes // preserve existing custom summary template field
		}
		packages[pkg] = row
	}
	return packages, nil
}

// summaryFileStatus describes observed file presence/content, separately from semantic diagnostics.
func summaryFileStatus(old, next []byte, oldPresent, nextPresent bool) string {
	switch {
	case !oldPresent && nextPresent:
		return "Added"
	case oldPresent && !nextPresent:
		return "Removed"
	case oldPresent && nextPresent && !bytes.Equal(old, next):
		return "Modified"
	default:
		return ""
	}
}

func summaryFileCell(status string, details []string) string {
	if status == "" {
		return strings.Join(details, "; ")
	}
	if len(details) == 0 {
		return status
	}
	return status + "; " + strings.Join(details, "; ")
}

type useKey struct{ name, lang, restrict string }

func (k useKey) label() string {
	label := k.name
	if k.lang != "" {
		label += " (" + k.lang + ")"
	}
	if k.restrict != "" {
		label += " [" + k.restrict + "]"
	}
	return label
}
func useFlags(meta *g2.PkgMetadata) (map[useKey]string, bool) {
	flags := map[useKey]string{}
	for _, u := range meta.Use {
		for _, flag := range u.Flags {
			key := useKey{flag.Name, u.Lang, flag.Restrict}
			if flag.Name == "" {
				return nil, false
			}
			if _, exists := flags[key]; exists {
				return nil, false
			}
			flags[key] = strings.Join(strings.Fields(flag.Text), " ")
		}
	}
	return flags, true
}

func parsePackageMetadata(data []byte, present bool) (*g2.PkgMetadata, bool) {
	if !present {
		return &g2.PkgMetadata{}, true
	}
	value, err := g2.ParseMetadataBytes(data)
	meta, ok := value.(*g2.PkgMetadata)
	return meta, err == nil && ok && meta != nil
}

func normalDescriptions(meta *g2.PkgMetadata) []g2.LongDescription {
	descriptions := append([]g2.LongDescription(nil), meta.LongDescription...)
	for i := range descriptions {
		descriptions[i].Body = strings.Join(strings.Fields(descriptions[i].Body), " ")
	}
	sort.Slice(descriptions, func(i, j int) bool {
		a, b := descriptions[i], descriptions[j]
		if a.Lang != b.Lang {
			return a.Lang < b.Lang
		}
		if a.Restrict != b.Restrict {
			return a.Restrict < b.Restrict
		}
		return a.Body < b.Body
	})
	return descriptions
}

func metadataNotes(old, newData []byte, oldPresent, newPresent bool) []string {
	var notes []string
	if !oldPresent {
		notes = append(notes, "metadata.xml added")
	}
	if !newPresent {
		notes = append(notes, "metadata.xml removed")
	}
	prev, aOK := parsePackageMetadata(old, oldPresent)
	next, bOK := parsePackageMetadata(newData, newPresent)
	if !aOK || !bOK {
		return append(notes, "metadata.xml semantic evidence invalid")
	}
	a, afOK := useFlags(prev)
	b, bfOK := useFlags(next)
	if !afOK || !bfOK {
		notes = append(notes, "USE flag evidence ambiguous")
	} else {
		var keys []useKey
		for k := range a {
			keys = append(keys, k)
		}
		for k := range b {
			if _, ok := a[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			x, y := keys[i], keys[j]
			if x.name != y.name {
				return x.name < y.name
			}
			if x.lang != y.lang {
				return x.lang < y.lang
			}
			return x.restrict < y.restrict
		})
		for _, k := range keys {
			x, xOK := a[k]
			y, yOK := b[k]
			switch {
			case !xOK:
				notes = append(notes, "USE +"+k.label())
			case !yOK:
				notes = append(notes, "USE −"+k.label())
			case x != y:
				notes = append(notes, "USE "+k.label()+" description changed")
			}
		}
	}
	if !reflect.DeepEqual(normalDescriptions(prev), normalDescriptions(next)) {
		label := "description changed"
		if len(prev.LongDescription) == 0 {
			label = "description added"
		} else if len(next.LongDescription) == 0 {
			label = "description removed"
		}
		notes = append(notes, label)
	}
	if !reflect.DeepEqual(prev.Maintainers, next.Maintainers) {
		notes = append(notes, "maintainers changed")
	}
	if !reflect.DeepEqual(prev.Upstream, next.Upstream) {
		notes = append(notes, "upstream metadata changed")
	}
	if !reflect.DeepEqual(prev.Slots, next.Slots) {
		notes = append(notes, "slot metadata changed")
	}
	if !reflect.DeepEqual(prev.StabilizeAllArches, next.StabilizeAllArches) || !reflect.DeepEqual(prev.StraightToStable, next.StraightToStable) {
		notes = append(notes, "stabilisation metadata changed")
	}
	if len(notes) == 0 {
		notes = append(notes, "metadata.xml updated (no tracked semantic changes)")
	}
	return notes
}

type distSummaryRecord struct {
	size   int64
	hashes map[string]string
}

// Interpret records, not distfile contents. Reject missing or ambiguous record
// evidence rather than reporting a checksum change from an invalid Manifest.
func distSummary(data []byte) (map[string]distSummaryRecord, bool) {
	manifest, err := g2.ParseManifestContent(string(data))
	if err != nil || len(g2.ValidateManifest(manifest, nil)) != 0 {
		return nil, false
	}
	records := map[string]distSummaryRecord{}
	for _, entry := range manifest.Entries {
		if entry.Type != "DIST" {
			continue
		}
		record := distSummaryRecord{size: entry.Size, hashes: map[string]string{}}
		for _, hash := range entry.Hashes {
			record.hashes[hash.Type] = strings.ToLower(hash.Value)
		}
		records[entry.Filename] = record
	}
	return records, true
}

// Routine DIST additions/removals accompanying version transitions are implicit.
// Flag missing/invalid evidence or unexpected changes to retained records.
func manifestNotes(old, newData []byte, oldPresent, newPresent, oldHasVersions, newHasVersions, versionDelta bool) []string {
	if (!oldPresent && oldHasVersions) || (!newPresent && newHasVersions) {
		return []string{"Manifest evidence missing"}
	}
	prev, next := map[string]distSummaryRecord{}, map[string]distSummaryRecord{}
	oldValid, newValid := true, true
	if oldPresent {
		prev, oldValid = distSummary(old)
	}
	if newPresent {
		next, newValid = distSummary(newData)
	}
	if !oldValid || !newValid {
		return []string{"Manifest DIST record evidence invalid"}
	}
	var names []string
	for name := range prev {
		names = append(names, name)
	}
	for name := range next {
		if _, ok := prev[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var notes []string
	for _, name := range names {
		a, aOK := prev[name]
		b, bOK := next[name]
		switch {
		case !aOK:
			if !versionDelta {
				notes = append(notes, "Manifest DIST +"+name)
			}
		case !bOK:
			if !versionDelta {
				notes = append(notes, "Manifest DIST −"+name)
			}
		default:
			if a.size != b.size {
				notes = append(notes, "Manifest DIST size changed: "+name)
			}
			if !maps.Equal(a.hashes, b.hashes) {
				notes = append(notes, "Manifest DIST checksum records changed: "+name)
			}
		}
	}
	return notes
}
