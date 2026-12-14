// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestNixRepositoryHydration(t *testing.T) {
	files, err := repositoryFiles(RepositoryTemplate{Target: "nix", Repository: "owner/nix-packages", Publication: "create-pr", Schedule: "0 19 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["LICENSE"]), "MIT License") {
		t.Fatal("missing MIT licence for hydrated Nix repository")
	}
	root := string(files["default.nix"])
	for _, want := range []string{"pkgs ? import <nixpkgs>", "builtins.readDir ./packages", "pkgs.callPackage"} {
		if !strings.Contains(root, want) {
			t.Errorf("root missing %q", want)
		}
	}
	verify := string(files[".github/workflows/verify.yml"])
	for _, want := range []string{
		"restrict-eval true", "allow-import-from-derivation true",
		"git ls-remote", "needs.resolve.outputs.revision", "nix flake archive",
		"x86_64-linux", "aarch64-linux", "ubuntu-24.04-arm",
		"nixfmt --check", "statix check", "deadnix --fail",
		"nix-build", "NIX_CHANGED", "meta.broken", "availableOn",
		"if [[ \"$CANDIDATE\" == true ]]; then exit 1; fi",
	} {
		if !strings.Contains(verify, want) {
			t.Errorf("verifier missing %q", want)
		}
	}
	for _, name := range []string{".github/workflows/verify.yml", ".github/workflows/pull.yml"} {
		if strings.Contains(string(files[name]), "\n  push:") {
			t.Errorf("unexpected duplicate push verification in %s", name)
		}
	}
	if strings.Contains(verify, "packages/pull-packager/") || strings.Contains(verify, "[[%") {
		t.Fatal("package-specific or unrendered verification")
	}
}
