// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/json"
	"testing"
)

func TestNestedTemplateExtensions(t *testing.T) {
	for _, output := range []string{"scoop-binary/package.json", "flatpak-binary/manifest.json"} {
		name := output + ".yaml.tmpl"
		files := map[string][]byte{name: []byte("version: {{ json .Version }}\nvalues: [1, true, \"two\"]\n")}
		selected, err := selectPackageTemplate(files, output)
		if err != nil || selected != name {
			t.Fatalf("select %s: %s %v", output, selected, err)
		}
		raw, err := renderPackageTemplate(selected, output, files, TemplateData{Version: "1.2.3"})
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil || value["version"] != "1.2.3" {
			t.Fatalf("conversion: %s %v", raw, err)
		}
		files[output+".xml.tmpl"] = []byte("<root/>")
		if _, err := selectPackageTemplate(files, output); err == nil {
			t.Fatal("accepted unsupported XML conversion")
		}
	}
	files := map[string][]byte{"app.metainfo.xml.tmpl": []byte("<release>{{ .Version }}</release>")}
	raw, err := renderPackageTemplate("app.metainfo.xml.tmpl", "app.metainfo.xml", files, TemplateData{Version: "1"})
	if err != nil || string(raw) != "<release>1</release>" {
		t.Fatalf("ordinary template: %s %v", raw, err)
	}
	for _, input := range []string{"[1, true, \"two\"]", "hello"} {
		if _, err := convertYAMLToJSON("input", []byte(input)); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []string{"a: 1\na: 2", "1: one", "a: .nan", "a: 1\n---\nb: 2"} {
		if _, err := convertYAMLToJSON("input", []byte(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestIdentityTemplateChains(t *testing.T) {
	for _, tc := range []struct {
		name, output, input, want string
	}{
		{"a.yaml.yaml.tmpl", "a.yaml", "# comment\nx: 1\n", "# comment\nx: 1\n"},
		{"a.json.json.tmpl", "a.json", "{\"x\":1}", "{\"x\":1}"},
		{"a.json.yaml.yaml.tmpl", "a.json", "x: 1\n", "{\n  \"x\": 1\n}\n"},
		{"a.json.json.yaml.yaml.tmpl", "a.json", "x: 1\n", "{\n  \"x\": 1\n}\n"},
	} {
		files := map[string][]byte{tc.name: []byte(tc.input)}
		selected, err := selectPackageTemplate(files, tc.output)
		if err != nil || selected != tc.name {
			t.Fatalf("select %q: %q %v", tc.name, selected, err)
		}
		got, err := renderPackageTemplate(selected, tc.output, files, TemplateData{})
		if err != nil || string(got) != tc.want {
			t.Fatalf("render %q: %q %v", tc.name, got, err)
		}
	}
}
