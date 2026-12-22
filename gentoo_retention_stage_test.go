// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func TestGentooRetirementSnapshotReconcilesSharedDistfiles(t *testing.T) {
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
	// A replay against the reconciled package should not retire another version.
	replay, err := planGentooRetirementsFromSnapshot(scratch.FS(), scratch.FS(), pkg, repo, current)
	if err != nil || len(replay) != 0 {
		t.Fatalf("replay: %+v %v", replay, err)
	}
}

func TestGentooRetirementSnapshotRejectsUnknownRetainedSources(t *testing.T) {
	const pkg, repo = "app-misc/foo", "owner/repo"
	const old, manual, current = "foo-1.0.ebuild", "foo-0.9.ebuild", "foo-2.0.ebuild"
	owned := gentooProvenanceLine(repo, pkg) + "EAPI=8\nSLOT=0\nKEYWORDS=\"~amd64\"\nLICENSE=MIT\n"
	base := fstest.MapFS{pkg + "/" + old: {Data: []byte(owned + "SRC_URI=\"https://example.invalid/old.tar.gz\"\n"), Mode: 0644}, pkg + "/" + manual: {Data: []byte("EAPI=8\nSRC_URI=\"${UNKNOWN}\"\n"), Mode: 0644}}
	scratch, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer scratch.Close()
	if err := copyGentooPackage(base, scratch, pkg); err != nil {
		t.Fatal(err)
	}
	if err := scratch.WriteFile(path.Join(pkg, current), []byte(gentooRetentionPrefix+" v1 1 keep_latest\n"+owned+"SRC_URI=\"https://example.invalid/new.tar.gz\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, plan, err := reconcileGentooRetirementSnapshot(base, scratch, pkg, repo, current, &g2.Manifest{}, []string{g2.HashBlake2b, g2.HashSha512}, nil)
	if err == nil || plan != nil || !strings.Contains(err.Error(), "source resolution is incomplete or uncertain") {
		t.Fatalf("expected fail-closed: %v %+v", err, plan)
	}
	if _, err := fs.ReadFile(base, path.Join(pkg, old)); err != nil {
		t.Fatalf("base mutated on rejection: %v", err)
	}
}
