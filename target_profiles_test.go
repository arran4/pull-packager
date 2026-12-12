// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import "testing"

func TestNamedTargetProfiles(t *testing.T) {
	c, err := readConfig(map[string][]byte{
		"config.json":            []byte(`{"profiles":{"windows":{"id":"app","binary":"app","dependencies":["one"],"platform-assets":{"windows/x86_64":"*.zip"}}},"targets":{"scoop":{"extends":"windows","dependencies":[]},"winget":{"extends":"windows","id":"owner.app"}}}`),
		"profiles/portable.json": []byte(`{"binary":"portable","dependencies":["two"]}`),
		"winget-config.json":     []byte(`{"extends":"portable","dependencies":null}`),
		"chocolatey-config.json": []byte(`{"extends":"windows"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.autoTargets || len(c.Targets) != 3 || c.Targets["scoop"].Binary != "app" || c.Targets["scoop"].Dependencies == nil || len(c.Targets["scoop"].Dependencies) != 0 {
		t.Fatalf("incorrect scoop configuration: %+v", c)
	}
	w := c.Targets["winget"]
	if w.Binary != "portable" || w.ID != "owner.app" || w.Dependencies != nil || w.PlatformAssets != nil {
		t.Fatalf("incorrect profile replacement: %+v", w)
	}
	if c.Targets["chocolatey-binary"].ID != "app" {
		t.Fatalf("fragment did not inherit: %+v", c.Targets)
	}
}

func TestProfileDoesNotEnableTargets(t *testing.T) {
	c, err := readConfig(map[string][]byte{"config.json": []byte(`{"profiles":{"windows":{"binary":"app"}}}`)})
	if err != nil || !c.autoTargets || len(c.Targets) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestInvalidTargetProfiles(t *testing.T) {
	for _, raw := range []string{
		`{"targets":{"scoop":{"extends":"missing"}}}`,
		`{"targets":{"scoop":{"extends":null}}}`,
		`{"profiles":{"x":{"extends":"x"}}}`,
		`{"profiles":{"x":{"type":"source"}}}`,
		`{"profiles":{"x":{"unknown":true}}}`,
		`{"profiles":{"x":null}}`,
		`{"profiles":{"x":{}},"target-groups":[{"targets":["scoop"],"defaults":{}}]}`,
	} {
		if _, err := readConfig(map[string][]byte{"config.json": []byte(raw)}); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := readConfig(map[string][]byte{"config.json": []byte(`{"profiles":{"x":{}}}`), "profiles/x.json": []byte("{}")}); err == nil {
		t.Fatal("accepted duplicate profile")
	}
}
