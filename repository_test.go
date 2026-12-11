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
