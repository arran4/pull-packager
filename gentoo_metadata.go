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

// Maintainers are chosen by the receiving overlay; they are not inferred
// from a producer's identity, GitHub account or release author.
type gentooMetadataMaintainer struct {
	Type  string `json:"type"`
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

type gentooMetadataPolicy struct {
	Maintainers []gentooMetadataMaintainer `json:"maintainers"`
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
	seen := map[string]bool{}
	for _, m := range policy.Maintainers {
		addr, err := mail.ParseAddress(m.Email)
		switch {
		case err != nil || addr.Address != m.Email || addr.Name != "" || strings.ContainsAny(m.Email, "\r\n\t"):
			return policy, fmt.Errorf("gentoo-metadata.json: invalid maintainer email")
		case m.Type != "person" && m.Type != "project":
			return policy, fmt.Errorf("gentoo-metadata.json: maintainer type must be person or project")
		case seen[strings.ToLower(m.Email)]:
			return policy, fmt.Errorf("gentoo-metadata.json: duplicate maintainer")
		case strings.ContainsAny(m.Name, "\r\n\t"):
			return policy, fmt.Errorf("gentoo-metadata.json: invalid maintainer name")
		}
		seen[strings.ToLower(m.Email)] = true
	}
	return policy, nil
}

// stageGentooMetadata generates defaults for a new package. An explicit,
// receiver-owned before/after pair can replace existing bytes exactly once.
func stageGentooMetadata(base fs.FS, snapshot *os.Root, pkg, repo string, policy gentooMetadataPolicy) (bool, error) {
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
		return true, snapshot.WriteFile(path.Join(pkg, "metadata.xml"), data, 0644)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if _, err := fs.Lstat(base, pkg); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, writeGeneratedGentooMetadata(snapshot, pkg, repo, policy)
}

func writeGeneratedGentooMetadata(snapshot *os.Root, pkg, repo string, policy gentooMetadataPolicy) error {
	if !repoPattern.MatchString(repo) {
		return fmt.Errorf("invalid metadata producer identity")
	}
	category, pn, ok := strings.Cut(pkg, "/")
	if !ok || !validGentooIdentity(category, pn) {
		return fmt.Errorf("invalid metadata package identity")
	}
	md := g2.PkgMetadata{Upstream: &g2.Upstream{
		RemoteID: []g2.RemoteID{{Type: "github", Text: repo}},
	}}
	for _, m := range policy.Maintainers {
		md.Maintainers = append(md.Maintainers, g2.Maintainer{Type: m.Type, Email: m.Email, Name: m.Name})
	}
	if len(md.Maintainers) == 0 {
		md.Comments = append(md.Comments, "maintainer-needed")
	}
	body, err := xml.MarshalIndent(&md, "", "\t")
	if err != nil {
		return err
	}
	data := append([]byte(xml.Header+`<!DOCTYPE pkgmetadata SYSTEM "https://www.gentoo.org/dtd/metadata.dtd">`+"\n"), body...)
	data = append(data, '\n')
	if err := snapshot.MkdirAll(pkg, 0755); err != nil {
		return err
	}
	return snapshot.WriteFile(path.Join(pkg, "metadata.xml"), data, 0644)
}
