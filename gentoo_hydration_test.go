// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"strings"
	"testing"
)

func TestGentooRepositoryHydration(t *testing.T) {
	for _, mode := range []string{"stage", "create-pr", "commit", "create-release", "create-tag"} {
		files, err := repositoryFiles(RepositoryTemplate{Target: "ebuild", Repository: "owner/my-overlay", Publication: mode, Schedule: "0 19 * * *", Version: "v0.1.10"})
		if mode != "stage" && mode != "create-pr" {
			if err == nil {
				t.Fatalf("accepted unsupported Gentoo mode %s", mode)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if string(files["profiles/repo_name"]) != "my-overlay\n" || !strings.Contains(string(files["metadata/layout.conf"]), "masters = gentoo") {
			t.Fatal("missing overlay identity")
		}
		verify := string(files[".github/workflows/verify.yml"])
		pull := string(files[".github/workflows/pull.yml"])
		for _, want := range []string{"arran4/g2-action@v1", "g2 lint changed", "persist-credentials: false", "pull_request:"} {
			if !strings.Contains(verify, want) {
				t.Errorf("missing verification setting %q", want)
			}
		}
		if strings.Contains(verify, "\n  push:") {
			t.Fatal("unexpected duplicate push verification")
		}
		for _, want := range []string{"target: ebuild", "publish-mode: stage", "gentoo-candidate", "needs.pull.outputs.base"} {
			if !strings.Contains(pull, want) {
				t.Errorf("missing pull setting %q", want)
			}
		}
		if mode == "create-pr" {
			for _, want := range []string{"publish-mode: create-pr", "verified-base:", "needs.verify.result == 'success'", "github.event_name != 'pull_request'"} {
				if !strings.Contains(pull, want) {
					t.Errorf("missing protected publication setting %q", want)
				}
			}
		} else if strings.Contains(pull, "\n  publish:") {
			t.Fatal("stage-only mode has a publisher")
		}
	}
}
