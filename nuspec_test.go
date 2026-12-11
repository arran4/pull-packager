// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"
)

func TestNuspecScenarios(t *testing.T) {
	data, err := os.ReadFile("testdata/nuspec.txtar")
	if err != nil {
		t.Fatal(err)
	}
	body, err := defaults.ReadFile("defaults/chocolatey-binary/package.nuspec.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range txtar.Parse(data).Files {
		t.Run(scenario.Name, func(t *testing.T) {
			var input TemplateData
			if err := json.Unmarshal(scenario.Data, &input); err != nil {
				t.Fatal(err)
			}
			got, err := render(string(body), input)
			if err != nil {
				t.Fatal(err)
			}
			again, err := render(string(body), input)
			if err != nil || !bytes.Equal(got, again) {
				t.Fatalf("nondeterministic XML: %v", err)
			}
			var doc struct {
				XMLName  xml.Name
				Metadata struct {
					ID                       string `xml:"id"`
					Version                  string `xml:"version"`
					Title                    string `xml:"title"`
					Authors                  string `xml:"authors"`
					Description              string `xml:"description"`
					ProjectURL               string `xml:"projectUrl"`
					RequireLicenseAcceptance string `xml:"requireLicenseAcceptance"`
					Dependencies             *struct {
						Items []struct {
							ID string `xml:"id,attr"`
						} `xml:"dependency"`
					} `xml:"dependencies"`
				} `xml:"metadata"`
				Files []struct {
					Source string `xml:"src,attr"`
					Target string `xml:"target,attr"`
				} `xml:"files>file"`
			}
			if err := xml.Unmarshal(got, &doc); err != nil {
				t.Fatalf("invalid XML: %v\n%s", err, got)
			}
			if doc.XMLName.Local != "package" || doc.XMLName.Space != nuspecNamespace {
				t.Fatalf("unexpected XML root: %+v", doc.XMLName)
			}
			m := doc.Metadata
			if m.ID != input.Target.ID || m.Version != input.Version || m.Title != input.Name ||
				m.Authors != input.Repository || m.Description != input.Description ||
				m.ProjectURL != input.Homepage || m.RequireLicenseAcceptance != "false" {
				t.Fatalf("metadata mismatch: %+v", m)
			}
			if len(doc.Files) != 1 || doc.Files[0].Source != `tools\**` || doc.Files[0].Target != "tools" {
				t.Fatalf("unexpected file mappings: %+v", doc.Files)
			}
			if (m.Dependencies == nil) != (len(input.Target.Dependencies) == 0) {
				t.Fatalf("wrong dependency element presence: %s", got)
			}
			var deps []string
			if m.Dependencies != nil {
				for _, dep := range m.Dependencies.Items {
					deps = append(deps, dep.ID)
				}
			}
			if !slices.Equal(deps, input.Target.Dependencies) {
				t.Fatalf("dependencies = %v, want %v", deps, input.Target.Dependencies)
			}
		})
	}
}

func TestNuspecTemplateCompatibility(t *testing.T) {
	input := TemplateData{Name: "A & B", Target: Target{ID: "app"}}
	custom, err := render(`<custom>{{xml .Name}}</custom>`, input)
	if err != nil || string(custom) != "<custom>A &amp; B</custom>" {
		t.Fatalf("legacy XML helper: %s (%v)", custom, err)
	}
	got, err := render(`{{ nuspec . }}`, input)
	if err != nil || !strings.HasPrefix(string(got), xml.Header) {
		t.Fatalf("nuspec template helper: %s (%v)", got, err)
	}
}
