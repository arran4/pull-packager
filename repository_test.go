// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestHydrateRepository(t *testing.T) {
	for target := range repositoryTemplates {
		t.Run(target, func(t *testing.T) {
			files, err := repositoryFiles(RepositoryTemplate{Target: target, Repository: "owner/homebrew-test", Version: "v0.0.5", Publication: "stage", Schedule: "0 19 * * *", Sources: []string{"owner/app"}})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"README.md", ".pull-packaging.txtar", ".github/workflows/pull.yml", ".github/workflows/verify.yml"} {
				if len(files[name]) == 0 || strings.Contains(string(files[name]), "[[%") {
					t.Errorf("missing or unrendered %s", name)
				}
			}
			if !strings.Contains(string(files[".pull-packaging.txtar"]), "owner/app") || !strings.Contains(string(files[".github/workflows/pull.yml"]), "@v0.0.5") {
				t.Fatal("missing supplied configuration")
			}
			if err := writeRepository(t.TempDir()+"/new", files); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFlatpakVerifyRequiresBundle(t *testing.T) {
	files, err := repositoryFiles(RepositoryTemplate{Target: "flatpak", Repository: "owner/flatpak-repo", Version: "v0.0.8", Publication: "stage", Schedule: "0 19 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(files[".github/workflows/verify.yml"])
	if !strings.Contains(workflow, `if [[ "$imported" -eq 0 ]]; then`) {
		t.Fatal("flatpak verify accepts an intake with no bundles")
	}
}

func TestRepositoryPublicationFallback(t *testing.T) {
	for _, mode := range []string{"create-release", "create-pr", "commit", "create-tag", "stage"} {
		files, err := repositoryFiles(RepositoryTemplate{Target: "chocolatey", Repository: "owner/packages", Version: "v0.0.8", Publication: mode, Schedule: "0 19 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		workflow := string(files[".github/workflows/pull.yml"])
		if mode == "stage" {
			if strings.Contains(workflow, "  publish:") {
				t.Fatal("stage has publication")
			}
		} else if !strings.Contains(workflow, "needs.verify.result == 'failure' && '"+mode+"' == 'create-release'") {
			t.Errorf("incorrect fallback for %s", mode)
		}
		if !strings.Contains(string(files["README.md"]), "choco install") {
			t.Fatal("missing user installation instructions")
		}
	}
}
