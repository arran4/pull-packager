// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"reflect"
	"testing"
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
