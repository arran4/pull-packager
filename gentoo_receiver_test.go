// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

type receiverFixture struct {
	release ReleaseInfo
	assets  map[string][]byte
}

func (f receiverFixture) Release(context.Context, string, string) (ReleaseInfo, error) {
	return f.release, nil
}

func (f receiverFixture) Download(_ context.Context, _, _, name string, out io.Writer) error {
	body, ok := f.assets[name]
	if !ok {
		return fs.ErrNotExist
	}
	_, err := out.Write(body)
	return err
}

func newReceiverFixture(t *testing.T, repo, version string, recipes map[string][]byte) receiverFixture {
	t.Helper()
	f := receiverFixture{release: ReleaseInfo{Tag: "v" + version, Assets: []Asset{{Name: indexName}}}, assets: map[string][]byte{}}
	index := Index{Version: 1, Repository: repo, Tag: f.release.Tag}
	for pkg, recipe := range recipes {
		filename := path.Base(pkg) + "-" + version + ".ebuild"
		if !strings.Contains(string(recipe), gentooProvenancePrefix) {
			recipe = append([]byte(gentooProvenanceLine(repo, pkg)), recipe...)
		}
		f.assets[filename] = recipe
		f.release.Assets = append(f.release.Assets, Asset{Name: filename})
		index.Files = append(index.Files, File{Target: "ebuild", Asset: filename, Path: path.Join(pkg, filename), SHA256: digest(recipe)})
	}
	var err error
	f.assets[indexName], err = json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type receiverFetcher func(string, []string) (*g2.Checksums, error)

func (f receiverFetcher) FetchAndChecksum(url string, hashes []string) (*g2.Checksums, error) {
	return f(url, hashes)
}

func TestGentooReceiverTXTAR(t *testing.T) {
	ctx := context.Background()
	fixture, err := load(os.DirFS("."), "testdata/gentoo-receiver.txtar")
	if err != nil {
		t.Fatal(err)
	}
	sources, err := sourceRepositories(fixture, io.Discard)
	if err != nil || len(sources) != 1 {
		t.Fatalf("sources: %v, %v", sources, err)
	}
	const source, binary = "app-misc/tool", "app-misc/tool-bin"
	for _, thin := range []bool{true, false} {
		name := "thick"
		if thin {
			name = "thin"
		}
		t.Run(name, func(t *testing.T) {
			base := fstest.MapFS{
				"metadata/layout.conf":            {Data: []byte("thin-manifests = " + map[bool]string{true: "true", false: "false"}[thin] + "\nmanifest-hashes = SHA512 BLAKE2B\n")},
				source + "/metadata.xml":          {Mode: 0644, Data: fixture["metadata.xml"]},
				source + "/files/local.patch":     {Mode: 0644, Data: fixture["files/local.patch"]},
				source + "/files/tool-1.0.tar.gz": {Mode: 0644, Data: fixture["files/tool-1.0.tar.gz"]},
			}
			var changedDistfile bool
			fetcher := receiverFetcher(func(url string, hashes []string) (*g2.Checksums, error) {
				if !strings.HasPrefix(url, "https://example.invalid/") {
					return nil, errors.New("unexpected source URL")
				}
				body := url
				if changedDistfile {
					body += " changed"
				}
				record, err := hashGentooLocalFile(strings.NewReader(body), "DIST", path.Base(url), hashes)
				if err != nil {
					return nil, err
				}
				cs := &g2.Checksums{Size: record.Size, Hashes: map[string]string{}}
				for _, h := range record.Hashes {
					cs.Hashes[h.Type] = h.Value
				}
				return cs, nil
			})
			pull := func(version string, recipes map[string][]byte, wantErr bool) fs.FS {
				t.Helper()
				output := filepath.Join(t.TempDir(), "candidate")
				err := pullGentoo(ctx, newReceiverFixture(t, sources[0], version, recipes), base, sources, output, fetcher, nil, gentooMetadataPolicy{})
				if (err != nil) != wantErr {
					t.Fatalf("pull %s: %v (expected error %v)", version, err, wantErr)
				}
				return os.DirFS(output)
			}
			recipes := map[string][]byte{source: fixture["ebuild/source"], binary: fixture["ebuild/binary"]}
			first := pull("1.0", recipes, false)
			manifest := mustReadReceiverFile(t, first, source+"/Manifest")
			if !strings.Contains(manifest, "DIST tool-1.0.tar.gz ") ||
				strings.Contains(manifest, "EBUILD tool-1.0.ebuild ") == thin ||
				strings.Contains(manifest, "AUX local.patch ") == thin ||
				strings.Contains(manifest, "AUX tool-1.0.tar.gz ") == thin ||
				strings.Contains(manifest, "MISC metadata.xml ") == thin {
				t.Fatalf("unexpected Manifest:\n%s", manifest)
			}
			mustReadReceiverFile(t, first, binary+"/tool-bin-1.0.ebuild")
			firstMetadata := mustReadReceiverFile(t, first, binary+"/metadata.xml")
			md, err := g2.ParseMetadataBytes([]byte(firstMetadata))
			if err != nil {
				t.Fatal(err)
			}
			parsed, ok := md.(*g2.PkgMetadata)
			if !ok || parsed.Upstream == nil || len(parsed.Upstream.RemoteID) != 1 || parsed.Upstream.RemoteID[0].Text != sources[0] || len(parsed.Maintainers) != 0 || !strings.Contains(firstMetadata, "maintainer-needed") {
				t.Fatalf("invalid newly generated package metadata: %s", firstMetadata)
			}
			binaryManifest := mustReadReceiverFile(t, first, binary+"/Manifest")
			if strings.Contains(binaryManifest, "MISC metadata.xml ") == thin {
				t.Fatalf("first registration Manifest missing or wrongly contains metadata: %s", binaryManifest)
			}
			if got := mustReadReceiverFile(t, first, source+"/metadata.xml"); got != string(fixture["metadata.xml"]) {
				t.Fatalf("existing metadata changed: %s", got)
			}

			if got := mustReadReceiverFile(t, first, source+"/files/local.patch"); got != string(fixture["files/local.patch"]) {
				t.Fatalf("patch changed: %q", got)
			}
			copyReceiverFixture(t, base, first)
			var retainedLocalRecord string
			if !thin {
				record, err := hashGentooLocalFile(strings.NewReader(string(fixture["files/local.patch"])), "AUX", "local.patch", []string{g2.HashBlake2b, g2.HashSha512})
				if err != nil {
					t.Fatal(err)
				}
				original := record.String()
				record.AddHash(g2.HashSha256, digest(fixture["files/local.patch"]))
				retainedLocalRecord = record.String()
				base[source+"/Manifest"].Data = []byte(strings.Replace(manifest, original, retainedLocalRecord, 1))
			}
			assertNoReceiverFiles(t, pull("1.0", recipes, false))

			changedDistfile = true
			assertNoReceiverFiles(t, pull("1.0", recipes, true))
			changedDistfile = false

			revised := []byte(strings.ReplaceAll(string(recipes[source]), "Example source", "Revised source"))
			second := pull("1.0", map[string][]byte{source: revised, binary: fixture["invalid"]}, true)
			mustReadReceiverFile(t, second, source+"/tool-1.0-r1.ebuild")
			if !thin && !strings.Contains(mustReadReceiverFile(t, second, source+"/Manifest"), retainedLocalRecord) {
				t.Fatal("lost an existing valid local Manifest record")
			}
			if _, err := fs.Stat(second, binary); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("failed binary was staged: %v", err)
			}
			copyReceiverFixture(t, base, second)
			assertNoReceiverFiles(t, pull("1.0", map[string][]byte{source: revised}, false))
			third := pull("1.1", map[string][]byte{source: revised}, false)
			mustReadReceiverFile(t, third, source+"/tool-1.1.ebuild")
			for line := range strings.SplitSeq(manifest, "\n") {
				if strings.HasPrefix(line, "DIST ") && !strings.Contains(mustReadReceiverFile(t, third, source+"/Manifest"), line) {
					t.Fatalf("lost retained Manifest record %q", line)
				}
			}
		})
	}
}

func mustReadReceiverFile(t *testing.T, tree fs.FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(tree, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func copyReceiverFixture(t *testing.T, base fstest.MapFS, staged fs.FS) {
	t.Helper()
	if err := fs.WalkDir(staged, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			base[name] = &fstest.MapFile{Mode: 0644, Data: []byte(mustReadReceiverFile(t, staged, name))}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func assertNoReceiverFiles(t *testing.T, staged fs.FS) {
	t.Helper()
	entries, err := fs.ReadDir(staged, ".")
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected empty candidate, got %v, %v", entries, err)
	}
}

func TestGentooReceiverOwnership(t *testing.T) {
	const pkg = "app-misc/tool-bin"
	fixture, err := load(os.DirFS("."), "testdata/gentoo-receiver.txtar")
	if err != nil {
		t.Fatal(err)
	}
	sources := []string{"example/tool", "other/tool"}
	owners, err := gentooReceiverOwners(fixture, sources)
	if err != nil {
		t.Fatal(err)
	}
	base := fstest.MapFS{"metadata/layout.conf": {Data: []byte("thin-manifests = true\n")}}
	output := filepath.Join(t.TempDir(), "candidate")
	other := newReceiverFixture(t, "other/tool", "1.0", map[string][]byte{pkg: fixture["ebuild/binary"]})
	err = pullGentoo(context.Background(), other, base, []string{"other/tool"}, output, nil, owners, gentooMetadataPolicy{})
	if err == nil || !strings.Contains(err.Error(), "is owned by EXAMPLE/tool") {
		t.Fatalf("unexpected result: %v", err)
	}
	assertNoReceiverFiles(t, os.DirFS(output))

	// A binary pin neither authorizes nor enqueues the unsuffixed source recipe.
	owner := newReceiverFixture(t, "example/tool", "1.0", map[string][]byte{"app-misc/tool": fixture["ebuild/source"]})
	output = filepath.Join(t.TempDir(), "candidate")
	if err := pullGentoo(context.Background(), owner, base, []string{"example/tool"}, output, nil, owners, gentooMetadataPolicy{}); err != nil {
		t.Fatal(err)
	}
	assertNoReceiverFiles(t, os.DirFS(output))
}

func TestGentooReceiverDoesNotFetchUnverifiedInheritedSource(t *testing.T) {
	const repo, pkg = "example/tool", "app-misc/tool"
	fixture, err := load(os.DirFS("."), "testdata/gentoo-receiver.txtar")
	if err != nil {
		t.Fatal(err)
	}
	base := fstest.MapFS{
		"metadata/layout.conf":     {Data: []byte("thin-manifests = true\n")},
		"eclass/cmake.eclass":      {Data: []byte("SRC_URI+=\" https://example.invalid/eclass-extra.tar.gz\"\n")},
		pkg + "/files/local.patch": {Data: []byte("retained"), Mode: 0644},
		pkg + "/metadata.xml":      {Data: fixture["metadata.xml"], Mode: 0644},
	}
	output := filepath.Join(t.TempDir(), "candidate")
	fetcher := receiverFetcher(func(url string, _ []string) (*g2.Checksums, error) {
		t.Fatalf("attempted to fetch unverified source %q", url)
		return nil, nil
	})
	input := newReceiverFixture(t, repo, "1.0", map[string][]byte{pkg: fixture["ebuild/cmake-inherited"]})
	err = pullGentoo(context.Background(), input, base, []string{repo}, output, fetcher, nil, gentooMetadataPolicy{})
	if err == nil || !strings.Contains(err.Error(), "cannot verify SRC_URI for inherited eclasses (cmake)") {
		t.Fatalf("unexpected result: %v", err)
	}
	assertNoReceiverFiles(t, os.DirFS(output))
}

func TestGentooReceiverRejectsInvalidDuplicatePackageClaim(t *testing.T) {
	const repo, source, binary = "example/tool", "app-misc/tool", "app-misc/tool-bin"
	fixture, err := load(os.DirFS("."), "testdata/gentoo-receiver.txtar")
	if err != nil {
		t.Fatal(err)
	}
	input := newReceiverFixture(t, repo, "1.0", map[string][]byte{
		source: fixture["ebuild/source"], binary: fixture["ebuild/binary"],
	})
	var index Index
	if err := json.Unmarshal(input.assets[indexName], &index); err != nil {
		t.Fatal(err)
	}
	index.Files = append(index.Files, File{
		Target: "ebuild", Path: source + "/tool-2.0.ebuild", Asset: "tool-2.0.ebuild",
	})
	input.assets[indexName], err = json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	base := fstest.MapFS{"metadata/layout.conf": {Data: []byte("thin-manifests = true\n")}}
	output := filepath.Join(t.TempDir(), "candidate")
	fetcher := receiverFetcher(func(url string, _ []string) (*g2.Checksums, error) {
		if url != "https://example.invalid/linux-1.0.tar.gz" {
			t.Fatalf("unexpected download for conflicting candidate %s", url)
		}
		return &g2.Checksums{Size: 1, Hashes: map[string]string{
			g2.HashBlake2b: strings.Repeat("a", 128), g2.HashSha512: strings.Repeat("b", 128),
		}}, nil
	})
	err = pullGentoo(context.Background(), input, base, []string{repo}, output, fetcher, nil, gentooMetadataPolicy{})
	if err == nil || !strings.Contains(err.Error(), source+": multiple Gentoo candidates claim the package directory") {
		t.Fatalf("unexpected result: %v", err)
	}
	staged := os.DirFS(output)
	if _, err := fs.Stat(staged, source); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("conflicting source package was staged: %v", err)
	}
	mustReadReceiverFile(t, staged, binary+"/tool-bin-1.0.ebuild")
}
