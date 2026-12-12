// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestApplicationBundleRecipes(t *testing.T) {
	for _, target := range []string{"cask", "arch", "nix"} {
		cfg := Target{ID: "example", Binary: "example", Bundle: &ApplicationBundle{DesktopID: "org.example.App", Icon: "assets/icon.png", Categories: "Utility;"}}
		a := Asset{Name: "example-linux.zip", OS: "linux", Arch: "intel", URL: "https://example.invalid/example.zip", SHA256: "abc"}
		if target == "cask" {
			cfg.Bundle = &ApplicationBundle{App: "Example.app"}
			a.Name, a.OS, a.Arch = "example.dmg", "macos", "arm"
		}
		meta := Config{Name: "Example", Description: "Example desktop application"}
		if err := validateApplicationBundle(target, cfg, meta, []Asset{a}); err != nil {
			t.Fatal(err)
		}
		tpl, err := defaults.ReadFile("defaults/" + target + "-binary.tmpl")
		if err != nil {
			t.Fatal(err)
		}
		out, err := render(string(tpl), TemplateData{Name: meta.Name, Description: meta.Description, Version: "1.2.3", Target: cfg, Asset: a, Assets: []Asset{a}})
		if err != nil {
			t.Fatal(err)
		}
		want := "org.example.App.desktop"
		if target == "cask" {
			want = "app \"Example.app\""
		}
		if !strings.Contains(string(out), want) {
			t.Fatalf("%s: %s", target, out)
		}
	}
}

func TestInvalidApplicationBundle(t *testing.T) {
	cfg := Target{Binary: "app", Bundle: &ApplicationBundle{App: "../App.app"}}
	if validateApplicationBundle("cask", cfg, Config{}, nil) == nil {
		t.Fatal("accepted unsafe app path")
	}
	cfg.Bundle = &ApplicationBundle{DesktopID: "app", Icon: "../icon.png"}
	if validateApplicationBundle("arch", cfg, Config{}, nil) == nil {
		t.Fatal("accepted unsafe icon path")
	}
	if validateApplicationBundle("scoop", cfg, Config{}, nil) == nil {
		t.Fatal("accepted unsupported bundle target")
	}
}
