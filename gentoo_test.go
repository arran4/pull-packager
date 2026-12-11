// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type gentooTestSupplier struct {
	rel ReleaseInfo
}

func (s gentooTestSupplier) Release(context.Context, string, string) (ReleaseInfo, error) {
	return s.rel, nil
}

func (s gentooTestSupplier) Download(_ context.Context, _, _, name string, w io.Writer) error {
	_, err := io.WriteString(w, name)
	return err
}

func (s gentooTestSupplier) SourceArchiveURL(repo, tag string) (string, error) {
	return "https://example.invalid/" + repo + "/" + tag + ".tar.gz", nil
}

func TestGentooRecipes(t *testing.T) {
	const source = "EAPI=8\nDESCRIPTION='Example'\nHOMEPAGE='https://example.invalid'\nSRC_URI=\"{{.Target.SourceURL}} -> ${P}.tar.gz\"\nLICENSE='MIT'\nSLOT=0\nKEYWORDS='~amd64'\n"
	for _, tc := range []struct {
		name, config string
		assets       []Asset
		want         int
	}{
		{"source-only", `{"name":"app","license":"MIT","targets":{"ebuild-source":{"category":"app-misc"}}}`, nil, 1},
		{"both", `{"name":"app","license":"MIT","targets":{"ebuild-source":{"category":"app-misc"},"ebuild-binary":{"category":"app-misc"}}}`, []Asset{{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/amd64.tar.gz"}, {Name: "app_1.2.3_linux_arm64.tar.gz", URL: "https://example.invalid/arm64.tar.gz"}}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"config": {Data: []byte("-- config.json --\n" + tc.config + "\n-- ebuild-source/ebuild.tmpl --\n" + source)}}
			out := filepath.Join(t.TempDir(), "out")
			supplier := gentooTestSupplier{ReleaseInfo{Tag: "v1.2.3", Assets: tc.assets}}
			if err := release(context.Background(), supplier, fsys, "owner/app", "config", "v1.2.3", out, false, ""); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(out, indexName))
			if err != nil {
				t.Fatal(err)
			}
			var idx Index
			if err := json.Unmarshal(raw, &idx); err != nil || len(idx.Files) != tc.want {
				t.Fatalf("index: %+v %v", idx, err)
			}
			for _, f := range idx.Files {
				if f.Target != "ebuild" || !permitted(f.Target, f.Path) {
					t.Fatalf("invalid file %+v", f)
				}
				data, err := os.ReadFile(filepath.Join(out, f.Asset))
				if err != nil || digest(data) != f.SHA256 {
					t.Fatalf("file: %v", err)
				}
				if strings.Contains(f.Path, "/app-bin/") && (!strings.Contains(string(data), "amd64? (") || !strings.Contains(string(data), "arm64? (")) {
					t.Fatalf("missing architectures: %s", data)
				}
			}
		})
	}
}

func TestGentooSourceMustBeExplicit(t *testing.T) {
	fsys := fstest.MapFS{"config": {Data: []byte("-- config.json --\n{\"name\":\"app\",\"license\":\"MIT\",\"targets\":{\"ebuild-source\":{\"category\":\"app-misc\"}}}\n")}}
	err := release(context.Background(), gentooTestSupplier{ReleaseInfo{Tag: "v1.2.3"}}, fsys, "owner/app", "config", "v1.2.3", filepath.Join(t.TempDir(), "out"), false, "")
	if err == nil || !strings.Contains(err.Error(), "application-specific template") {
		t.Fatalf("expected missing source template, got %v", err)
	}
	for _, p := range []string{"../app/app-1.0.ebuild", "app-misc/app/other-1.0.ebuild", "app-misc/app/Manifest", "app-misc/app/app-1.0-r1.ebuild", "app-misc/app/.github/workflows/x.yml"} {
		if permitted("ebuild", p) {
			t.Errorf("accepted %s", p)
		}
	}
}
