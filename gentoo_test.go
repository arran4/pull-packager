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

func TestGentooStableVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"1.2.3", true}, {"1.02a", true}, {"1.0_p1", true},
		{"1.0_rc1", false}, {"1.0_alpha1_p1", false}, {"1.0-r0", false},
		{"1.0-r1", false}, {"1.0.0+build", false}, {"1..0", false}, {"", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			if got := stableGentooVersion(tc.version); got != tc.want {
				t.Fatalf("stable version = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGentooIdentity(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"custom/app/app-1.0.ebuild", true},
		{"app-misc/app/app-1.0_p1.ebuild", true},
		{"app-misc/app/app-1.0-r0.ebuild", false},
		{"app-misc/app/app-1.0_rc1.ebuild", false},
		{"app-misc/app:0/app:0-1.0.ebuild", false},
		{"app-misc/app-1/app-1-1.0.ebuild", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if got := permittedEbuild(tc.path); got != tc.want {
				t.Fatalf("permitted = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGentooLicenseMapping(t *testing.T) {
	for _, tc := range []struct {
		spdx, override, want string
	}{
		{"GPL-3.0-or-later", "", "GPL-3+"},
		{"BSD-3-Clause", "", "BSD"},
		{"MIT OR Apache-2.0", "|| ( MIT Apache-2.0 )", "|| ( MIT Apache-2.0 )"},
		{"unknown", "", ""},
	} {
		t.Run(tc.spdx, func(t *testing.T) {
			got, err := gentooLicense(tc.spdx, tc.override)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("license = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestGentooBinaryArchitecturesAndConfiguration(t *testing.T) {
	assets := []Asset{
		{Name: "app_1.2.3_linux_386.tar.gz", URL: "https://example.invalid/x86.tar.gz"},
		{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/amd64.tar.gz"},
		{Name: "app_1.2.3_linux_arm64.tar.gz", URL: "https://example.invalid/arm64.tar.gz"},
		{Name: "app_1.2.3_linux_riscv64.tar.gz", URL: "https://example.invalid/riscv.tar.gz"},
	}
	empty := ""
	target := Target{Type: "binary", Category: "app-misc", Slot: "1", Restrict: &empty,
		Keywords:          []string{"~x86", "~amd64", "~arm64", "~riscv"},
		BuildDependencies: "dev-util/pkgconf", CompileDependencies: "dev-libs/example", RuntimeDependencies: "dev-libs/base", Dependencies: []string{"dev-util/github-cli"},
		Dobin: []string{}, Dosbin: []string{"app"}, Dodoc: []string{"README.md"}, Doman: []string{"app.1"}}
	rel := ReleaseInfo{Tag: "v1.2.3", Assets: assets}
	metadata := Config{Name: "app", License: "MIT"}
	recipe := func(cfg Target, rel ReleaseInfo) ([]byte, error) {
		_, data, err := gentooRecipe(context.Background(), gentooTestSupplier{}, "owner/app", rel, metadata, cfg, nil, map[string]string{})
		return data, err
	}
	data, err := recipe(target, rel)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"x86? (", "amd64? (", "arm64? (", "riscv? (", "SLOT='1'", "RESTRICT=''", "BDEPEND='dev-util/pkgconf'", "DEPEND='dev-libs/example'", "RDEPEND='dev-libs/base dev-util/github-cli'", "dosbin 'app'", "dodoc 'README.md'", "doman 'app.1'", "${P}-app_1.2.3_linux_386.tar.gz"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %q in:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "dobin ") {
		t.Errorf("explicit empty dobin list did not disable default: %s", data)
	}
	t.Run("keyword without asset", func(t *testing.T) {
		cfg := target
		cfg.Keywords = []string{"~ppc"}
		if _, err := recipe(cfg, rel); err == nil {
			t.Fatal("accepted keyword without a selected asset")
		}
	})
	t.Run("duplicate architecture", func(t *testing.T) {
		duplicate := rel
		duplicate.Assets = append(append([]Asset(nil), rel.Assets...), Asset{Name: "app_1.2.3_linux_x86_64.tar.gz", URL: "https://example.invalid/duplicate.tar.gz"})
		if _, err := recipe(target, duplicate); err == nil {
			t.Fatal("accepted two archives for one architecture")
		}
	})
}

func TestGentooPlatform(t *testing.T) {
	for _, tc := range []struct {
		name, os, arch string
	}{
		{"app_1.0_linux_amd64.tar.gz", "linux", "amd64"},
		{"app_1.0_linux_arm64.tar.gz", "linux", "arm64"},
		{"app_1.0_linux_386.tar.gz", "linux", "x86"},
		{"app_1.0_linux_riscv64.tar.gz", "linux", "riscv"},
		{"app_1.0_linux_powerpc64le.tar.gz", "linux", "ppc64"},
		{"app_1.0_linux_amd64unknown.tar.gz", "linux", ""},
		{"app_1.0_linux_mips64.tar.gz", "linux", ""},
		{"app_1.0_linux_arm64ec.tar.gz", "linux", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := gentooPlatform(Asset{Name: tc.name}, "app", "v1.0")
			if err != nil || a.OS != tc.os || a.GentooArch != tc.arch {
				t.Fatalf("platform = %q/%q, %v; want %q/%q", a.OS, a.GentooArch, err, tc.os, tc.arch)
			}
		})
	}
}
