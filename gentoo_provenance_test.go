// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"fmt"
	"github.com/arran4/g2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestGentooSourceOnlyProvenance(t *testing.T) {
	const repo, pkg = "example/tool", "app-misc/tool"
	const recipe = "EAPI=8\nLICENSE=MIT\nSLOT=0\nSRC_URI=https://example.invalid/source.tar.gz\n"
	for _, tc := range []struct {
		name, content, metadata, prior, want string
	}{
		{"legacy with matching existing owner", recipe, repo, "", "fetch"},
		{"legacy cannot first register", recipe, "", "", "new package requires"},
		{"legacy explicit map remains compatible", recipe, "", "", "fetch"},
		{"matching first registration", gentooProvenanceLine(repo, pkg) + recipe, "", "", "fetch"},
		{"metadata owner mismatch", gentooProvenanceLine(repo, pkg) + recipe, "other/tool", "", "ownership conflict"},
		{"package path mismatch", gentooProvenanceLine(repo, "app-misc/another") + recipe, "", "", "does not match"},
		{"trusted producer mismatch", gentooProvenanceLine("other/tool", pkg) + recipe, "", "", "does not match"},
		{"cannot adopt ownerless existing package", gentooProvenanceLine(repo, pkg) + recipe, "-", recipe, "cannot establish"},
		{"retained recipe provides durable owner", gentooProvenanceLine(repo, pkg) + recipe, "-", gentooProvenanceLine(repo, pkg) + recipe, "fetch"},
		{"conflicting claims fail", gentooProvenanceLine(repo, pkg) + recipe, repo, gentooProvenanceLine("other/tool", pkg) + recipe, "ownership conflict"},
		{"repeated header", strings.Repeat(gentooProvenanceLine(repo, pkg), 2) + recipe, "", "", "invalid or repeated"},
		{"non-header lookalike not accepted", recipe + gentooProvenanceLine(repo, pkg), "", "", "invalid or repeated"},
		{"unknown schema", strings.Replace(gentooProvenanceLine(repo, pkg), "v1", "v2", 1) + recipe, "", "", "invalid or repeated"},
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
				return nil, fmt.Errorf("fetch")
			})
			var owners map[string]string
			if tc.name == "legacy explicit map remains compatible" {
				owners = map[string]string{pkg: repo}
			}
			err := pullGentoo(context.Background(), input, base, []string{repo}, output, fetcher, owners)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted %q, got %v", tc.want, err)
			}
			assertNoReceiverFiles(t, os.DirFS(output))
		})
	}
}
