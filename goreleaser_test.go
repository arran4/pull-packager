// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

type taggedGoReleaserSupplier struct{ testSupplier }

func (taggedGoReleaserSupplier) ReadFile(_ context.Context, _, ref, name string) ([]byte, error) {
	if ref == "v1.0.0" && name == ".goreleaser.yml" {
		return []byte("project_name: git-tag-inc\nbuilds:\n  - id: inc\n    binary: git-tag-inc\n  - id: cmp\n    binary: git-tag-cmp\n"), nil
	}
	return nil, fs.ErrNotExist
}

func TestGoReleaserDiscovery(t *testing.T) {
	h, err := readGoReleaserHints(context.Background(), taggedGoReleaserSupplier{}, fstest.MapFS{"goreleaser.yaml": {Data: []byte("project_name: wrong")}}, "owner/repo", "v1.0.0")
	if err != nil || h.Project != "git-tag-inc" {
		t.Fatalf("%+v: %v", h, err)
	}
	var target Target
	if err := resolveBinaries(h, h.Project, &target); err != nil || !reflect.DeepEqual(target.BinaryNames(), []string{"git-tag-inc", "git-tag-cmp"}) {
		t.Fatalf("%+v: %v", target, err)
	}
	for _, file := range []string{"cask-binary.tmpl", "homebrew-binary.tmpl", "arch-binary.tmpl", "nix-binary.tmpl", "scoop-binary.tmpl", "winget-installer.tmpl", "chocolatey-binary/tools/chocolateyInstall.ps1.tmpl"} {
		raw, err := defaults.ReadFile("defaults/" + file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := render(string(raw), TemplateData{Target: target})
		if err != nil || !strings.Contains(string(got), "git-tag-inc") || !strings.Contains(string(got), "git-tag-cmp") {
			t.Fatalf("%s: %s %v", file, got, err)
		}
	}
	target = Target{Binary: "override"}
	if err := resolveBinaries(h, h.Project, &target); err != nil || target.Binary != "override" {
		t.Fatalf("%+v: %v", target, err)
	}
}

func TestGoReleaserLocalAndAmbiguity(t *testing.T) {
	local := fstest.MapFS{"goreleaser.yaml": {Data: []byte("project_name: podcastcdrmanager\nbuilds:\n  - binary: podcastcdrmanager\n")}}
	h, err := readGoReleaserHints(context.Background(), testSupplier{}, local, "owner/repo", "v1.0.0")
	if err != nil || h.Project != "podcastcdrmanager" {
		t.Fatalf("%+v: %v", h, err)
	}
	local[".goreleaser.yml"] = &fstest.MapFile{Data: []byte("project_name: conflicting")}
	if _, err := readGoReleaserHints(context.Background(), testSupplier{}, local, "owner/repo", "v1.0.0"); err == nil {
		t.Fatal("accepted ambiguous configurations")
	}
	h.Archives = []goReleaserArchive{{}, {}}
	var target Target
	if err := resolveBinaries(h, h.Project, &target); err == nil {
		t.Fatal("accepted ambiguous archive selection")
	}
}
