// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arran4/g2"
)

// TestGentooPortagePilot prepares real published binary recipes and a
// source-only fixture for the independent native Portage workflow.
func TestGentooPortagePilot(t *testing.T) {
	dir := os.Getenv("PULL_PACKAGER_GENTOO_FIXTURE_DIR")
	if dir == "" {
		t.Skip("native Portage fixture only")
	}
	ctx := context.Background()
	base := os.DirFS(dir)
	distfiles := os.Getenv("PULL_PACKAGER_GENTOO_DISTFILES")
	fetcher := receiverFetcher(func(rawURL string, hashes []string) (*g2.Checksums, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, err
		}
		name := path.Base(u.Path)
		f, err := os.Open(filepath.Join(distfiles, name))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		entry, err := hashGentooLocalFile(f, "DIST", name, hashes)
		if err != nil {
			return nil, err
		}
		checksums := &g2.Checksums{Size: entry.Size, Hashes: map[string]string{}}
		for _, h := range entry.Hashes {
			checksums.Hashes[h.Type] = h.Value
		}
		return checksums, nil
	})
	stage := func(producer string, f File, data []byte) {
		t.Helper()
		version := g2.ParseEbuildVariables(path.Base(f.Path))["PV"]
		output := filepath.Join(t.TempDir(), "candidate")
		input := newReceiverFixture(t, producer, version, map[string][]byte{path.Dir(f.Path): data})
		if err := pullGentoo(ctx, input, base, []string{producer}, output, fetcher, nil, gentooMetadataPolicy{}); err != nil {
			t.Fatal(err)
		}
		// Publish the staged files into the disposable overlay for the native test.
		candidate := os.DirFS(output)
		err := fs.WalkDir(candidate, ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			dest := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				return err
			}
			content, err := fs.ReadFile(candidate, name)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, content, 0644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	const releasedProducer = "arran4/pull-packager"
	const binaryProducer = "owner/binary-smoke"
	const sourceProducer = "owner/source"
	supplier := githubSupplier{}
	for _, version := range []string{"0.0.8", "0.0.9"} {
		tag := "v" + version
		rel, err := supplier.Release(ctx, releasedProducer, tag)
		if err != nil {
			t.Fatal(err)
		}
		f, data, err := gentooRecipe(ctx, supplier, releasedProducer, rel, Config{Name: "pull-packager", Description: "Pull Packager", Homepage: "https://arran4.github.io/pull-packager/", License: "AGPL-3.0-only"}, Target{Type: "binary", Category: "app-misc", Asset: "pull-packager_" + version + "_linux_amd64.tar.gz"}, nil, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		stage(releasedProducer, f, data)
	}
	// Prebuilt archives may include a Makefile; Portage must not build it.
	binaryAsset := Asset{Name: "binary-smoke_1.0.0_linux_amd64.tar.gz", URL: "https://example.invalid/binary-smoke_1.0.0_linux_amd64.tar.gz"}
	binaryBytes, err := os.ReadFile(os.Getenv("PULL_PACKAGER_GENTOO_ARCHIVE"))
	if err != nil {
		t.Fatal(err)
	}
	fixture := gentooArchiveFixture{archives: map[string][]byte{}}
	fixture.addArchive(&binaryAsset, binaryBytes)
	f, data, err := gentooRecipe(ctx, fixture, binaryProducer, ReleaseInfo{Tag: "v1.0.0", Assets: []Asset{binaryAsset}}, Config{Name: "binary-smoke", Description: "Prebuilt archive fixture", Homepage: "https://example.invalid", License: "MIT"}, Target{Type: "binary", Category: "app-misc"}, nil, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	stage(binaryProducer, f, data)
	const source = "EAPI=8\nDESCRIPTION='Source fixture'\nHOMEPAGE='https://example.invalid'\nSRC_URI=\"{{.Target.SourceURL}} -> ${P}.tar.gz\"\nLICENSE='MIT'\nSLOT=0\nKEYWORDS='~amd64'\nBDEPEND='dev-build/cmake'\nsrc_configure() {\n\tcmake -S . -B build -DCMAKE_INSTALL_PREFIX=/usr || die\n}\nsrc_compile() {\n\tcmake --build build || die\n}\nsrc_install() {\n\tDESTDIR=\"${D}\" cmake --install build || die\n}\n"
	f, data, err = gentooRecipe(ctx, gentooTestSupplier{}, sourceProducer, ReleaseInfo{Tag: "v1.0.0"}, Config{Name: "pull-packager-source-smoke", License: "MIT"}, Target{Type: "source", Category: "app-misc", SourceURL: "https://example.invalid/pull-packager-source-smoke-1.0.0.tar.gz"}, map[string][]byte{"ebuild-source/ebuild.tmpl": []byte(source)}, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	auxDir := filepath.Join(dir, filepath.FromSlash(path.Dir(f.Path)), "files")
	if err := os.MkdirAll(auxDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(auxDir, "pull-packager-source-smoke-1.0.0.tar.gz"), []byte("local file sharing the DIST basename\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// The AUX fixture makes this an existing package. Declare its previously
	// established producer in overlay metadata just as a real overlay would.
	metadata := "<pkgmetadata><upstream><remote-id type=\"github\">" + sourceProducer + "</remote-id></upstream></pkgmetadata>\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(auxDir), "metadata.xml"), []byte(metadata), 0644); err != nil {
		t.Fatal(err)
	}
	stage(sourceProducer, f, data)
	stage(sourceProducer, f, []byte(strings.Replace(string(data), "-DCMAKE_INSTALL_PREFIX=/usr", "-DCMAKE_INSTALL_PREFIX=/usr -DSMOKE_REVISION=ON", 1)))
}
