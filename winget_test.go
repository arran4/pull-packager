// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestWinGetManifestTemplates(t *testing.T) {
	d := TemplateData{Version: "1.0.0", Name: "app", Description: "App", License: "MIT", Homepage: "https://example.com", Repository: "owner/app", Target: Target{ID: "owner.app", Binary: "app"}, Assets: []Asset{
		{Arch: "intel", URL: "https://example.com/x64.zip", SHA256: strings.Repeat("a", 64)},
		{Arch: "arm", URL: "https://example.com/arm64.zip", SHA256: strings.Repeat("b", 64)},
	}}
	for _, name := range []string{"version", "installer", "locale"} {
		body, err := defaults.ReadFile("defaults/winget-" + name + ".tmpl")
		if err != nil {
			t.Fatal(err)
		}
		data, err := render(string(body), d)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "PackageIdentifier: \"owner.app\"") || strings.Contains(string(data), "ManifestType: singleton") {
			t.Errorf("invalid %s manifest: %s", name, data)
		}
		if name == "installer" && (!strings.Contains(string(data), "Architecture: x64") || !strings.Contains(string(data), "Architecture: arm64")) {
			t.Errorf("missing installer: %s", data)
		}
	}
}
