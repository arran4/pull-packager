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

// stageNewGentooMetadata only fills the first-registration gap. It never
// rewrites existing metadata, or guesses maintainers/USE descriptions for an
// existing directory. The producer is the already verified release identity.
func stageNewGentooMetadata(base fs.FS, snapshot *os.Root, pkg, repo string, policy gentooMetadataPolicy) error {
	if _, err := fs.Lstat(base, pkg); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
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
