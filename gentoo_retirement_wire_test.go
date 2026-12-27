// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func TestGentooRetirementWire(t *testing.T) {
	const pkg, repo = "app-misc/foo", "owner/repo"
	const old, manual, current = "foo-1.0.ebuild", "foo-0.9.ebuild", "foo-2.0.ebuild"
	recipe := func(owned bool, sources string) []byte {
		header := ""
		if owned {
			header = gentooProvenanceLine(repo, pkg)
		}
		return []byte(header + "EAPI=8\nSLOT=\"0\"\nKEYWORDS=\"~amd64\"\nLICENSE=MIT\nSRC_URI=\"" + sources + "\"\n")
	}
	oldBody := recipe(true, "https://example.invalid/old.tar.gz https://example.invalid/shared.tar.gz")
	newBody := append([]byte(gentooRetentionPrefix+" v1 1 keep_latest\n"), recipe(true, "https://example.invalid/new.tar.gz")...)
	base := fstest.MapFS{pkg + "/" + old: {Data: oldBody, Mode: 0644}, pkg + "/" + manual: {Data: recipe(false, "https://example.invalid/shared.tar.gz"), Mode: 0644}, "metadata/md5-cache/app-misc/foo-1.0": {Data: []byte("old cache")}}
	scratch, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer scratch.Close()
	if err := copyGentooPackage(base, scratch, pkg); err != nil {
		t.Fatal(err)
	}
	if err := scratch.WriteFile(path.Join(pkg, current), newBody, 0644); err != nil {
		t.Fatal(err)
	}
	hashes := []string{g2.HashBlake2b, g2.HashSha512}
	fetcher := receiverFetcher(func(url string, hashes []string) (*g2.Checksums, error) {
		record, err := hashGentooLocalFile(strings.NewReader(url), "DIST", path.Base(url), hashes)
		if err != nil {
			return nil, err
		}
		result := &g2.Checksums{Size: record.Size, Hashes: map[string]string{}}
		for _, h := range record.Hashes {
			result.Hashes[h.Type] = h.Value
		}
		return result, nil
	})
	base[".pull-packaging.txtar"] = &fstest.MapFile{Data: []byte("-- sources.txt --\nhttps://github.com/owner/repo\n")}
	base["metadata/layout.conf"] = &fstest.MapFile{Data: []byte("thin-manifests = true\ncache-formats = md5-dict\nmanifest-hashes = BLAKE2B SHA512\nmanifest-required-hashes = BLAKE2B SHA512\n")}
	original, err := g2.ReconcileManifest(g2.ReconcileManifestOptions{FS: base, Dir: pkg, Hashes: hashes, Fix: true, Fetcher: fetcher})
	if err != nil {
		t.Fatal(err)
	}
	base[pkg+"/Manifest"] = &fstest.MapFile{Data: []byte(original.Manifest.String()), Mode: 0644}
	before, err := g2.ReconcileManifest(g2.ReconcileManifestOptions{FS: scratch.FS(), Dir: pkg, Hashes: hashes, Fix: true, Fetcher: fetcher})
	if err != nil {
		t.Fatal(err)
	}
	after, plan, err := reconcileGentooRetirementSnapshot(base, scratch, pkg, repo, current, before.Manifest, hashes, receiverFetcher(func(string, []string) (*g2.Checksums, error) {
		return nil, errors.New("retained checksums should not need downloading")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 1 || plan[0].Retired != old || plan[0].CacheSHA256 != digest([]byte("old cache")) {
		t.Fatalf("wrong plan: %+v", plan)
	}
	if _, err := scratch.Stat(path.Join(pkg, old)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("retired recipe still staged: %v", err)
	}
	if _, err := fs.ReadFile(base, path.Join(pkg, old)); err != nil {
		t.Fatalf("base was mutated: %v", err)
	}
	if after.GetEntry("old.tar.gz") != nil || after.GetEntry("shared.tar.gz") == nil || after.GetEntry("new.tar.gz") == nil {
		t.Fatalf("wrong reconciled manifest: %s", after.String())
	}
	if g2.ManifestEntriesConflict(before.Manifest.GetEntry("shared.tar.gz"), after.GetEntry("shared.tar.gz")) {
		t.Fatal("retained hash changed")
	}
	if _, err := scratch.Stat(path.Join(pkg, manual)); err != nil {
		t.Fatal(err)
	}
	// Transport verification reconstructs the trusted base, then checks the
	// actual candidate Manifest independently rather than trusting its digest.
	if err := scratch.WriteFile(path.Join(pkg, "Manifest"), []byte(after.String()), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := stageGentooMetadata(base, scratch, pkg, repo, gentooMetadataPolicy{}, nil); err != nil {
		t.Fatal(err)
	}
	fixture := newReceiverFixture(t, repo, "2.0", map[string][]byte{pkg: newBody})
	var idx Index
	if err := json.Unmarshal(fixture.assets[indexName], &idx); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	if given := os.Getenv("PULL_PACKAGER_RETIREMENT_BASE_SHA"); given != "" {
		sha = given
	}
	cache := fmt.Appendf(nil, "DEFINED_PHASES=-\n_md5_=%x\n", md5.Sum(newBody))
	wire := gentooRetirementPlan{Version: 1, Base: sha, Producer: repo, Package: pkg, Incoming: current, SourceTag: fixture.release.Tag, SourceFile: idx.Files[0], ManifestSHA256: digest([]byte(after.String())), IncomingCacheSHA256: digest(cache), Retirements: plan}
	candidate := fstest.MapFS{"metadata/md5-cache/app-misc/foo-2.0": {Data: cache}}
	if err := fs.WalkDir(scratch.FS(), pkg, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, e := scratch.ReadFile(name)
		candidate[name] = &fstest.MapFile{Data: b}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	sidecar := gentooRetirementDirectory + "/" + pkg + ".json"
	setPlan := func(p gentooRetirementPlan) {
		b, e := json.Marshal(p)
		if e != nil {
			t.Fatal(e)
		}
		candidate[sidecar] = &fstest.MapFile{Data: b}
	}
	setPlan(wire)
	want := []string{pkg + "/" + old, "metadata/md5-cache/app-misc/foo-1.0"}
	for _, verify := range []bool{true, false} {
		got, err := verifyGentooRetirementWire(context.Background(), fixture, base, candidate, ".pull-packaging.txtar", sha, fetcher, verify)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("verify=%v: %v %v", verify, got, err)
		}
	}
	if dir := os.Getenv("PULL_PACKAGER_RETIREMENT_FIXTURE_DIR"); dir != "" {
		for name, tree := range map[string]fstest.MapFS{"overlay": base, "candidate": candidate} {
			for filename, entry := range tree {
				dest := filepath.Join(dir, name, filename)
				if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dest, entry.Data, 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
		got, err := verifyGentooRetirementWire(context.Background(), fixture, os.DirFS(filepath.Join(dir, "overlay")), os.DirFS(filepath.Join(dir, "candidate")), ".pull-packaging.txtar", sha, fetcher, true)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("disk fixture: %v %v", got, err)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*gentooRetirementPlan)
	}{
		{"base", func(p *gentooRetirementPlan) { p.Base = strings.Repeat("b", 40) }},
		{"tag", func(p *gentooRetirementPlan) { p.SourceTag = "v3.0" }},
		{"digest", func(p *gentooRetirementPlan) { p.SourceFile.SHA256 = strings.Repeat("b", 64) }},
		{"producer", func(p *gentooRetirementPlan) { p.Producer = "wrong/repo" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wire
			tc.mutate(&p)
			setPlan(p)
			if _, err := verifyGentooRetirementWire(context.Background(), fixture, base, candidate, ".pull-packaging.txtar", sha, fetcher, true); err == nil {
				t.Fatal("accepted forged sidecar")
			}
			setPlan(wire)
		})
	}
	fixture.assets[current] = []byte("forged")
	if _, err := verifyGentooRetirementWire(context.Background(), fixture, base, candidate, ".pull-packaging.txtar", sha, fetcher, true); err == nil {
		t.Fatal("accepted forged source asset")
	}
}
