// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestNixBrokenMetadata(t *testing.T) {
	body, err := defaults.ReadFile("defaults/nix-binary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	d := TemplateData{
		Name: "demo", Version: "1.0.0", Target: Target{ID: "demo", Binary: "demo"},
		Assets: []Asset{{OS: "linux", Arch: "intel"}, {OS: "linux", Arch: "arm"}},
	}
	for _, tc := range []struct {
		name      string
		all       bool
		platforms []string
		want      string
		fail      bool
	}{
		{name: "default"},
		{name: "all", all: true, want: "broken = true;"},
		{name: "arm only", platforms: []string{"aarch64-linux"}, want: `broken = builtins.elem stdenvNoCC.hostPlatform.system [ "aarch64-linux" ];`},
		{name: "unknown", platforms: []string{"riscv64-linux"}, fail: true},
		{name: "duplicate", platforms: []string{"x86_64-linux", "x86_64-linux"}, fail: true},
		{name: "contradictory", all: true, platforms: []string{"aarch64-linux"}, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.Target.NixBroken = tc.all
			d.Target.NixBrokenPlatforms = tc.platforms
			got, err := render(string(body), d)
			if tc.fail {
				if err == nil {
					t.Fatal("expected invalid broken metadata to fail")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if strings.Contains(string(got), "broken =") {
					t.Fatal("unexpected default broken metadata")
				}
			} else if !strings.Contains(string(got), tc.want) {
				t.Errorf("missing %q in %s", tc.want, got)
			}
		})
	}
}
