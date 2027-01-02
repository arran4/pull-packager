// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"io/fs"
	"testing"
)

func TestGitHubSourceReference(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	const tag = "2222222222222222222222222222222222222222"
	prefix := "repos/owner/repo/"
	for _, tc := range []struct {
		name, input, want string
		responses         map[string]any
	}{
		{"branch", "feature/example", commit, map[string]any{"commits/feature%2Fexample": map[string]string{"sha": commit}}},
		{"tag", "build-test", commit, map[string]any{"commits/build-test": map[string]string{"sha": commit}}},
		{"SHA", commit, commit, map[string]any{"commits/" + commit: map[string]string{"sha": commit}}},
		{"qualified branch", "refs/heads/feature/example", commit, map[string]any{"git/ref/heads/feature%2Fexample": map[string]any{"object": map[string]string{"type": "commit", "sha": commit}}}},
		{"qualified annotated tag", "refs/tags/build-test", commit, map[string]any{
			"git/ref/tags/build-test": map[string]any{"object": map[string]string{"type": "tag", "sha": tag}},
			"git/tags/" + tag:         map[string]any{"object": map[string]string{"type": "commit", "sha": commit}},
		}},
		{"unknown ref", "missing", "", map[string]any{"commits/missing": fs.ErrNotExist}},
		{"mismatched SHA", commit, "", map[string]any{"commits/" + commit: map[string]string{"sha": tag}}},
		{"unsupported namespace", "refs/pull/1/head", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := map[string]bool{}
			api := func(_ context.Context, endpoint string, raw bool) ([]byte, error) {
				if raw || seen[endpoint] {
					t.Fatalf("unexpected repeat or raw request %q", endpoint)
				}
				seen[endpoint] = true
				for path, response := range tc.responses {
					if endpoint == prefix+path {
						if err, ok := response.(error); ok {
							return nil, err
						}
						return json.Marshal(response)
					}
				}
				t.Fatalf("unexpected request %q", endpoint)
				return nil, fs.ErrNotExist
			}
			got, err := resolveSourceReference(context.Background(), api, "owner/repo", tc.input)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q %v, want %q", got, err, tc.want)
			}
			if len(seen) != len(tc.responses) {
				t.Fatalf("unexpected request inventory %v", seen)
			}
		})
	}
}

func TestGitHubContentsEndpointDebianMaintainer(t *testing.T) {
	for file, want := range map[string]string{
		"debian/control":   "repos/owner/app/contents/debian/control?ref=refs%2Ftags%2Fv1.2.3",
		".goreleaser.yaml": "repos/owner/app/contents/.goreleaser.yaml?ref=refs%2Ftags%2Fv1.2.3",
	} {
		got, err := githubContentsEndpoint("owner/app", "refs/tags/v1.2.3", file)
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	for _, file := range []string{"debian/../control", "debian//control", "debian/control/extra", "unrelated/path", "/debian/control", "debian\\control", "."} {
		if _, err := githubContentsEndpoint("owner/app", "v1.2.3", file); err == nil {
			t.Fatalf("unexpectedly allowed source path %q", file)
		}
	}
}
