// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestNixSourceProvenance(t *testing.T) {
	for _, tc := range []struct {
		name  string
		types []string
		want  string
		fail  bool
	}{
		{name: "default", want: "[ lib.sourceTypes.binaryNativeCode ]"},
		{name: "mixed", types: []string{"fromSource", "binaryNativeCode"}, want: "[ lib.sourceTypes.fromSource lib.sourceTypes.binaryNativeCode ]"},
		{name: "bytecode", types: []string{"binaryBytecode"}, want: "[ lib.sourceTypes.binaryBytecode ]"},
		{name: "empty", types: []string{}, fail: true},
		{name: "unknown", types: []string{"invalid"}, fail: true},
		{name: "duplicate", types: []string{"fromSource", "fromSource"}, fail: true},
		{name: "injection", types: []string{"fromSource ]; abort"}, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := nixSourceProvenance(Target{NixSourceProvenance: tc.types}, "binaryNativeCode")
			if tc.fail {
				if err == nil {
					t.Fatal("expected validation failure")
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestNixProvenanceTemplateOverride(t *testing.T) {
	d := TemplateData{
		Name: "demo", Version: "1.0", License: "MIT",
		Target: Target{ID: "demo", Binary: "demo", NixSourceProvenance: []string{"binaryBytecode"}},
		Assets: []Asset{{OS: "linux", Arch: "intel"}},
		Asset:  Asset{OS: "linux", Arch: "intel"},
	}
	for _, name := range []string{"defaults/nix.tmpl", "defaults/nix-binary.tmpl"} {
		body, err := defaults.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := render(string(body), d)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), "sourceProvenance = [ lib.sourceTypes.binaryBytecode ];") {
			t.Errorf("%s did not use the configured provenance", name)
		}
	}
}
