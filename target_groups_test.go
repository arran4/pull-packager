// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"reflect"
	"testing"
)

func TestTargetGroupDefaults(t *testing.T) {
	c, err := readConfig(map[string][]byte{
		"config.json": []byte(`{
			"name":"mlocate_explorer",
			"license":"BSD-3-Clause",
			"target-groups":[{
				"targets":["scoop","winget-binary","chocolatey"],
				"defaults":{"name":"mlocate Explorer","description":"Browse mlocate databases","binary":"mlocate_explorer","platform-assets":{"windows/x86_64":"mlocate_explorer-windows.zip"},"dependencies":["example"]}
			}],
			"targets":{"scoop":{"id":"mlocate-explorer","dependencies":[]},"winget":{"id":"arran4.mlocate-explorer","dependencies":null},"chocolatey":{"id":"mlocate-explorer"},"flatpak":{"id":"com.example.app"}}
		}`),
		"winget-config.json": []byte(`{"platform-assets":{"windows/x86_64":"*-windows-setup.exe"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.autoTargets || len(c.Targets) != 4 {
		t.Fatalf("unexpected selection: %+v", c)
	}
	for _, key := range []string{"scoop", "winget", "chocolatey"} {
		g := c.Targets[key]
		if g.Name != "mlocate Explorer" || g.Binary != "mlocate_explorer" || g.Description != "Browse mlocate databases" {
			t.Fatalf("%s: %+v", key, g)
		}
	}
	if c.Targets["scoop"].Dependencies == nil || len(c.Targets["scoop"].Dependencies) != 0 || c.Targets["winget"].Dependencies != nil ||
		!reflect.DeepEqual(c.Targets["chocolatey"].Dependencies, []string{"example"}) {
		t.Fatal("group dependency override semantics changed")
	}
	if c.Targets["winget"].PlatformAssets["windows/x86_64"] != "*-windows-setup.exe" || c.Targets["scoop"].PlatformAssets["windows/x86_64"] != "mlocate_explorer-windows.zip" ||
		c.Targets["flatpak"].Binary != "" || c.Targets["winget"].ID != "arran4.mlocate-explorer" {
		t.Fatalf("incorrect target isolation: %+v", c.Targets)
	}
}

func TestTargetGroupOptIn(t *testing.T) {
	c, err := readConfig(map[string][]byte{"config.json": []byte(`{"target-groups":[{"targets":["scoop"],"defaults":{"binary":"app"}}]}`)})
	if err != nil || c.autoTargets || len(c.Targets) != 1 || c.Targets["scoop-binary"].Binary != "app" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestTargetGroupErrors(t *testing.T) {
	for _, raw := range []string{
		`{"target-groups":[{"targets":["scoop","scoop-binary"],"defaults":{}}]}`,
		`{"target-groups":[{"targets":["scoop"],"defaults":{}},{"targets":["scoop-binary"],"defaults":{}}]}`,
		`{"target-groups":[{"targets":["unknown"],"defaults":{}}]}`,
		`{"target-groups":[{"targets":["scoop"],"defaults":{"unknown":1}}]}`,
		`{"target-groups":[{"targets":["scoop"],"defaults":{"type":"source"}}]}`,
		`{"target-groups":[{"targets":["scoop"],"defaults":null}]}`,
		`{"target-groups":[{"targets":[],"defaults":{}}]}`,
	} {
		if _, err := readConfig(map[string][]byte{"config.json": []byte(raw)}); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
