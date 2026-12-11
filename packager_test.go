// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

func TestConfig(t *testing.T) {
	fsys := fstest.MapFS{"config.txtar": {Data: []byte("Description\n-- sources.txt --\narran4/gocdm\n")}}
	files, err := load(fsys, "config.txtar")
	if err != nil || string(files["sources.txt"]) != "arran4/gocdm\n" {
		t.Fatalf("%v %q", err, files)
	}
}
func TestPaths(t *testing.T) {
	for _, p := range []string{"../README.md", "packages/../README.md", "packages/.github/a", "packages/foo/../../a"} {
		if permitted("nix", p) {
			t.Fatalf("accepted %s", p)
		}
	}
	if !permitted("nix", "packages/foo/default.nix") {
		t.Fatal("rejected valid path")
	}
}
func TestRender(t *testing.T) {
	b, err := render("{{ .Version }} {{ json .Name }}", TemplateData{Version: "1.2.3", Name: "app"})
	if err != nil || string(b) != "1.2.3 \"app\"" {
		t.Fatalf("%s %v", b, err)
	}
}

func TestDefaults(t *testing.T) {
	c, err := readConfig(map[string][]byte{"config.json": []byte(`{"targets":{"cask":{"type":"binary"}}}`)})
	if err != nil || c.Version != 1 || c.Targets["cask"].Type != "binary" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := readConfig(map[string][]byte{"config.json": []byte(`{"version":2}`)}); err == nil {
		t.Fatal("accepted unknown version")
	}
}
func TestBinaryCask(t *testing.T) {
	b, err := defaults.ReadFile("defaults/cask-binary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	_, err = render(string(b), TemplateData{Name: "pull-packager", Target: Target{ID: "pull-packager", Binary: "pull-packager"}, Assets: []Asset{platform(Asset{Name: "pull-packager_linux_amd64.tar.gz", URL: "https://example.invalid/a", SHA256: "abc"})}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBinaryScoop(t *testing.T) {
	b, err := defaults.ReadFile("defaults/scoop-binary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	result, err := render(string(b), TemplateData{Name: "pull-packager", Version: "0.0.1", Target: Target{Binary: "pull-packager"}, Assets: []Asset{platform(Asset{Name: "pull-packager_windows_amd64.zip", SHA256: "aaa"}), platform(Asset{Name: "pull-packager_windows_arm64.zip", SHA256: "bbb"})}})
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Architecture map[string]struct{ Hash string }
		Bin          string
	}
	if err = json.Unmarshal(result, &m); err != nil {
		t.Fatal(err)
	}
	if m.Architecture["64bit"].Hash != "aaa" || m.Architecture["arm64"].Hash != "bbb" || m.Bin != "pull-packager.exe" {
		t.Fatalf("%+v", m)
	}
}

func TestSelfPackageNames(t *testing.T) {
	for _, recipe := range recipes {
		if strings.ReplaceAll(recipe.Asset, "NAME", "pull-packager") == indexName {
			t.Fatal("package asset conflicts with reserved index")
		}
	}
}

func TestCompatibleBinaryTargets(t *testing.T) {
	assets := []Asset{{Name: "app_linux_amd64.tar.gz"}, {Name: "app_linux_arm64.tar.gz"}, {Name: "app_windows_amd64.zip"}, {Name: "app_windows_arm64.zip"}}
	for _, target := range []string{"arch", "nix", "scoop", "winget"} {
		if len(candidateAssets(assets, target, "binary")) != 2 {
			t.Fatalf("%s: wrong assets", target)
		}
	}
	if len(candidateAssets(assets, "flatpak", "binary")) != 0 {
		t.Fatal("invented Flatpak bundle")
	}
}

func TestTargetVariants(t *testing.T) {
	for _, tc := range []struct{ key, kind, wantTarget, wantKind string }{
		{"arch", "", "arch", "binary"},
		{"arch-binary", "", "arch", "binary"},
		{"ebuild-source", "", "ebuild", "source"},
		{"ebuild", "source", "ebuild", "source"},
	} {
		target, kind, err := targetVariant(tc.key, tc.kind)
		if err != nil || target != tc.wantTarget || kind != tc.wantKind {
			t.Fatalf("%+v: %q %q %v", tc, target, kind, err)
		}
	}
	if _, _, err := targetVariant("ebuild-source", "binary"); err == nil {
		t.Fatal("conflicting kind accepted")
	}
	if _, err := readConfig(map[string][]byte{"config.json": []byte(`{"targets":{"arch":{},"arch-binary":{}}}`)}); err == nil {
		t.Fatal("duplicate aliases accepted")
	}
}

func TestPlatformClassification(t *testing.T) {
	for _, tc := range []struct {
		filename string
		os       string
		arch     string
	}{
		{"app-x86_64-unknown-linux-musl.tar.gz", "linux", "intel"},
		{"app-aarch64-apple-darwin.tar.gz", "macos", "arm"},
		{"app-win64.zip", "windows", "intel"},
		{"app-linux-riscv64gc.tar.gz", "linux", ""},
	} {
		got := platform(Asset{Name: tc.filename})
		if got.OS != tc.os || got.Arch != tc.arch {
			t.Errorf("%s: %+v; want %s/%s", tc.filename, got, tc.os, tc.arch)
		}
	}
}

func TestVersionedReleaseInventory(t *testing.T) {
	assets := []Asset{
		{Name: "pull-packager_0.0.4_darwin_amd64.tar.gz"},
		{Name: "pull-packager_0.0.4_darwin_arm64.tar.gz"},
		{Name: "pull-packager_0.0.4_linux_amd64.tar.gz"},
		{Name: "pull-packager_0.0.4_linux_arm64.tar.gz"},
		{Name: "pull-packager_0.0.4_windows_amd64.zip"},
		{Name: "pull-packager_0.0.4_windows_arm64.zip"},
	}
	for target, want := range map[string]int{"cask": 4, "scoop": 2, "arch": 2, "nix": 2, "winget": 2} {
		if got := candidateAssets(assets, target, "binary"); len(got) != want {
			t.Errorf("%s: got %v, want %d assets", target, got, want)
		}
	}
}

func TestNativeDependencyMetadata(t *testing.T) {
	for _, tc := range []struct {
		target, template, name, want string
	}{
		{"cask", "cask-binary.tmpl", "gh", `depends_on formula: ["gh"]`},
		{"homebrew", "homebrew-binary.tmpl", "gh", `depends_on "gh"`},
		{"arch", "arch-binary.tmpl", "github-cli", "depends=('github-cli' )"},
		{"nix", "nix-binary.tmpl", "gh", "lib.makeBinPath [ gh ]"},
		{"scoop", "scoop-binary.tmpl", "gh", `"depends": ["gh"]`},
		{"winget", "winget-installer.tmpl", "GitHub.cli", `PackageIdentifier: "GitHub.cli"`},
		{"chocolatey", "chocolatey-binary/package.nuspec.tmpl", "gh", `<dependency id="gh" />`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			deps, err := nativeDependencies(tc.target, []string{tc.name, tc.name})
			if err != nil || len(deps) != 1 {
				t.Fatalf("dependencies: %v %v", deps, err)
			}
			body, err := defaults.ReadFile("defaults/" + tc.template)
			if err != nil {
				t.Fatal(err)
			}
			got, err := render(string(body), TemplateData{Name: "app", Target: Target{ID: "app", Binary: "app", Dependencies: deps}})
			if err != nil || !strings.Contains(string(got), tc.want) {
				t.Fatalf("missing %q: %s (%v)", tc.want, got, err)
			}
		})
	}
	for _, tc := range []struct{ target, name string }{
		{"nix", "gh; evil"}, {"nix", "lib"}, {"arch", "bad name"}, {"ebuild", "../app"}, {"flatpak", "gh"},
	} {
		if _, err := nativeDependencies(tc.target, []string{tc.name}); err == nil {
			t.Errorf("accepted %s dependency %q", tc.target, tc.name)
		}
	}
}
