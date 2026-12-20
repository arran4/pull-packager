// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

const gentooProvenancePrefix = "# pull-packager-ebuild:"

func gentooProvenanceLine(repo, pkg string) string {
	return gentooProvenancePrefix + " v1 " + repo + " " + pkg + "\n"
}

// Parse a standalone comment in the initial header without evaluating shell.
func gentooRecipeProvenance(data []byte) (repo, pkg string, err error) {
	header := true
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, gentooProvenancePrefix) {
			fields := strings.Fields(strings.TrimPrefix(line, gentooProvenancePrefix))
			if !header || repo != "" || len(fields) != 3 || fields[0] != "v1" || !repoPattern.MatchString(fields[1]) {
				return "", "", fmt.Errorf("invalid or repeated Pull Packager ebuild provenance")
			}
			category, pn, ok := strings.Cut(fields[2], "/")
			if !ok || !validGentooIdentity(category, pn) {
				return "", "", fmt.Errorf("invalid package in Pull Packager ebuild provenance")
			}
			repo, pkg = fields[1], fields[2]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			header = false
		}
	}
	return repo, pkg, nil
}

// Legacy candidates require ownership already established in overlay metadata
// or retained ebuilds. First registrations need a self-describing recipe.
func verifyGentooOwnership(base fs.FS, repo, pkg string, hasProvenance bool) error {
	category, err := fs.Lstat(base, path.Dir(pkg))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && !category.IsDir() {
		return fmt.Errorf("category path is not a regular directory")
	}
	dir, err := fs.Lstat(base, pkg)
	if errors.Is(err, fs.ErrNotExist) {
		if !hasProvenance {
			return fmt.Errorf("new package requires Pull Packager ebuild provenance")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !dir.IsDir() {
		return fmt.Errorf("package path is not a regular directory")
	}
	owned := false
	addClaim := func(claim string) error {
		if !repoPattern.MatchString(claim) || !strings.EqualFold(claim, repo) {
			return fmt.Errorf("ownership conflict: %s is owned by %q, not %s", pkg, claim, repo)
		}
		owned = true
		return nil
	}
	metadata := path.Join(pkg, "metadata.xml")
	if info, err := fs.Lstat(base, metadata); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("metadata.xml is not a regular file")
		}
		body, err := fs.ReadFile(base, metadata)
		if err != nil {
			return err
		}
		var md struct {
			XMLName xml.Name `xml:"pkgmetadata"`
			Remotes []struct {
				Type string `xml:"type,attr"`
				ID   string `xml:",chardata"`
			} `xml:"upstream>remote-id"`
		}
		if err := xml.Unmarshal(body, &md); err != nil {
			return fmt.Errorf("invalid package metadata: %w", err)
		}
		for _, remote := range md.Remotes {
			if strings.EqualFold(remote.Type, "github") {
				if err := addClaim(strings.TrimSpace(remote.ID)); err != nil {
					return err
				}
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	entries, err := fs.ReadDir(base, pkg)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".ebuild") {
			continue
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("existing ebuild %s is not a regular file", entry.Name())
		}
		body, err := fs.ReadFile(base, path.Join(pkg, entry.Name()))
		if err != nil {
			return err
		}
		owner, atom, err := gentooRecipeProvenance(body)
		if err != nil {
			return err
		}
		if owner == "" {
			continue
		}
		if atom != pkg {
			return fmt.Errorf("existing ebuild provenance names %s instead of %s", atom, pkg)
		}
		if err := addClaim(owner); err != nil {
			return err
		}
	}
	if !owned {
		return fmt.Errorf("cannot establish existing package ownership")
	}
	return nil
}
