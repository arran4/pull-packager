// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"
)

//go:embed testdata/goreleaser-documentation/*
var documentationFixtures embed.FS

func documentationFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := documentationFixtures.ReadFile("testdata/goreleaser-documentation/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGoReleaserDocumentationIntent(t *testing.T) {
	var h goReleaserHints
	if err := yaml.Unmarshal(documentationFixture(t, "intent.yaml"), &h); err != nil {
		t.Fatal(err)
	}
	var cfg Target
	applyGoReleaserDocumentation(h, "mostcomm", &cfg)
	if !reflect.DeepEqual(cfg.Doman, []string{"mostcomm.1"}) ||
		!reflect.DeepEqual(cfg.Dodoc, []string{"README.md", "manual/guide.txt"}) {
		t.Fatalf("%+v", cfg)
	}
	cfg = Target{Doman: []string{}, Dodoc: []string{"explicit.txt"}}
	applyGoReleaserDocumentation(h, "mostcomm", &cfg)
	if cfg.Doman == nil || len(cfg.Doman) != 0 || !reflect.DeepEqual(cfg.Dodoc, []string{"explicit.txt"}) {
		t.Fatalf("override changed: %+v", cfg)
	}
	h.Archives = append(h.Archives, goReleaserArchive{})
	cfg = Target{}
	applyGoReleaserDocumentation(h, "mostcomm", &cfg)
	if len(cfg.Doman) != 0 || len(cfg.Dodoc) != 0 {
		t.Fatalf("inferred from ambiguous archives: %+v", cfg)
	}
}

func TestGoReleaserDocumentationConflicts(t *testing.T) {
	var h goReleaserHints
	if err := yaml.Unmarshal(documentationFixture(t, "conflict.yaml"), &h); err != nil {
		t.Fatal(err)
	}
	var cfg Target
	applyGoReleaserDocumentation(h, "app", &cfg)
	if !reflect.DeepEqual(cfg.Doman, []string{"man/example.1"}) {
		t.Fatalf("unsafe or conflicting member inferred: %+v", cfg)
	}
	h.NFPMS = nil
	cfg = Target{}
	applyGoReleaserDocumentation(h, "app", &cfg)
	if len(cfg.Doman) != 0 || len(cfg.Dodoc) != 0 {
		t.Fatalf("inferred intent from archive membership alone: %+v", cfg)
	}
}

func TestGoReleaserDocumentationRelease(t *testing.T) {
	for _, tc := range []struct {
		name, yaml, config string
		wantDocs, wantErr  bool
	}{
		{"inferred", "app.yaml", "config.txtar", true, false},
		{"explicit-empty", "app.yaml", "explicit.txtar", false, false},
		{"missing-member", "missing.yaml", "config.txtar", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := ReleaseInfo{Tag: "v1.2.3", Assets: []Asset{
				{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/app-amd64.tar.gz"},
				{Name: "app_1.2.3_linux_arm64.tar.gz", URL: "https://example.invalid/app-arm64.tar.gz"},
			}}
			supplier := fixtureGentooSupplier(t, rel, "app", "")
			fsys := fstest.MapFS{
				".goreleaser.yaml": {Data: documentationFixture(t, tc.yaml)},
				"config.txtar":     {Data: documentationFixture(t, tc.config)},
			}
			out := filepath.Join(t.TempDir(), "candidate")
			err := release(context.Background(), supplier, fsys, "owner/app", "config.txtar", rel.Tag, out, false, "")
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "missing.1") {
					t.Fatalf("expected missing archive member, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, "app-bin-1.2.3.ebuild"))
			if err != nil {
				t.Fatal(err)
			}
			for _, command := range []string{`dodoc "README.md"`, `doman "app.1"`} {
				if strings.Contains(string(data), command) != tc.wantDocs {
					t.Errorf("unexpected %q in %s", command, data)
				}
			}
		})
	}
}
