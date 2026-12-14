// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestNixGeneratedMetadata(t *testing.T) {
	body, err := defaults.ReadFile("defaults/nix-binary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	d := TemplateData{
		Name: "demo", Description: `A "quoted" ${unsafe} description`, Homepage: "https://example.org", License: "MIT", Version: "1.0.0",
		Target: Target{ID: "demo", Binary: "demo"},
		Assets: []Asset{{OS: "linux", Arch: "intel", URL: "https://example.org/demo.tar.gz", SHA256: "test"}},
	}
	got, err := render(string(body), d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`description = "A \"quoted\" \${unsafe} description";`,
		`homepage = "https://example.org";`,
		`license = lib.getLicenseFromSpdxIdOr "MIT"`,
		"platforms = builtins.attrNames assets;",
		"sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];",
		`mainProgram = "demo";`,
		"else null;",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(string(got), "aarch64-linux =") {
		t.Error("invented an unsupported ARM asset")
	}
	d.Target.Binaries = []string{"demo", "helper"}
	got, err = render(string(body), d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "mainProgram =") {
		t.Error("unexpected mainProgram for a multi-binary package")
	}
	if _, err := nixQuote("bad\x00value"); err == nil {
		t.Error("accepted an unsupported control character")
	}
}
