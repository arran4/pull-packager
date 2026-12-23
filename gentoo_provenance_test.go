// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func TestGentooSourceOnlyProvenance(t *testing.T) {
	const repo, pkg = "example/tool", "app-misc/tool"
	distfileRequested := errors.New("validated candidate reached distfile verification")
	const recipe = "EAPI=8\nLICENSE=MIT\nSLOT=0\nSRC_URI=https://example.invalid/source.tar.gz\n"
	for _, tc := range []struct {
		name, content, metadata, prior, rejectReason string
		explicitMap                                  bool
	}{
		{"legacy with matching existing owner", recipe, repo, "", "", false},
		{"legacy cannot first register", recipe, "", "", "new package requires", false},
		{"legacy explicit map remains compatible", recipe, "", "", "", true},
		{"matching first registration", gentooProvenanceLine(repo, pkg) + recipe, "", "", "", false},
		{"metadata owner mismatch", gentooProvenanceLine(repo, pkg) + recipe, "other/tool", "", "ownership conflict", false},
		{"package path mismatch", gentooProvenanceLine(repo, "app-misc/another") + recipe, "", "", "does not match", false},
		{"trusted producer mismatch", gentooProvenanceLine("other/tool", pkg) + recipe, "", "", "does not match", false},
		{"cannot adopt ownerless existing package", gentooProvenanceLine(repo, pkg) + recipe, "-", recipe, "cannot establish", false},
		{"retained recipe provides durable owner", gentooProvenanceLine(repo, pkg) + recipe, "-", gentooProvenanceLine(repo, pkg) + recipe, "", false},
		{"conflicting claims fail", gentooProvenanceLine(repo, pkg) + recipe, repo, gentooProvenanceLine("other/tool", pkg) + recipe, "ownership conflict", false},
		{"repeated header", strings.Repeat(gentooProvenanceLine(repo, pkg), 2) + recipe, "", "", "invalid or repeated", false},
		{"non-header lookalike not accepted", recipe + gentooProvenanceLine(repo, pkg), "", "", "invalid or repeated", false},
		{"unknown schema", strings.Replace(gentooProvenanceLine(repo, pkg), "v1", "v2", 1) + recipe, "", "", "invalid or repeated", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := fstest.MapFS{"metadata/layout.conf": {Data: []byte("thin-manifests = true\n")}}
			if tc.metadata == "-" {
				base[pkg+"/metadata.xml"] = &fstest.MapFile{Mode: 0644, Data: []byte("<pkgmetadata/>")}
			} else if tc.metadata != "" {
				base[pkg+"/metadata.xml"] = &fstest.MapFile{Mode: 0644, Data: []byte("<pkgmetadata><upstream><remote-id type=\"github\">" + tc.metadata + "</remote-id></upstream></pkgmetadata>")}
			}
			if tc.prior != "" {
				base[pkg+"/tool-0.9.ebuild"] = &fstest.MapFile{Mode: 0644, Data: []byte(tc.prior)}
			}
			// Build the checksum/index directly so deliberately legacy and
			// malformed ebuild headers are not modified by fixture defaults.
			input := newReceiverFixture(t, repo, "1.0", map[string][]byte{pkg: []byte(tc.content)})
			input.assets["tool-1.0.ebuild"] = []byte(tc.content)
			previous := digest(append([]byte(gentooProvenanceLine(repo, pkg)), []byte(tc.content)...))
			input.assets[indexName] = []byte(strings.Replace(string(input.assets[indexName]), previous, digest([]byte(tc.content)), 1))
			output := filepath.Join(t.TempDir(), "output")
			fetcher := receiverFetcher(func(string, []string) (*g2.Checksums, error) {
				return nil, distfileRequested
			})
			var owners map[string]string
			if tc.explicitMap {
				owners = map[string]string{pkg: repo}
			}
			err := pullGentoo(context.Background(), input, base, []string{repo}, output, fetcher, owners, gentooMetadataPolicy{})
			if tc.rejectReason == "" {
				if !errors.Is(err, distfileRequested) && (err == nil || !strings.Contains(err.Error(), distfileRequested.Error())) {
					t.Fatalf("validated candidate did not reach distfile verification: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.rejectReason) {
				t.Fatalf("wanted rejection %q, got %v", tc.rejectReason, err)
			}
			assertNoReceiverFiles(t, os.DirFS(output))
		})
	}
}

const (
	ownershipTestRepo     = "example/tool"
	ownershipTestPkg      = "app-misc/tool"
	ownershipTestRecipe   = "EAPI=8\nLICENSE=MIT\nSLOT=0\nSRC_URI=https://example.invalid/source.tar.gz\n"
	ownershipTestMetadata = "<pkgmetadata><upstream><remote-id type=\"github\">example/tool</remote-id></upstream></pkgmetadata>"
)

func assertGentooOwnershipRejection(t *testing.T, base fs.FS, reason string) {
	t.Helper()
	input := newReceiverFixture(t, ownershipTestRepo, "1.0", map[string][]byte{
		ownershipTestPkg: []byte(ownershipTestRecipe),
	})
	output := filepath.Join(t.TempDir(), "candidate")
	fetcher := receiverFetcher(func(string, []string) (*g2.Checksums, error) {
		t.Fatal("rejected candidate attempted distfile verification")
		return nil, nil
	})
	err := pullGentoo(context.Background(), input, base, []string{ownershipTestRepo}, output, fetcher, nil, gentooMetadataPolicy{})
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("wanted rejection %q, got %v", reason, err)
	}
	assertNoReceiverFiles(t, os.DirFS(output))
}

func TestGentooOwnershipInvalidOverlayMetadata(t *testing.T) {
	for _, c := range []struct{ name, metadata, reason string }{
		{"malformed XML", "<pkgmetadata><upstream>", "invalid package metadata"},
		{"non-GitHub remote", strings.Replace(ownershipTestMetadata, `type="github"`, `type="gitlab"`, 1), "cannot establish existing package ownership"},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := fstest.MapFS{
				"metadata/layout.conf":             {Data: []byte("thin-manifests = true\n")},
				ownershipTestPkg + "/metadata.xml": {Data: []byte(c.metadata), Mode: 0644},
			}
			assertGentooOwnershipRejection(t, base, c.reason)
		})
	}
}

func TestGentooOwnershipRejectsSymlinks(t *testing.T) {
	for _, c := range []struct{ name, link, target, contents, reason string }{
		{"category", "app-misc", "tool/metadata.xml", ownershipTestMetadata, "category path is not a regular directory"},
		{"package", ownershipTestPkg, "metadata.xml", ownershipTestMetadata, "package path is not a regular directory"},
		{"metadata", ownershipTestPkg + "/metadata.xml", "record", ownershipTestMetadata, "metadata.xml is not a regular file"},
		{"retained recipe", ownershipTestPkg + "/tool-0.9.ebuild", "recipe", gentooProvenanceLine(ownershipTestRepo, ownershipTestPkg) + ownershipTestRecipe, "existing ebuild tool-0.9.ebuild is not a regular file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, outside := t.TempDir(), t.TempDir()
			write := func(name, data string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(dir, "metadata/layout.conf"), "thin-manifests = true\n")
			target := filepath.Join(outside, c.target)
			write(target, c.contents)
			if c.name == "category" || c.name == "package" {
				target = outside
			}
			if c.name == "retained recipe" {
				write(filepath.Join(dir, ownershipTestPkg, "metadata.xml"), ownershipTestMetadata)
			}
			link := filepath.Join(dir, c.link)
			if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			assertGentooOwnershipRejection(t, os.DirFS(dir), c.reason)
		})
	}
}
