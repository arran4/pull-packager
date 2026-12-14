// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestTargetConfigurationOverlay(t *testing.T) {
	c, err := readConfig(map[string][]byte{
		"config.json":        []byte(`{"name":"app","targets":{"ebuild-binary":{"category":"app-misc","license":"MIT","dobin":["app"],"dodoc":["README"],"doman":[]}}}`),
		"ebuild-config.json": []byte(`{"dobin":[],"dodoc":null,"license":"BSD","runtime-dependencies":"dev-util/github-cli"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	g := c.Targets["ebuild-binary"]
	if c.autoTargets || c.Name != "app" || g.Category != "app-misc" || g.License != "BSD" ||
		g.Dobin == nil || len(g.Dobin) != 0 || g.Dodoc != nil || g.Doman == nil ||
		g.RuntimeDependencies != "dev-util/github-cli" {
		t.Fatalf("%+v %+v", c, g)
	}
	key, err := matchingTargetKey(c.Targets, "ebuild")
	if err != nil || key != "ebuild-binary" {
		t.Fatalf("%q %v", key, err)
	}
}

func TestTargetConfigurationOptIn(t *testing.T) {
	c, err := readConfig(map[string][]byte{
		"arch-config.json":   []byte(`{"dependencies":["git"]}`),
		"ebuild-config.json": []byte(`{"category":"app-misc"}`),
	})
	if err != nil || !c.autoTargets || !reflect.DeepEqual(c.Targets["arch-binary"].Dependencies, []string{"git"}) || c.Targets["ebuild-binary"].Category != "app-misc" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestTargetConfigurationOverlayErrors(t *testing.T) {
	for _, files := range []map[string][]byte{
		{"bad-config.json": []byte("{}")},
		{"arch-config.json": []byte(`{"not-a-field":true}`)},
		{"arch-config.json": []byte("{}"), "arch-binary-config.json": []byte("{}")},
		{"arch-config.json": []byte("null")},
		{"ebuild-source-config.json": []byte(`{"type":"binary"}`)},
	} {
		if _, err := readConfig(files); err == nil {
			t.Fatalf("accepted %v", files)
		}
	}
}

//go:embed testdata/target-overlays/cli.txtar
var cliTargetConfig []byte

func TestTargetOverlayReleaseDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, selection string
		platforms       []string
		want            []string
	}{
		{"ordinary-cli", "", []string{"linux_amd64.tar.gz", "darwin_arm64.tar.gz", "windows_amd64.zip"}, []string{"arch", "cask", "chocolatey", "ebuild", "nix", "scoop", "winget"}},
		{"linux-only", "", []string{"linux_amd64.tar.gz"}, []string{"arch", "cask", "ebuild", "nix"}},
		{"explicit-cli-selection", "ebuild", []string{"linux_amd64.tar.gz"}, []string{"ebuild"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := ReleaseInfo{Tag: "v1.2.3"}
			for _, platform := range tc.platforms {
				name := "app_1.2.3_" + platform
				rel.Assets = append(rel.Assets, Asset{Name: name, URL: "https://example.invalid/" + name})
			}
			supplier := archLicenseSupplier{fixtureGentooSupplier(t, rel, "app", "")}
			fsys := fstest.MapFS{"config.txtar": {Data: cliTargetConfig}}
			out := filepath.Join(t.TempDir(), "candidate")
			if err := release(context.Background(), supplier, fsys, "owner/app", "config.txtar", rel.Tag, out, false, tc.selection); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(out, indexName))
			if err != nil {
				t.Fatal(err)
			}
			var idx Index
			if err := json.Unmarshal(raw, &idx); err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, file := range idx.Files {
				got[file.Target] = true
			}
			want := map[string]bool{}
			for _, target := range tc.want {
				want[target] = true
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("targets = %v, want %v", got, want)
			}
		})
	}
}
