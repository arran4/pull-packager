// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/arran4/g2"
)

const gentooMetadataTarget = "gentoo-metadata"

func effectiveGentooMaintainers(c Config, t Target) *[]GentooMaintainer {
	if t.GentooMetadata != nil && t.GentooMetadata.Maintainers != nil {
		return t.GentooMetadata.Maintainers
	}
	if t.GentooMaintainers != nil {
		return t.GentooMaintainers
	}
	if c.GentooMetadata != nil && c.GentooMetadata.Maintainers != nil {
		return c.GentooMetadata.Maintainers
	}
	return c.GentooMaintainers
}

func gentooProducerMetadata(recipe File, repo string, maintainers []GentooMaintainer) (File, []byte, error) {
	pkg := path.Dir(recipe.Path)
	data, err := generatedGentooMetadata(pkg, repo, maintainers)
	if err != nil {
		return File{}, nil, err
	}
	return File{Target: gentooMetadataTarget, Asset: recipe.Asset + ".metadata.xml", Path: path.Join(pkg, "metadata.xml"), SHA256: digest(data)}, data, nil
}

func permittedGentooMetadata(p string) bool {
	parts := strings.Split(p, "/")
	return len(parts) == 3 && parts[2] == "metadata.xml" && validGentooIdentity(parts[0], parts[1])
}

// Both artifacts must occur together in the same verified release index.
// Legacy v1 releases have no companion entry and remain supported.
func gentooMetadataFiles(idx Index) (map[string]File, error) {
	recipes := map[string][]File{}
	assetCounts := map[string]int{}
	for _, f := range idx.Files {
		assetCounts[f.Asset]++
		if f.Target == "ebuild" {
			pkg := path.Dir(f.Path)
			recipes[pkg] = append(recipes[pkg], f)
		}
	}
	metadata := map[string]File{}
	for _, f := range idx.Files {
		if f.Target != gentooMetadataTarget {
			continue
		}
		pkg := path.Dir(f.Path)
		paired := recipes[pkg]
		if !permittedGentooMetadata(f.Path) || !namePattern.MatchString(f.Asset) || assetCounts[f.Asset] != 1 || len(paired) != 1 ||
			!permittedEbuild(paired[0].Path) || assetCounts[paired[0].Asset] != 1 || f.Asset != paired[0].Asset+".metadata.xml" {
			return nil, fmt.Errorf("invalid or unpaired Gentoo metadata entry %q", f.Path)
		}
		if _, duplicate := metadata[pkg]; duplicate {
			return nil, fmt.Errorf("duplicate Gentoo metadata entry %q", f.Path)
		}
		metadata[pkg] = f
	}
	return metadata, nil
}

// Validate producer bytes rather than rewriting them on the receiver. The
// contract requires actual native contacts or an explicit maintainer-needed
// comment, plus the independently verified upstream identity.
func validateProducerGentooMetadata(data []byte, repo string) error {
	md, err := g2.ParseMetadataBytes(data)
	if err != nil {
		return err
	}
	pkg, ok := md.(*g2.PkgMetadata)
	if !ok || pkg.XMLName.Space != "" || pkg.Upstream == nil {
		return fmt.Errorf("producer metadata must declare package upstream")
	}
	count := 0
	for _, remote := range pkg.Upstream.RemoteID {
		if strings.EqualFold(remote.Type, "github") {
			if !strings.EqualFold(strings.TrimSpace(remote.Text), repo) {
				return fmt.Errorf("producer metadata upstream conflicts with %s", repo)
			}
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("producer metadata must declare exactly one verified GitHub upstream")
	}
	var contacts []GentooMaintainer
	for _, m := range pkg.Maintainers {
		contacts = append(contacts, GentooMaintainer{Type: m.Type, Name: m.Name, Email: m.Email})
	}
	if err := validateGentooMaintainers(contacts); err != nil {
		return err
	}
	// G2 v0.0.110 preserves comments on output but its parser does not expose
	// XML comments. Check actual XML tokens, not an arbitrary string match.
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, needed, roots, directives := 0, 0, 0, 0
	declaredXML := false
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.Directive:
			// Never pass producer-controlled external identifiers, internal
			// subsets or entity declarations on to native validators.
			fields := strings.Fields(string(t))
			if depth != 0 || roots != 0 || directives != 0 || len(fields) != 4 ||
				fields[0] != "DOCTYPE" || fields[1] != "pkgmetadata" || fields[2] != "SYSTEM" ||
				!officialGentooDTD(fields[3]) {
				return fmt.Errorf("invalid producer metadata document type")
			}
			directives++
		case xml.ProcInst:
			if t.Target != "xml" || declaredXML || roots != 0 || directives != 0 {
				return fmt.Errorf("unexpected producer metadata processing instruction")
			}
			declaredXML = true
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(t)) != "" {
				return fmt.Errorf("unexpected producer metadata text outside root")
			}
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.Comment:
			if depth == 1 && strings.TrimSpace(string(t)) == "maintainer-needed" {
				needed++
			}
		}
	}
	if roots != 1 || len(contacts) == 0 && needed != 1 || len(contacts) > 0 && needed != 0 {
		return fmt.Errorf("producer metadata requires either contacts or one explicit maintainer-needed comment")
	}
	return nil
}

// Only the native public Gentoo metadata schema may be declared; validation
// parses XML locally, never retrieving even this external DTD.
func officialGentooDTD(value string) bool {
	for _, url := range []string{"http://www.gentoo.org/dtd/metadata.dtd", "https://www.gentoo.org/dtd/metadata.dtd"} {
		if value == string('"')+url+string('"') || value == "'"+url+"'" {
			return true
		}
	}
	return false
}
