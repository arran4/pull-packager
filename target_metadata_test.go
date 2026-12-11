// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import "testing"

func TestTargetMetadata(t *testing.T) {
	global := Config{Name: "app", Description: "App", Homepage: "https://example.org", License: "MIT"}
	got := targetMetadata(global, Target{Name: "other", License: "Apache-2.0"})
	if got.Name != "other" || got.Description != global.Description || got.Homepage != global.Homepage || got.License != "Apache-2.0" {
		t.Fatalf("unexpected overlay: %+v", got)
	}
	if global.Name != "app" || global.License != "MIT" {
		t.Fatal("global metadata changed")
	}
}

func TestPrefixedTemplate(t *testing.T) {
	for _, tc := range []struct{ target, kind, legacy, filename, want string }{
		{"winget", "binary", "winget-installer.tmpl", "NAME.installer.yaml", "winget-binary/installer.yaml.tmpl"},
		{"cask", "binary", "cask-binary.tmpl", "NAME.rb", "cask-binary/NAME.rb.tmpl"},
	} {
		if got := prefixedTemplate(tc.target, tc.kind, tc.legacy, tc.filename); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
