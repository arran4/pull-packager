// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestGentooPortagePilot prepares real published binary recipes and a
// source-only fixture for the independent native Portage workflow.
func TestGentooPortagePilot(t *testing.T) {
	dir := os.Getenv("PULL_PACKAGER_GENTOO_FIXTURE_DIR")
	if dir == "" {
		t.Skip("native Portage fixture only")
	}
	ctx := context.Background()
	write := func(f File, data []byte) {
		t.Helper()
		dest := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	supplier := githubSupplier{}
	for _, version := range []string{"0.0.8", "0.0.9"} {
		tag := "v" + version
		rel, err := supplier.Release(ctx, "arran4/pull-packager", tag)
		if err != nil {
			t.Fatal(err)
		}
		f, data, err := gentooRecipe(ctx, supplier, "arran4/pull-packager", rel, Config{Name: "pull-packager", Description: "Pull Packager", Homepage: "https://arran4.github.io/pull-packager/", License: "AGPL-3.0-only"}, Target{Type: "binary", Category: "app-misc", Asset: "pull-packager_" + version + "_linux_amd64.tar.gz"}, nil, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		write(f, data)
	}
	// Prebuilt archives may include a Makefile; Portage must not build it.
	binaryAsset := Asset{Name: "binary-smoke_1.0.0_linux_amd64.tar.gz", URL: "https://example.invalid/binary-smoke.tar.gz"}
	binaryBytes, err := os.ReadFile(os.Getenv("PULL_PACKAGER_GENTOO_ARCHIVE"))
	if err != nil {
		t.Fatal(err)
	}
	fixture := gentooArchiveFixture{archives: map[string][]byte{}}
	fixture.addArchive(&binaryAsset, binaryBytes)
	f, data, err := gentooRecipe(ctx, fixture, "owner/binary-smoke", ReleaseInfo{Tag: "v1.0.0", Assets: []Asset{binaryAsset}}, Config{Name: "binary-smoke", Description: "Prebuilt archive fixture", Homepage: "https://example.invalid", License: "MIT"}, Target{Type: "binary", Category: "app-misc"}, nil, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	write(f, data)
	const source = "EAPI=8\nDESCRIPTION='Source fixture'\nHOMEPAGE='https://example.invalid'\nSRC_URI=\"{{.Target.SourceURL}} -> ${P}.tar.gz\"\nLICENSE='MIT'\nSLOT=0\nKEYWORDS='~amd64'\nsrc_compile() {\n\temake\n}\nsrc_install() {\n\tdobin pull-packager-source-smoke\n}\n"
	f, data, err = gentooRecipe(ctx, gentooTestSupplier{}, "owner/source", ReleaseInfo{Tag: "v1.0.0"}, Config{Name: "pull-packager-source-smoke", License: "MIT"}, Target{Type: "source", Category: "app-misc", SourceURL: "https://example.invalid/source.tar.gz"}, map[string][]byte{"ebuild-source/ebuild.tmpl": []byte(source)}, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	write(f, data)
}
