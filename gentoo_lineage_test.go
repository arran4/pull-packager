// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

const lineageCommit = "1111111111111111111111111111111111111111"
const lineageWorkflowCommit = "2222222222222222222222222222222222222222"

func TestGentooGeneratorIdentity(t *testing.T) {
	info := &debug.BuildInfo{
		Main: debug.Module{Path: pullPackagerModule, Version: "(devel)"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: lineageCommit},
			{Key: "vcs.modified", Value: "true"},
		},
		Deps: []*debug.Module{{Path: gentooRendererModule, Version: "v0.0.3"}},
	}
	got := generatorIdentity(info, "dev", "none")
	if got.Version != "" || got.Commit != lineageCommit || !got.Modified || got.RendererVersion != "v0.0.3" {
		t.Fatalf("source build: %+v", got)
	}
	got = generatorIdentity(info, "0.1.18", lineageCommit)
	if got.Version != "0.1.18" || got.Commit != lineageCommit {
		t.Fatalf("released build: %+v", got)
	}
	info.Main = debug.Module{Path: pullPackagerModule, Version: "v0.1.18"}
	info.Settings = nil
	info.Deps[0].Replace = &debug.Module{Path: "/private/checkout"}
	got = generatorIdentity(info, "", "")
	if got.Version != "v0.1.18" || got.Commit != "" || got.RendererVersion != "" {
		t.Fatalf("module build: %+v", got)
	}
	other := &debug.BuildInfo{
		Main:     debug.Module{Path: "example/caller", Version: "v1.2.3"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: lineageCommit}},
		Deps:     []*debug.Module{{Path: pullPackagerModule, Version: "v0.1.19"}},
	}
	got = generatorIdentity(other, "", "")
	if got.Version != "v0.1.19" || got.Commit != "" {
		t.Fatalf("caller revision must not be attributed to Pull Packager: %+v", got)
	}
	header := gentooLineageHeader("owner/app", "v1.2.3", "", gentooRendererModule,
		generatorIdentity(nil, "0.1.18\nSECRET", "not-a-commit"), "")
	if !strings.Contains(header, "#   Generator version/commit: unavailable") ||
		strings.Contains(header, "SECRET") || strings.Contains(header, "not-a-commit") {
		t.Fatalf("invalid build metadata leaked:\n%s", header)
	}
}

func TestGentooProducerWorkflow(t *testing.T) {
	for _, tc := range []struct{ name, actions, repo, ref, sha, want string }{
		{"valid", "true", "owner/app", "owner/app/.github/workflows/release.yaml@refs/heads/main", lineageWorkflowCommit, "owner/app/.github/workflows/release.yaml@" + lineageWorkflowCommit},
		{"not Actions", "", "owner/app", "owner/app/.github/workflows/release.yaml@main", lineageWorkflowCommit, ""},
		{"not producer", "true", "other/app", "owner/app/.github/workflows/release.yaml@main", lineageWorkflowCommit, ""},
		{"missing sha", "true", "owner/app", "owner/app/.github/workflows/release.yaml@main", "", ""},
		{"malicious", "true", "owner/app", "owner/app/.github/workflows/release.yaml@main\nexport TOKEN=bad", lineageWorkflowCommit, ""},
		{"no path injection", "true", "owner/app", "owner/app/.github/workflows/../release.yaml@main", lineageWorkflowCommit, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"GITHUB_ACTIONS": tc.actions, "GITHUB_REPOSITORY": tc.repo, "GITHUB_WORKFLOW_REF": tc.ref, "GITHUB_WORKFLOW_SHA": tc.sha}
			if got := gentooProducerWorkflow("owner/app", func(key string) string { return env[key] }); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestGentooLineageReleaseToReceiver(t *testing.T) {
	const repo, pkg = "owner/app", "app-misc/app-bin"
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_REPOSITORY", repo)
	t.Setenv("GITHUB_WORKFLOW_REF", repo+"/.github/workflows/release.yml@refs/heads/main")
	t.Setenv("GITHUB_WORKFLOW_SHA", lineageWorkflowCommit)
	t.Setenv("GITHUB_SHA", "3333333333333333333333333333333333333333")
	t.Setenv("GITHUB_RUN_ID", "123456789")
	t.Setenv("GH_TOKEN", "must-not-appear-token")
	ctx := context.Background()
	rel := ReleaseInfo{Tag: "v1.2.3", TargetCommitish: lineageCommit, Assets: []Asset{{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/app.tar.gz"}}}
	supplier := fixtureGentooSupplier(t, rel, "app", "")
	config := fstest.MapFS{"config": {Data: []byte("-- config.json --\n{\"name\":\"app\",\"license\":\"MIT\",\"targets\":{\"ebuild-binary\":{\"category\":\"app-misc\"}}}\n")}}
	var body, index []byte
	for i := 0; i < 2; i++ {
		out := filepath.Join(t.TempDir(), "candidate")
		if err := release(ctx, supplier, config, repo, "config", rel.Tag, out, false, ""); err != nil {
			t.Fatal(err)
		}
		candidate, err := os.ReadFile(filepath.Join(out, "app-bin-1.2.3.ebuild"))
		if err != nil {
			t.Fatal(err)
		}
		idx, err := os.ReadFile(filepath.Join(out, indexName))
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 && (string(body) != string(candidate) || string(index) != string(idx)) {
			t.Fatal("nondeterministic render")
		}
		body, index = candidate, idx
	}
	for _, want := range []string{gentooProvenanceLine(repo, pkg), gentooLineagePrefix,
		"#   Generator: https://github.com/arran4/pull-packager",
		"#   Renderer: https://github.com/arran4/gentoo-overlay-publisher",
		"#   Producer release: owner/app@v1.2.3", "#   Producer workflow: owner/app/.github/workflows/release.yml@" + lineageWorkflowCommit} {
		if !strings.Contains(string(body), want) {
			t.Errorf("missing %q:\n%s", want, body)
		}
	}
	for _, bad := range []string{"must-not-appear-token", "123456789", "3333333333333333333333333333333333333333", lineageCommit, "#   Producer config/source commit:"} {
		if strings.Contains(string(body), bad) {
			t.Fatalf("unverified or sensitive value %q in ebuild", bad)
		}
	}
	var idx Index
	if err := json.Unmarshal(index, &idx); err != nil || len(idx.Files) != 1 || idx.Files[0].SHA256 != digest(body) || path.Dir(idx.Files[0].Path) != pkg {
		t.Fatalf("unexpected index %s: %v", index, err)
	}
	// Receiver validates the producer's indexed bytes, then stages the
	// identical recipe into a thick-manifest overlay.
	receiver := newReceiverFixture(t, repo, "1.2.3", map[string][]byte{pkg: body})
	base := fstest.MapFS{"metadata/layout.conf": {Data: []byte("thin-manifests = false\n")}}
	dst := filepath.Join(t.TempDir(), "overlay")
	if err := pullGentoo(ctx, receiver, base, []string{repo}, dst, testGentooLineageFetcher(), nil, gentooMetadataPolicy{}); err != nil {
		t.Fatal(err)
	}
	got := mustReadReceiverFile(t, os.DirFS(dst), pkg+"/app-bin-1.2.3.ebuild")
	if got != string(body) {
		t.Fatal("receiver rewrote release-indexed bytes")
	}
}

func testGentooLineageFetcher() receiverFetcher {
	return receiverFetcher(func(url string, hashes []string) (*g2.Checksums, error) {
		r, err := hashGentooLocalFile(strings.NewReader(url), "DIST", path.Base(url), hashes)
		if err != nil {
			return nil, err
		}
		result := &g2.Checksums{Size: r.Size, Hashes: map[string]string{}}
		for _, h := range r.Hashes {
			result.Hashes[h.Type] = h.Value
		}
		return result, nil
	})
}

func TestGentooLineageDraftSource(t *testing.T) {
	rel := ReleaseInfo{Tag: "v1.2.3", Draft: true, TargetCommitish: lineageCommit}
	const custom = "EAPI=8\nDESCRIPTION='Example'\nHOMEPAGE='https://example.invalid'\nSRC_URI=\"{{.Target.SourceURL}} -> ${P}.tar.gz\"\nLICENSE='MIT'\nSLOT=0\nKEYWORDS='~amd64'\n"
	cfg := []byte("-- config.json --\n{\"name\":\"app\",\"license\":\"MIT\",\"targets\":{\"ebuild-source\":{\"category\":\"app-misc\"}}}\n-- ebuild-source/ebuild.tmpl --\n# SPDX-License-Identifier: MIT\n" + custom)
	s := &draftSourceFixture{gentooArchiveFixture: fixtureGentooSupplier(t, rel, "app", ""), commit: lineageCommit, config: cfg}
	out := filepath.Join(t.TempDir(), "draft")
	if err := release(context.Background(), s, nil, "owner/app", "config.txtar", rel.Tag, out, false, "", "feature/build"); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(out, "app-1.2.3.ebuild"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(body), "# SPDX-License-Identifier: MIT\n"+gentooProvenanceLine("owner/app", "app-misc/app")) || !strings.Contains(string(body), "#   Producer config/source commit: "+lineageCommit) || !strings.Contains(string(body), "#   Renderer: ebuild-source/ebuild.tmpl") {
		t.Fatalf("unexpected draft provenance: %s", body)
	}
}
