// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"crypto/md5"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

type receiverPortageContext func(repo, category, pkg, pvr string, keys []string) (map[string]string, error)

func (f receiverPortageContext) QueryMetadata(repo, category, pkg, pvr string, keys []string) (map[string]string, error) {
	return f(repo, category, pkg, pvr, keys)
}

func TestGentooReceiverCacheRoundTrip(t *testing.T) {
	const pkg, producer = "app-misc/cache-smoke", "owner/cache-smoke"
	const name, cache = "cache-smoke-1.0.ebuild", "metadata/md5-cache/app-misc/cache-smoke-1.0"
	base := fstest.MapFS{
		"metadata/layout.conf":                  {Data: []byte("repo-name = receiver-smoke\ncache-formats = md5-dict\nthin-manifests = true\n")},
		"profiles/repo_name":                    {Data: []byte("receiver-smoke\n")},
		"metadata/md5-cache/app-misc/other-1.0": {Data: []byte("unrelated\n")},
	}
	recipe := []byte("EAPI=8\nDESCRIPTION='Cache smoke'\nLICENSE=MIT\nSLOT=0\nIUSE='getty systemd'\nKEYWORDS='~amd64'\nSRC_URI='https://example.invalid/cache-smoke-1.0.tar.gz'\nsrc_install() { :; }\n")
	fetcher := receiverFetcher(func(url string, hashes []string) (*g2.Checksums, error) {
		record, err := hashGentooLocalFile(strings.NewReader(url), "DIST", "cache-smoke-1.0.tar.gz", hashes)
		if err != nil {
			return nil, err
		}
		cs := &g2.Checksums{Size: record.Size, Hashes: map[string]string{}}
		for _, h := range record.Hashes {
			cs.Hashes[h.Type] = h.Value
		}
		return cs, nil
	})
	var versions []string
	portage := receiverPortageContext(func(repo, category, pn, pvr string, keys []string) (map[string]string, error) {
		if repo != "receiver-smoke" || category+"/"+pn != pkg {
			t.Fatalf("query identity %s %s/%s", repo, category, pn)
		}
		versions = append(versions, pvr)
		values := map[string]string{}
		for _, key := range keys {
			values[key] = ""
		}
		for k, v := range map[string]string{
			"EAPI": "8", "DESCRIPTION": "Cache smoke", "LICENSE": "MIT", "SLOT": "0",
			"IUSE": "getty systemd", "KEYWORDS": "~amd64", "SRC_URI": "https://example.invalid/cache-smoke-1.0.tar.gz", "DEFINED_PHASES": "install",
		} {
			values[k] = v
		}
		return values, nil
	})
	pull := func(recipe []byte, ctx g2.PortageContext) (fs.FS, error) {
		t.Helper()
		out := filepath.Join(t.TempDir(), "candidate")
		err := pullGentooWithPortage(context.Background(), newReceiverFixture(t, producer, "1.0", map[string][]byte{pkg: recipe}), base, []string{producer}, out, fetcher, nil, gentooMetadataPolicy{}, ctx, "")
		return os.DirFS(out), err
	}
	managedLayout := base["metadata/layout.conf"].Data
	for _, format := range []string{"", "pms"} {
		base["metadata/layout.conf"] = &fstest.MapFile{Data: []byte("repo-name = receiver-smoke\ncache-formats = " + format + "\nthin-manifests = true\n")}
		optout, err := pull(recipe, receiverPortageContext(func(string, string, string, string, []string) (map[string]string, error) {
			t.Fatal("Portage invoked for a receiver without declared md5-dict")
			return nil, g2.ErrPortageUnavailable
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fs.Stat(optout, cache); !os.IsNotExist(err) {
			t.Fatalf("unexpected cache for opted-out receiver: %v", err)
		}
	}
	base["metadata/layout.conf"] = &fstest.MapFile{Data: managedLayout}
	failed, err := pull(recipe, receiverPortageContext(func(string, string, string, string, []string) (map[string]string, error) {
		return nil, g2.ErrPortageUnavailable
	}))
	if err == nil {
		t.Fatal("missing authoritative Portage metadata was accepted")
	}
	assertNoReceiverFiles(t, failed)
	first, err := pull(recipe, portage)
	if err != nil {
		t.Fatal(err)
	}
	firstCache := mustReadReceiverFile(t, first, cache)
	want := fmt.Sprintf("_md5_=%x", md5.Sum([]byte(mustReadReceiverFile(t, first, pkg+"/"+name))))
	if !strings.Contains(firstCache, "DEFINED_PHASES=install\n") || !strings.Contains(firstCache, "IUSE=getty systemd\n") || !strings.Contains(firstCache, want) {
		t.Fatalf("cache did not contain native fields: %s", firstCache)
	}
	copyReceiverFixture(t, base, first)
	replay, err := pull(recipe, portage)
	if err != nil {
		t.Fatal(err)
	}
	assertNoReceiverFiles(t, replay)
	// A stale or missing cache alone is a valid receiver change; other cache entries remain untouched.
	base[cache] = &fstest.MapFile{Data: []byte("IUSE=stale\n")}
	repair, err := pull(recipe, portage)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustReadReceiverFile(t, repair, cache); got != firstCache {
		t.Fatalf("repair %q", got)
	}
	if _, err := fs.Stat(repair, "metadata/md5-cache/app-misc/other-1.0"); !os.IsNotExist(err) {
		t.Fatalf("unrelated cache staged: %v", err)
	}
	copyReceiverFixture(t, base, repair)
	next := append(append([]byte{}, recipe...), []byte("# Changed recipe, same upstream version\n")...)
	revised, err := pull(next, portage)
	if err != nil {
		t.Fatal(err)
	}
	revCache := mustReadReceiverFile(t, revised, cache+"-r1")
	if !strings.Contains(revCache, fmt.Sprintf("_md5_=%x", md5.Sum([]byte(mustReadReceiverFile(t, revised, pkg+"/cache-smoke-1.0-r1.ebuild"))))) {
		t.Fatalf("revision cache mismatch: %s", revCache)
	}
	if len(versions) == 0 || versions[len(versions)-1] != "1.0-r1" {
		t.Fatalf("wrong native query revision: %v", versions)
	}
}
