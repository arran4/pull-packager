// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/xml"
	"fmt"
)

const nuspecNamespace = "http://schemas.microsoft.com/packaging/2015/06/nuspec.xsd"

type nuspecPackage struct {
	XMLName  xml.Name       `xml:"package"`
	XMLNS    string         `xml:"xmlns,attr"`
	Metadata nuspecMetadata `xml:"metadata"`
	Files    []nuspecFile   `xml:"files>file"`
}

type nuspecMetadata struct {
	ID                       string              `xml:"id"`
	Version                  string              `xml:"version"`
	Title                    string              `xml:"title"`
	Authors                  string              `xml:"authors"`
	Description              string              `xml:"description"`
	ProjectURL               string              `xml:"projectUrl"`
	RequireLicenseAcceptance bool                `xml:"requireLicenseAcceptance"`
	Dependencies             *nuspecDependencies `xml:"dependencies,omitempty"`
}

type nuspecDependencies struct {
	Items []nuspecDependency `xml:"dependency"`
}

type nuspecDependency struct {
	ID string `xml:"id,attr"`
}

type nuspecFile struct {
	Source string `xml:"src,attr"`
	Target string `xml:"target,attr"`
}

// xmlDocument holds an already-marshaled document. String cannot hide
// marshaling failures: nuspecXML returns those to template.Execute.
type xmlDocument string

func (d xmlDocument) String() string { return string(d) }

var _ fmt.Stringer = xmlDocument("")

func nuspecXML(d TemplateData) (xmlDocument, error) {
	pkg := nuspecPackage{
		XMLNS: nuspecNamespace,
		Metadata: nuspecMetadata{
			ID:          d.Target.ID,
			Version:     d.Version,
			Title:       d.Name,
			Authors:     d.Repository,
			Description: d.Description,
			ProjectURL:  d.Homepage,
		},
		Files: []nuspecFile{{Source: `tools\**`, Target: "tools"}},
	}
	if len(d.Target.Dependencies) != 0 {
		pkg.Metadata.Dependencies = &nuspecDependencies{}
		for _, id := range d.Target.Dependencies {
			pkg.Metadata.Dependencies.Items = append(pkg.Metadata.Dependencies.Items, nuspecDependency{ID: id})
		}
	}
	data, err := xml.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return "", err
	}
	return xmlDocument(xml.Header + string(data)), nil
}
