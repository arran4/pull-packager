// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/mail"
	"os"
	"path"
	"strings"

	"github.com/arran4/g2"
)

// GentooMaintainer is an explicit package contact, never inferred
// from a producer's identity, GitHub account or release author.
type GentooMaintainer struct {
	Type  string `json:"type"`
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

// Reject unknown contact fields instead of silently discarding declared intent.
func (m *GentooMaintainer) UnmarshalJSON(data []byte) error {
	type maintainer GentooMaintainer
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode((*maintainer)(m))
}

type gentooMetadataPolicy struct {
	// Legacy configuration may omit this field or explicitly declare no
	// contacts. Nonempty unscoped defaults require migration before adoption.
	Maintainers []GentooMaintainer       `json:"maintainers,omitempty"`
	Fallbacks   []gentooMetadataFallback `json:"fallbacks,omitempty"`
}

type gentooMetadataFallback struct {
	Repository  string              `json:"repository"`
	Package     string              `json:"package,omitempty"`
	Maintainers *[]GentooMaintainer `json:"maintainers"`
}

func (policy gentooMetadataPolicy) fallback(pkg, repo string) []GentooMaintainer {
	var repository []GentooMaintainer
	for _, f := range policy.Fallbacks {
		if !strings.EqualFold(f.Repository, repo) {
			continue
		}
		if f.Package == pkg {
			return *f.Maintainers
		}
		if f.Package == "" {
			repository = *f.Maintainers
		}
	}
	return repository
}

func parseGentooMetadataPolicy(config map[string][]byte) (gentooMetadataPolicy, error) {
	var policy gentooMetadataPolicy
	raw, exists := config["gentoo-metadata.json"]
	if !exists {
		return policy, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return policy, fmt.Errorf("gentoo-metadata.json: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return policy, fmt.Errorf("gentoo-metadata.json: trailing data")
	}
	if len(policy.Maintainers) != 0 {
		return policy, fmt.Errorf("gentoo-metadata.json: unscoped maintainers are no longer supported; migrate to explicit repository/package fallbacks")
	}
	seen := map[string]bool{}
	for _, f := range policy.Fallbacks {
		category, pn, ok := strings.Cut(f.Package, "/")
		if !repoPattern.MatchString(f.Repository) || f.Package != "" && (!ok || !validGentooIdentity(category, pn)) || f.Maintainers == nil {
			return policy, fmt.Errorf("gentoo-metadata.json: fallback requires a valid repository, optional category/package, and explicit maintainers")
		}
		key := strings.ToLower(f.Repository) + " " + f.Package
		if seen[key] {
			return policy, fmt.Errorf("gentoo-metadata.json: duplicate fallback scope %s", key)
		}
		seen[key] = true
		if err := validateGentooMaintainers(*f.Maintainers); err != nil {
			return policy, fmt.Errorf("gentoo-metadata.json: %w", err)
		}
	}
	return policy, nil
}

func validateGentooMaintainers(maintainers []GentooMaintainer) error {
	seen := map[string]bool{}
	for _, m := range maintainers {
		addr, err := mail.ParseAddress(m.Email)
		switch {
		case err != nil || addr.Address != m.Email || addr.Name != "" || strings.ContainsAny(m.Email, "\r\n\t"):
			return fmt.Errorf("invalid maintainer email")
		case m.Type != "person" && m.Type != "project":
			return fmt.Errorf("maintainer type must be person or project")
		case seen[strings.ToLower(m.Email)]:
			return fmt.Errorf("duplicate maintainer")
		case strings.ContainsAny(m.Name, "\r\n\t"):
			return fmt.Errorf("invalid maintainer name")
		}
		seen[strings.ToLower(m.Email)] = true
	}
	return nil
}

// stageGentooMetadata generates defaults for a new package. An explicit,
// receiver-owned before/after pair can replace existing bytes exactly once.
func stageGentooMetadata(base fs.FS, snapshot *os.Root, pkg, repo string, policy gentooMetadataPolicy, producer []byte) (bool, error) {
	old, err := fs.ReadFile(base, path.Join(pkg, "metadata.xml"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	existing := err == nil
	prefix := path.Join("metadata/pull-packager", pkg)
	overridePath := path.Join(prefix, "after.xml")
	for dir := prefix; dir != "."; dir = path.Dir(dir) {
		info, err := fs.Lstat(base, dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		if err == nil && !info.IsDir() {
			return false, fmt.Errorf("invalid Gentoo metadata configuration directory %s", dir)
		}
	}
	info, err := fs.Lstat(base, overridePath)
	if err == nil {
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("invalid Gentoo metadata override %s", overridePath)
		}
		data, err := fs.ReadFile(base, overridePath)
		if err != nil {
			return false, err
		}
		if existing && bytes.Equal(old, data) {
			fmt.Fprintf(os.Stderr, "%s metadata: reviewed receiver override already applied\n", pkg)
			return false, nil
		}
		if _, err := fs.Stat(base, pkg); err == nil {
			beforePath := path.Join(prefix, "before.xml")
			info, err := fs.Lstat(base, beforePath)
			if !existing || err != nil || !info.Mode().IsRegular() {
				return false, fmt.Errorf("Gentoo metadata override for %s needs an existing file and regular before.xml", pkg)
			}
			before, err := fs.ReadFile(base, beforePath)
			if err != nil {
				return false, err
			}
			if !bytes.Equal(old, before) {
				return false, fmt.Errorf("Gentoo metadata override for %s no longer matches before.xml", pkg)
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		md, err := g2.ParseMetadataBytes(data)
		if err != nil {
			return false, fmt.Errorf("Gentoo metadata override for %s: %w", pkg, err)
		}
		parsed, ok := md.(*g2.PkgMetadata)
		matched := false
		if ok && parsed.Upstream != nil {
			for _, remote := range parsed.Upstream.RemoteID {
				if strings.EqualFold(remote.Type, "github") {
					if !strings.EqualFold(strings.TrimSpace(remote.Text), repo) {
						return false, fmt.Errorf("Gentoo metadata override for %s conflicts with producer %s", pkg, repo)
					}
					matched = true
				}
			}
		}
		if !matched {
			return false, fmt.Errorf("Gentoo metadata override for %s must declare producer %s", pkg, repo)
		}
		if err := snapshot.MkdirAll(pkg, 0755); err != nil {
			return false, err
		}
		fmt.Fprintf(os.Stderr, "%s metadata: reviewed receiver override\n", pkg)
		return true, snapshot.WriteFile(path.Join(pkg, "metadata.xml"), data, 0644)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if _, err := fs.Lstat(base, pkg); err == nil {
		if existing {
			fmt.Fprintf(os.Stderr, "%s metadata: existing XML preserved\n", pkg)
		}
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if len(producer) != 0 {
		if err := snapshot.MkdirAll(pkg, 0755); err != nil {
			return false, err
		}
		fmt.Fprintf(os.Stderr, "%s metadata: producer declaration (%s)\n", pkg, repo)
		return true, snapshot.WriteFile(path.Join(pkg, "metadata.xml"), producer, 0644)
	}
	maintainers := policy.fallback(pkg, repo)
	if maintainers != nil {
		fmt.Fprintf(os.Stderr, "%s metadata: scoped receiver fallback\n", pkg)
	} else {
		fmt.Fprintf(os.Stderr, "%s metadata: maintainer-needed (no declared contact)\n", pkg)
	}
	return true, writeGeneratedGentooMetadata(snapshot, pkg, repo, maintainers)
}

func writeGeneratedGentooMetadata(snapshot *os.Root, pkg, repo string, maintainers []GentooMaintainer) error {
	data, err := generatedGentooMetadata(pkg, repo, maintainers)
	if err != nil {
		return err
	}
	if err := snapshot.MkdirAll(pkg, 0755); err != nil {
		return err
	}
	return snapshot.WriteFile(path.Join(pkg, "metadata.xml"), data, 0644)
}

func generatedGentooMetadata(pkg, repo string, maintainers []GentooMaintainer) ([]byte, error) {
	if !repoPattern.MatchString(repo) {
		return nil, fmt.Errorf("invalid metadata producer identity")
	}
	category, pn, ok := strings.Cut(pkg, "/")
	if !ok || !validGentooIdentity(category, pn) {
		return nil, fmt.Errorf("invalid metadata package identity")
	}
	md := g2.PkgMetadata{Upstream: &g2.Upstream{
		RemoteID: []g2.RemoteID{{Type: "github", Text: repo}},
	}}
	if err := validateGentooMaintainers(maintainers); err != nil {
		return nil, err
	}
	for _, m := range maintainers {
		md.Maintainers = append(md.Maintainers, g2.Maintainer{Type: m.Type, Email: m.Email, Name: m.Name})
	}
	if len(md.Maintainers) == 0 {
		md.Comments = append(md.Comments, "maintainer-needed")
	}
	body, err := xml.MarshalIndent(&md, "", "\t")
	if err != nil {
		return nil, err
	}
	data := append([]byte(xml.Header+`<!DOCTYPE pkgmetadata SYSTEM "https://www.gentoo.org/dtd/metadata.dtd">`+"\n"), body...)
	data = append(data, '\n')
	return data, nil
}
