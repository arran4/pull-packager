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
		{`{"maintainers":[{"type":"person","email":"maintainer@example.invalid","name":"A & B"}]}`, true},
		{`{"maintainers":[{"type":"project","email":"project@example.invalid"}]}`, true},
		{`{"maintainers":[{"type":"unknown","email":"maintainer@example.invalid"}]}`, false},
		{`{"maintainers":[{"type":"person","email":"name <maintainer@example.invalid>"}]}`, false},
		{`{"maintainers":[{"type":"person","email":"bad"}]}`, false},
		{`{"maintainers":[{"type":"person","email":"maintainer@example.invalid"},{"type":"project","email":"MAINTAINER@example.invalid"}]}`, false},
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
	policy, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": []byte(`{"maintainers":[{"type":"person","email":"maintainer@example.invalid","name":"A & B"}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	base := fstest.MapFS{}
	if err := stageNewGentooMetadata(base, root, pkg, repo, policy); err != nil {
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
	if err := stageNewGentooMetadata(existing, another, pkg, repo, policy); err != nil {
		t.Fatal(err)
	}
	if _, err := another.Stat(pkg + "/metadata.xml"); !os.IsNotExist(err) {
		t.Fatalf("unexpected creation: %v", err)
	}
	if _, err := fs.Stat(base, pkg); !os.IsNotExist(err) {
		t.Fatal("base mutated")
	}
}
