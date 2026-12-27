// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func TestGentooMetadataPolicy(t *testing.T) {
	for _, tc := range []struct {
		json  string
		valid bool
	}{
		{`{}`, true},
		{`{"maintainers":[]}`, true},
		{`{"maintainers":[{"type":"person","email":"legacy@example.invalid"}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[]},{"repository":"EXAMPLE/tool","maintainers":[]}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool"}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool","package":"../bad","maintainers":[]}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"person","email":"maintainer@example.invalid","name":"A & B"}]}]}`, true},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"project","email":"project@example.invalid"}]}]}`, true},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"unknown","email":"maintainer@example.invalid"}]}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"person","email":"name <maintainer@example.invalid>"}]}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"person","email":"bad"}]}]}`, false},
		{`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"person","email":"maintainer@example.invalid"},{"type":"project","email":"MAINTAINER@example.invalid"}]}]}`, false},
		{`{"maintainers":[]} {}`, false},
		{`{"made-up":true}`, false},
	} {
		t.Run(tc.json, func(t *testing.T) {
			_, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": []byte(tc.json)})
			if (err == nil) != tc.valid {
				t.Fatalf("policy: %v", err)
			}
		})
	}
}

func TestGentooFirstRegistrationMetadataConfiguredMaintainer(t *testing.T) {
	const pkg, repo = "app-misc/tool", "example/tool"
	policy, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": []byte(`{"fallbacks":[{"repository":"example/tool","maintainers":[{"type":"person","email":"maintainer@example.invalid","name":"A & B"}]}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	base := fstest.MapFS{}
	if _, err := stageGentooMetadata(base, root, pkg, repo, policy, nil); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile(pkg + "/metadata.xml")
	if err != nil {
		t.Fatal(err)
	}
	md, err := g2.ParseMetadataBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	parsed := md.(*g2.PkgMetadata)
	if len(parsed.Maintainers) != 1 || parsed.Maintainers[0].Name != "A & B" || parsed.Maintainers[0].Type != "person" || parsed.Upstream.RemoteID[0].Text != repo || strings.Contains(string(data), "maintainer-needed") {
		t.Fatalf("bad metadata: %s", data)
	}
	// An existing package missing metadata must not gain guessed metadata.
	existing := fstest.MapFS{pkg + "/tool-1.0.ebuild": {Data: []byte("existing")}}
	another, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer another.Close()
	if _, err := stageGentooMetadata(existing, another, pkg, repo, policy, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := another.Stat(pkg + "/metadata.xml"); !os.IsNotExist(err) {
		t.Fatalf("unexpected creation: %v", err)
	}
	if _, err := fs.Stat(base, pkg); !os.IsNotExist(err) {
		t.Fatal("base mutated")
	}
}

func TestGentooMetadataExplicitOverride(t *testing.T) {
	const pkg = "app-misc/tool"
	const repo = "example/tool"
	const before = "<pkgmetadata><!-- human-edited --></pkgmetadata>"
	const after = `<pkgmetadata><upstream><remote-id type="github">example/tool</remote-id></upstream></pkgmetadata>`
	const config = "metadata/pull-packager/" + pkg + "/"
	for _, tc := range []struct {
		name, old, expectedBefore, after string
		changes                          bool
		wantErr                          string
	}{
		{"preserve by default", before, "", "", false, ""},
		{"authorize exact replacement", before, before, after, true, ""},
		{"protect subsequent human edit", before + "\n", before, after, false, "no longer matches"},
		{"idempotent replay", after, before, after, false, ""},
		{"first registration custom XML", "", "", after, true, ""},
		{"producer conflict", before, before, strings.ReplaceAll(after, repo, "other/tool"), false, "conflicts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := fstest.MapFS{}
			if tc.old != "" {
				base[pkg+"/metadata.xml"] = &fstest.MapFile{Data: []byte(tc.old)}
			}
			if tc.expectedBefore != "" {
				base[config+"before.xml"] = &fstest.MapFile{Data: []byte(tc.expectedBefore)}
			}
			if tc.after != "" {
				base[config+"after.xml"] = &fstest.MapFile{Data: []byte(tc.after)}
			}
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			changed, err := stageGentooMetadata(base, root, pkg, repo, gentooMetadataPolicy{}, nil)
			if (tc.wantErr == "" && err != nil) || (tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr))) || changed != tc.changes {
				t.Fatalf("changed = %v, err = %v; want %v and %q", changed, err, tc.changes, tc.wantErr)
			}
			if !tc.changes {
				assertNoReceiverFiles(t, root.FS())
				return
			}
			if got := mustReadReceiverFile(t, root.FS(), pkg+"/metadata.xml"); got != tc.after {
				t.Fatalf("metadata = %q", got)
			}
		})
	}
}
