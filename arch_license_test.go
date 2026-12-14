// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type archLicenseSupplier struct {
	gentooArchiveFixture
}

func (s archLicenseSupplier) ReadFile(_ context.Context, _, ref, name string) ([]byte, error) {
	if ref == "v1.2.3" && (name == "LICENSE" || name == "COPYING") {
		return []byte("Original copyright and license: " + name + "\n"), nil
	}
	return nil, fs.ErrNotExist
}

func TestArchLicenseSources(t *testing.T) {
	ctx := context.Background()
	rel := ReleaseInfo{Tag: "v1.2.3", Assets: []Asset{
		{Name: "app_linux_amd64.tar.gz", URL: "https://example.invalid/app-amd64.tar.gz"},
		{Name: "app_linux_arm64.tar.gz", URL: "https://example.invalid/app-arm64.tar.gz"},
	}}
	s := archLicenseSupplier{fixtureGentooSupplier(t, rel, "app", "")}
	for _, tc := range []struct {
		name, override string
		count          int
	}{
		{"default", "", 1},
		{"multiple", `,"license-files":["LICENSE","COPYING"]`, 2},
		{"missing", `,"license-files":["MISSING"]`, 0},
		{"unsafe", `,"license-files":["../LICENSE"]`, 0},
		{"duplicate", `,"license-files":["LICENSE","LICENSE"]`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "-- config.json --\n{\"name\":\"app\",\"license\":\"MIT\",\"targets\":{\"arch\":{\"type\":\"binary\"" + tc.override + "}}}\n"
			out := filepath.Join(t.TempDir(), "candidate")
			err := release(ctx, s, fstest.MapFS{"config": {Data: []byte(config)}}, "owner/app", "config", rel.Tag, out, false, "")
			if tc.count == 0 {
				if err == nil {
					t.Fatal("accepted invalid license selection")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(out, indexName))
			if err != nil {
				t.Fatal(err)
			}
			var idx Index
			if err := json.Unmarshal(raw, &idx); err != nil {
				t.Fatal(err)
			}
			if len(idx.Files) != tc.count+1 {
				t.Fatalf("unexpected index: %+v", idx)
			}
			recipe, err := os.ReadFile(filepath.Join(out, "app-PKGBUILD"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"options=('!strip' '!debug')", "source=('upstream-license-1.txt'", "sha256sums=(", "usr/share/licenses/$pkgname/"} {
				if !strings.Contains(string(recipe), want) {
					t.Fatalf("missing %q in recipe: %s", want, recipe)
				}
			}
			for _, f := range idx.Files {
				b, err := os.ReadFile(filepath.Join(out, f.Asset))
				if err != nil || digest(b) != f.SHA256 || !permitted(f.Target, f.Path) {
					t.Fatalf("invalid indexed file %+v: %v", f, err)
				}
				if strings.HasSuffix(f.Path, ".txt") && (!strings.Contains(string(b), "Original copyright and license:") || !strings.Contains(string(recipe), f.SHA256)) {
					t.Fatalf("incorrect license source: %+v", f)
				}
			}
		})
	}
}
