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

	"gopkg.in/yaml.v3"
)

type maintainerTaggedSupplier struct {
	testSupplier
	ref   string
	reads int
}

func (s *maintainerTaggedSupplier) ReadFile(_ context.Context, _, ref, path string) ([]byte, error) {
	s.reads++
	s.ref = ref
	if path == "debian/control" && ref == "exact-ref" {
		return []byte("Source: app\nMaintainer: Alice <alice@example.invalid>\n\nPackage: app\n"), nil
	}
	return nil, fs.ErrNotExist
}

func TestMaintainerDiscoveryPrecedenceAndScope(t *testing.T) {
	var c Config
	if e := json.Unmarshal([]byte(`{"name":"app","gentoo-metadata":{"maintainer-discovery":{"sources":["nfpm","debian-control"],"type":"person"}}}`), &c); e != nil {
		t.Fatal(e)
	}
	var h goReleaserHints
	if e := yaml.Unmarshal([]byte("project_name: app\nnfpms:\n- package_name: app\n  maintainer: Alice <alice@example.invalid>\n- package_name: other\n  maintainer: Other <other@example.invalid>\n"), &h); e != nil {
		t.Fatal(e)
	}
	supplier := &maintainerTaggedSupplier{}
	filesystem := fstest.MapFS{"debian/control": {Data: []byte("Source: app\nMaintainer: Wrong <wrong@example.invalid>")}}
	got, e := discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h)
	if e != nil || got == nil || len(*got) != 1 || (*got)[0].Email != "alice@example.invalid" || supplier.ref != "exact-ref" {
		t.Fatal(got, e, supplier.ref)
	}
	count := supplier.reads
	empty := []GentooMaintainer{}
	got, e = discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{GentooMetadata: &GentooMetadataConfig{Maintainers: &empty}}, h)
	if e != nil || got == nil || len(*got) != 0 || supplier.reads != count {
		t.Fatal("explicit empty did not win", e)
	}
	got, e = discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{GentooMetadata: &GentooMetadataConfig{MaintainerDiscovery: &GentooMaintainerDiscovery{Sources: []string{}}}}, h)
	if e != nil || got != nil || supplier.reads != count {
		t.Fatal("explicit disable", got, e)
	}
	c.GentooMetadata.MaintainerDiscovery.Sources = []string{"nfpm"}
	h.NFPMS[0].Maintainer.Value = "Other <other@example.invalid>"
	got, e = discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h)
	if e != nil || got == nil || (*got)[0].Email != "other@example.invalid" {
		t.Fatal(got, e)
	}
	c.GentooMetadata.MaintainerDiscovery.Sources = []string{"nfpm", "debian-control"}
	if _, e := discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h); e == nil || !strings.Contains(e.Error(), "conflicting") {
		t.Fatal("conflict", e)
	}
	c.GentooMetadata.MaintainerDiscovery.Sources = []string{"nfpm"}
	for _, raw := range []string{"{{ .Env.CONTACT }}", "Robot <noreply@example.invalid>", "alice@example.invalid"} {
		h.NFPMS[0].Maintainer.Value = raw
		if _, e := discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h); e == nil {
			t.Fatal("accepted", raw)
		}
	}
	if e := c.GentooMetadata.validateReceiver(); e == nil {
		t.Fatal("receiver accepted producer discovery")
	}
}

func TestMaintainerDiscoverySidecar(t *testing.T) {
	fixture, e := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if e != nil {
		t.Fatal(e)
	}
	config := `-- config.json --
{"name":"app","license":"MIT","targets":{"ebuild-source":{"category":"app-misc","gentoo-metadata":{"maintainer-discovery":{"sources":["nfpm"],"type":"project"}}}}}
-- ebuild-source/ebuild.tmpl --
` + string(fixture["producer/ebuild-source/ebuild.tmpl"])
	fsys := fstest.MapFS{"config": {Data: []byte(config)}, ".goreleaser.yml": {Data: []byte("project_name: app\nnfpms:\n- package_name: app\n  maintainer: Team <team@example.invalid>\n")}}
	out := filepath.Join(t.TempDir(), "out")
	if e := release(context.Background(), fixtureGentooSupplier(t, ReleaseInfo{Tag: "v1.2.3"}, "app", ""), fsys, "owner/app", "config", "v1.2.3", out, false, ""); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(out, indexName))
	if e != nil {
		t.Fatal(e)
	}
	var idx Index
	if e = json.Unmarshal(raw, &idx); e != nil {
		t.Fatal(e)
	}
	companions, e := gentooMetadataFiles(idx)
	if e != nil || len(companions) != 1 {
		t.Fatal(companions, e)
	}
	for _, f := range companions {
		data, e := os.ReadFile(filepath.Join(out, f.Asset))
		if e != nil || digest(data) != f.SHA256 || !strings.Contains(string(data), "team@example.invalid") || !strings.Contains(string(data), `type="project"`) {
			t.Fatal(string(data), e)
		}
	}
	// A binary paragraph with an unrelated maintainer cannot stand in for a source.
	rows, e := discoverDebian([]byte("Source: other\nMaintainer: Other <other@example.invalid>\n\nPackage: app\nMaintainer: Wrong <wrong@example.invalid>\n"), "app")
	if e != nil || len(rows) != 0 {
		t.Fatal(rows, e)
	}
}
