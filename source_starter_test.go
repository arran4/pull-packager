// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/tools/txtar"
)

func TestSourceStarterRelease(t *testing.T) {
	ctx := context.Background()
	rel := ReleaseInfo{
		Tag: "v1.2.3", CreatedAt: "2026-12-01T12:34:56Z",
		Assets: []Asset{{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/app.tar.gz"}},
	}
	supplier := fixtureGentooSupplier(t, rel, "app", "")
	fsys := fstest.MapFS{
		"config.txtar":    {Data: []byte("Starter opt-in alongside existing binaries.\n-- config.json --\n{\"name\":\"app\",\"description\":\"Example application\",\"license\":\"MIT\"}\n-- debian-source-config.json --\n{\"source-url\":\"https://example.invalid/source.tar.gz\"}\n-- rpm-source-config.json --\n{\"source-url\":\"https://example.invalid/source.tar.gz\"}\n-- debian-source/debian/source/format.tmpl --\n3.0 (quilt)\n")},
		"go.mod":          {Data: []byte("module example.invalid/app\ngo 1.25.3\n")},
		"cmd/app/main.go": {Data: []byte("package main\nfunc main() {}\n")},
	}
	out := filepath.Join(t.TempDir(), "candidate")
	if err := release(ctx, supplier, fsys, "owner/app", "config.txtar", rel.Tag, out, false, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, indexName))
	if err != nil {
		t.Fatal(err)
	}
	var index Index
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	targets := map[string]bool{}
	for _, file := range index.Files {
		targets[file.Target] = true
		if !strings.HasSuffix(file.Target, "-source") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(out, file.Asset))
		if err != nil {
			t.Fatal(err)
		}
		if file.SHA256 != digest(data) || !strings.HasSuffix(file.Asset, "-source-starter.txtar") {
			t.Fatalf("invalid source starter index entry: %+v", file)
		}
		bundle := txtar.Parse(data)
		if !strings.Contains(string(bundle.Comment), "EXPERIMENTAL / UNVERIFIED") {
			t.Fatal("missing experimental warning")
		}
		if permitted(file.Target, file.Path) {
			t.Fatal("source starter exposed as a receiver target")
		}
		members := map[string]string{}
		for _, member := range bundle.Files {
			members[member.Name] = string(member.Data)
		}
		if file.Target == "debian-source" {
			if len(members) != 5 || !strings.Contains(members["debian/rules"], "./cmd/app") || !strings.Contains(members["debian/control"], "golang-any") || members["debian/source/format"] != "3.0 (quilt)\n" || !strings.Contains(members["debian/changelog"], "01 Dec 2026 12:34:56 +0000") {
				t.Fatalf("bad Debian starter: %+v", members)
			}
		} else if len(members) != 1 || !strings.Contains(members["app.spec"], "%autosetup") || !strings.Contains(members["app.spec"], "./cmd/app") {
			t.Fatalf("bad RPM starter: %+v", members)
		}
	}
	for _, target := range []string{"debian-source", "rpm-source", "arch", "nix", "cask"} {
		if !targets[target] {
			t.Errorf("missing %s: %v", target, targets)
		}
	}
}

func TestSourceStarterExplicitSelection(t *testing.T) {
	c, err := readConfig(nil)
	if err != nil || !c.autoTargets || len(c.Targets) != 0 {
		t.Fatalf("source starters changed default selection: %+v %v", c, err)
	}
	for _, target := range []string{"debian", "rpm"} {
		if _, err := readConfig(map[string][]byte{target + "-config.json": []byte("{}")}); err == nil {
			t.Errorf("accepted binary %s overlay", target)
		}
	}
}

func TestSourceStarterOverridesAndErrors(t *testing.T) {
	ctx := context.Background()
	rel := ReleaseInfo{Tag: "v1.2.3"}
	meta := Config{Name: "app", License: "MIT", Description: "Test"}
	cfg := Target{Type: "source", SourceURL: "https://example.invalid/source.tar.gz", SourcePackage: "./custom"}
	fsys := fstest.MapFS{"go.mod":          {Data: []byte("module example.invalid/app\ngo 1.25.3\n")}}
	overrides := map[string][]byte{"rpm-source/package.spec.tmpl": []byte("Name: {{.Name}}\n# package {{.Target.SourcePackage}}\n")}
	_, data, err := sourceStarter(ctx, testSupplier{}, fsys, "owner/app", "rpm", rel, meta, cfg, overrides)
	if err != nil || !strings.Contains(string(data), "# package ./custom") {
		t.Fatalf("override not applied: %s %v", data, err)
	}
	for _, tc := range []struct {
		target string
		cfg    Target
		meta   Config
	}{
		{"rpm", Target{Type: "binary"}, meta},
		{"rpm", Target{Type: "source", SourceURL: cfg.SourceURL, SourcePackage: "../unsafe"}, meta},
		{"rpm", cfg, Config{Name: "app", Description: "%(echo unsafe)", License: "MIT"}},
		{"debian", cfg, Config{Name: "app", Description: "Test", License: ""}},
	} {
		if _, _, err := sourceStarter(ctx, testSupplier{}, fsys, "owner/app", tc.target, rel, tc.meta, tc.cfg, nil); err == nil {
			t.Fatalf("accepted invalid starter: %+v", tc)
		}
	}
	if _, _, err := sourceStarter(ctx, testSupplier{}, fstest.MapFS{}, "owner/app", "debian", rel, meta, cfg, nil); err == nil {
		t.Fatal("accepted non-Go application")
	}
}
