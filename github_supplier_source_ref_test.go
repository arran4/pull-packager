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

func TestGitHubRegularGoReleaserSourceFile(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	const root = "2222222222222222222222222222222222222222"
	const directory = "3333333333333333333333333333333333333333"
	const blob = "4444444444444444444444444444444444444444"
	for _, tc := range []struct {
		name, mode, kind string
		want             bool
	}{
		{"ordinary file", "100644", "blob", true},
		{"executable ordinary file", "100755", "blob", true},
		{"symlink", "120000", "blob", false},
		{"submodule", "160000", "commit", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			responses := map[string]any{
				"git/commits/" + commit:  map[string]any{"sha": commit, "tree": map[string]string{"sha": root}},
				"git/trees/" + root:      map[string]any{"sha": root, "tree": []map[string]string{{"path": "packaging", "mode": "040000", "type": "tree", "sha": directory}}},
				"git/trees/" + directory: map[string]any{"sha": directory, "tree": []map[string]string{{"path": "release.yml", "mode": tc.mode, "type": tc.kind, "sha": blob}}},
				"git/blobs/" + blob:      map[string]any{"sha": blob, "encoding": "base64", "content": "YWJj", "size": 3},
			}
			api := func(_ context.Context, endpoint string, raw bool) ([]byte, error) {
				calls = append(calls, endpoint)
				if raw {
					t.Fatal("unexpected raw request")
				}
				prefix := "repos/owner/repo/"
				if len(endpoint) < len(prefix) || endpoint[:len(prefix)] != prefix {
					t.Fatal(endpoint)
				}
				value, ok := responses[endpoint[len(prefix):]]
				if !ok {
					t.Fatal("unexpected request", endpoint)
				}
				return json.Marshal(value)
			}
			data, err := readGitHubRegularSourceFile(context.Background(), api, "owner/repo", commit, "packaging/release.yml")
			if tc.want {
				if err != nil || string(data) != "abc" || len(calls) != 4 {
					t.Fatal(string(data), err, calls)
				}
			} else if err == nil || len(calls) != 3 {
				t.Fatal("non-regular file exposed", err, calls)
			}
		})
	}
	failAPI := func(context.Context, string, bool) ([]byte, error) {
		t.Fatal("invalid path contacted API")
		return nil, nil
	}
	for _, p := range []string{"../release.yml", "packaging/../release.yml", "https://example.invalid/x.yml", "/x.yml"} {
		if _, err := readGitHubRegularSourceFile(context.Background(), failAPI, "owner/repo", commit, p); err == nil {
			t.Fatal("invalid path allowed", p)
		}
	}
}
