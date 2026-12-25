// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"path"
	"sort"
	"strconv"
	"strings"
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

func gentooSummary(before, after fs.FS, names []string) (map[string]PackageChange, error) {
	packages := map[string]PackageChange{}
	for _, name := range names {
		pkg := summaryPackagePath(name)
		if pkg == "" {
			continue
		}
		rel := strings.TrimPrefix(name, pkg+"/")
		if rel == "Manifest" || rel == "metadata.xml" || strings.HasPrefix(rel, "files/") ||
			(!strings.Contains(rel, "/") && strings.HasPrefix(rel, path.Base(pkg)+"-") && strings.HasSuffix(rel, ".ebuild")) {
			packages[pkg] = PackageChange{Package: pkg}
		}
	}
	for pkg, row := range packages {
		var oldVersions, newVersions, deltas, files []string
		changed := false
		manifestSeen := false
		for _, name := range names {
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
			if !strings.Contains(rel, "/") && strings.HasPrefix(rel, prefix) && strings.HasSuffix(rel, ".ebuild") {
				version := strings.TrimSuffix(strings.TrimPrefix(rel, prefix), ".ebuild")
				if oldErr == nil {
					oldVersions = append(oldVersions, version)
				}
				if newErr == nil {
					newVersions = append(newVersions, version)
				}
				switch {
				case oldErr != nil:
					deltas = append(deltas, "+"+version)
				case newErr != nil:
					deltas = append(deltas, "−"+version)
				case same:
					deltas = append(deltas, version+" retained")
				default:
					deltas = append(deltas, version+" edited")
				}
			} else if rel == "Manifest" {
				manifestSeen = true
				if !same {
					files = append(files, manifestSummary(old, newData, oldErr == nil, newErr == nil))
				}
			} else if !same {
				action := " updated"
				if oldErr != nil {
					action = " added"
				} else if newErr != nil {
					action = " removed"
				}
				files = append(files, rel+action)
			}
		}
		if changed {
			if !manifestSeen {
				files = append(files, "Manifest evidence missing")
			}
			row.Before = strings.Join(oldVersions, ", ")
			row.After = strings.Join(newVersions, ", ")
			row.Change = strings.Join(append(deltas, files...), "; ")
		}
		packages[pkg] = row
	}
	return packages, nil
}

type distSummaryRecord struct {
	size   uint64
	hashes map[string]string
}

// Interpret records, not distfile contents. Reject missing or ambiguous record
// evidence rather than reporting a checksum change from an invalid Manifest.
func distSummary(data []byte) (map[string]distSummaryRecord, bool) {
	records := map[string]distSummaryRecord{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if fields[0] != "DIST" {
			continue
		}
		if len(fields) < 5 || len(fields)%2 == 0 {
			return nil, false
		}
		size, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			return nil, false
		}
		if _, duplicate := records[fields[1]]; duplicate {
			return nil, false
		}
		record := distSummaryRecord{size: size, hashes: map[string]string{}}
		for i := 3; i < len(fields); i += 2 {
			if _, err := hex.DecodeString(fields[i+1]); err != nil {
				return nil, false
			}
			if _, duplicate := record.hashes[fields[i]]; duplicate {
				return nil, false
			}
			record.hashes[fields[i]] = strings.ToLower(fields[i+1])
		}
		records[fields[1]] = record
	}
	return records, true
}

func manifestSummary(old, newData []byte, oldPresent, newPresent bool) string {
	if !oldPresent || !newPresent {
		return "Manifest changed (before/after evidence missing)"
	}
	prev, oldValid := distSummary(old)
	next, newValid := distSummary(newData)
	if !oldValid || !newValid {
		return "Manifest changed (incomplete DIST record evidence)"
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
	var changes []string
	for _, name := range names {
		a, aOK := prev[name]
		b, bOK := next[name]
		switch {
		case !aOK:
			changes = append(changes, "DIST +"+name)
		case !bOK:
			changes = append(changes, "DIST −"+name)
		default:
			if a.size != b.size {
				changes = append(changes, "DIST size changed: "+name)
			}
			if !maps.Equal(a.hashes, b.hashes) {
				changes = append(changes, "DIST checksum records changed: "+name)
			}
		}
	}
	if len(changes) == 0 {
		return "Manifest updated (DIST records unchanged)"
	}
	return "Manifest: " + strings.Join(changes, ", ")
}
