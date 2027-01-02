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
	ref     string
	reads   int
	control []byte
	readErr error
}

func (s *maintainerTaggedSupplier) ReadFile(_ context.Context, _, ref, path string) ([]byte, error) {
	s.reads++
	s.ref = ref
	if path == "debian/control" && ref == "exact-ref" {
		if s.readErr != nil {
			return nil, s.readErr
		}
		if s.control != nil {
			return s.control, nil
		}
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
	if e != nil || got == nil || len(*got) != 1 || (*got)[0].Email != "alice@example.invalid" || supplier.reads != 0 {
		t.Fatal(got, e, supplier.ref)
	}
	// A lower-priority Debian declaration is not read after nFPM succeeds.
	c.GentooMetadata.MaintainerDiscovery.Sources = []string{"debian-control", "nfpm"}
	got, e = discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h)
	if e != nil || got == nil || (*got)[0].Email != "alice@example.invalid" || supplier.ref != "exact-ref" || supplier.reads != 1 {
		t.Fatal("Debian exact source ref was not selected", got, e, supplier.ref, supplier.reads)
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
	got, e = discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h)
	if e != nil || got == nil || (*got)[0].Email != "other@example.invalid" || supplier.reads != count {
		t.Fatal("ordered source should win without cross-source consensus", got, e)
	}
	// Multiple conflicting declarations inside the selected source still fail.
	original := h.NFPMS[1]
	h.NFPMS[1].PackageName = "app"
	h.NFPMS[1].Maintainer.Value = "Alice <alice@example.invalid>"
	if _, e := discoverGentooMaintainers(context.Background(), supplier, filesystem, "owner/app", "exact-ref", c, Target{}, h); e == nil || !strings.Contains(e.Error(), "conflicting") {
		t.Fatal("within-source conflict", e)
	}
	h.NFPMS[1] = original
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

func TestManualMaintainerSourceOrder(t *testing.T) {
	manual := []GentooMaintainer{{Type: "person", Name: "Manual", Email: "manual@example.invalid"}}
	empty := []GentooMaintainer{}
	const validNFPM = "project_name: app\nnfpms:\n- package_name: app\n  maintainer: NFPM <nfpm@example.invalid>\n"
	const absentNFPM = "project_name: app\nnfpms:\n- package_name: app\n"
	const badNFPM = "project_name: app\nnfpms:\n- package_name: app\n  maintainer: '{{ .Env.EMAIL }}'\n"
	const dynamicNFPM = "project_name: app\nnfpms:\n- package_name: app\n  overrides:\n    deb:\n      maintainer: Dynamic <dynamic@example.invalid>\n"
	for _, tc := range []struct {
		name    string
		sources []string
		manual  *[]GentooMaintainer
		nfpm    string
		debian  []byte
		want    string
		wantErr string
		reads   int
	}{
		{"implicit manual first", []string{"nfpm", "debian-control"}, &manual, validNFPM, nil, "manual@example.invalid", "", 0},
		{"explicit manual first", []string{"manual", "nfpm"}, &manual, badNFPM, nil, "manual@example.invalid", "", 0},
		{"manual fallback", []string{"nfpm", "manual", "debian-control"}, &manual, absentNFPM, nil, "manual@example.invalid", "", 0},
		{"NFPM overrides manual", []string{"nfpm", "manual", "debian-control"}, &manual, validNFPM, nil, "nfpm@example.invalid", "", 0},
		{"empty manual terminates", []string{"nfpm", "manual", "debian-control"}, &empty, absentNFPM, nil, "empty", "", 0},
		{"empty manual can be overridden", []string{"nfpm", "manual"}, &empty, validNFPM, nil, "nfpm@example.invalid", "", 0},
		{"nil manual falls through", []string{"manual", "nfpm"}, nil, validNFPM, nil, "nfpm@example.invalid", "", 0},
		{"Debian before NFPM", []string{"debian-control", "nfpm", "manual"}, &manual, validNFPM, nil, "alice@example.invalid", "", 1},
		{"absent Debian falls back", []string{"debian-control", "manual"}, &manual, validNFPM, []byte("Source: other\nMaintainer: Other <other@example.invalid>\n"), "manual@example.invalid", "", 1},
		{"empty discovered contact fails closed", []string{"debian-control", "manual"}, &manual, validNFPM, []byte("Source: app\nMaintainer:\n"), "", "literal", 1},
		{"duplicate Debian field fails closed", []string{"debian-control", "manual"}, &manual, validNFPM, []byte("Source: app\nMaintainer: Alice <alice@example.invalid>\nMaintainer: Bob <bob@example.invalid>\n"), "", "ambiguous", 1},
		{"malformed chosen NFPM cannot fall back", []string{"nfpm", "manual"}, &manual, badNFPM, nil, "", "nonliteral", 0},
		{"dynamic overrides not absent", []string{"nfpm", "manual"}, &manual, dynamicNFPM, nil, "", "overrides", 0},
		{"disable still allows manual", []string{}, &manual, badNFPM, nil, "manual@example.invalid", "", 0},
		{"disable without manual omits companion", []string{}, nil, badNFPM, nil, "absent", "", 0},
		{"manual only absent fails when selected", []string{"manual"}, nil, "", nil, "", "no maintainer", 0},
		{"all selected sources absent fails", []string{"nfpm", "manual"}, nil, absentNFPM, nil, "", "no maintainer", 0},
		{"duplicate manual rejected", []string{"manual", "manual"}, &manual, validNFPM, nil, "", "repeated", 0},
		{"unknown source rejected", []string{"not-a-source"}, &manual, validNFPM, nil, "", "invalid", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h goReleaserHints
			if err := yaml.Unmarshal([]byte(tc.nfpm), &h); err != nil {
				t.Fatal(err)
			}
			c := Config{Name: "app", GentooMetadata: &GentooMetadataConfig{Maintainers: tc.manual, MaintainerDiscovery: &GentooMaintainerDiscovery{Sources: tc.sources, Type: "person"}}}
			supplier := &maintainerTaggedSupplier{control: tc.debian}
			got, err := discoverGentooMaintainers(context.Background(), supplier, fstest.MapFS{}, "owner/app", "exact-ref", c, Target{}, h)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error=%v want %s", err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				actual := "absent"
				if got != nil {
					actual = "empty"
					if len(*got) != 0 {
						actual = (*got)[0].Email
					}
				}
				if actual != tc.want {
					t.Fatalf("contact=%s want %s", actual, tc.want)
				}
			}
			if supplier.reads != tc.reads {
				t.Fatalf("source reads=%d want %d", supplier.reads, tc.reads)
			}
		})
	}
	// Manual contacts carry their individual explicit types; a manual-only
	// policy does not need a redundant discovery type.
	var config Config
	if err := json.Unmarshal([]byte(`{"name":"app","gentoo-metadata":{"maintainers":[{"type":"project","email":"team@example.invalid"}],"maintainer-discovery":{"sources":["manual"]}}}`), &config); err != nil {
		t.Fatal(err)
	}
	if err := config.GentooMetadata.validateProducer(); err != nil {
		t.Fatal(err)
	}
	got, err := discoverGentooMaintainers(context.Background(), &maintainerTaggedSupplier{}, fstest.MapFS{}, "owner/app", "exact-ref", config, Target{}, goReleaserHints{})
	if err != nil || got == nil || (*got)[0].Type != "project" {
		t.Fatal(got, err)
	}
	if err := (&GentooMaintainerDiscovery{Sources: []string{"manual", "nfpm"}}).validate(); err == nil {
		t.Fatal("missing type for discovery accepted")
	}
}

func TestMaintainerOrderProducerCompanion(t *testing.T) {
	fixture, err := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if err != nil {
		t.Fatal(err)
	}
	const manual = `[{"type":"person","name":"Manual","email":"manual@example.invalid"}]`
	const target = `[{"type":"person","name":"Target","email":"target@example.invalid"}]`
	const nfpm = "project_name: app\nnfpms:\n- package_name: app\n  maintainer: Found <found@example.invalid>\n"
	for _, tc := range []struct {
		name, common, targetMetadata, hints, want string
	}{
		{"default manual", `{"maintainers":` + manual + `,"maintainer-discovery":{"sources":["nfpm"],"type":"project"}}`, "", nfpm, "manual@example.invalid"},
		{"manual late", `{"maintainers":` + manual + `,"maintainer-discovery":{"sources":["nfpm","manual"],"type":"project"}}`, "", nfpm, "found@example.invalid"},
		{"manual late when absent", `{"maintainers":` + manual + `,"maintainer-discovery":{"sources":["nfpm","manual"],"type":"project"}}`, "", "project_name: app\n", "manual@example.invalid"},
		{"target overwrites inherited order", `{"maintainers":` + manual + `,"maintainer-discovery":{"sources":["nfpm","manual"],"type":"project"}}`, `{"maintainers":` + target + `,"maintainer-discovery":{"sources":["manual","nfpm"],"type":"project"}}`, nfpm, "target@example.invalid"},
		{"target inherits common discovery order", `{"maintainers":` + manual + `,"maintainer-discovery":{"sources":["nfpm","manual"],"type":"project"}}`, `{"maintainers":` + target + `}`, nfpm, "found@example.invalid"},
		{"null target manual inherits common", `{"maintainers":` + manual + `}`, `{"maintainers":null}`, nfpm, "manual@example.invalid"},
		{"selected empty manual companion", `{"maintainers":` + manual + `,"maintainer-discovery":{"sources":["nfpm","manual"],"type":"project"}}`, `{"maintainers":[],"maintainer-discovery":{"sources":["manual","nfpm"],"type":"project"}}`, nfpm, "<!-- maintainer-needed -->"},
		{"disable and absent manual", `{"maintainers":null,"maintainer-discovery":{"sources":["nfpm"],"type":"project"}}`, `{"maintainer-discovery":{"sources":[]}}`, nfpm, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			targetConfig := `{"category":"app-misc"`
			if tc.targetMetadata != "" {
				targetConfig += `,"gentoo-metadata":` + tc.targetMetadata
			}
			targetConfig += "}"
			conf := "-- config.json --\n" + `{"name":"app","license":"MIT","gentoo-metadata":` + tc.common + `,"targets":{"ebuild-source":` + targetConfig + `}}` + "\n-- ebuild-source/ebuild.tmpl --\n" + string(fixture["producer/ebuild-source/ebuild.tmpl"])
			fsys := fstest.MapFS{"config": {Data: []byte(conf)}, ".goreleaser.yml": {Data: []byte(tc.hints)}}
			out := filepath.Join(t.TempDir(), "out")
			if err := release(context.Background(), fixtureGentooSupplier(t, ReleaseInfo{Tag: "v1.2.3"}, "app", ""), fsys, "owner/app", "config", "v1.2.3", out, false, ""); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(out, indexName))
			if err != nil {
				t.Fatal(err)
			}
			var idx Index
			if err = json.Unmarshal(raw, &idx); err != nil {
				t.Fatal(err)
			}
			companions, err := gentooMetadataFiles(idx)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(companions) != 0 || len(idx.Files) != 1 {
					t.Fatalf("unexpected metadata companion: %+v", idx)
				}
				return
			}
			if len(companions) != 1 || len(idx.Files) != 2 {
				t.Fatalf("unexpected metadata companion: %+v", idx)
			}
			for _, f := range companions {
				data, err := os.ReadFile(filepath.Join(out, f.Asset))
				if err != nil || digest(data) != f.SHA256 || !strings.Contains(string(data), tc.want) {
					t.Fatalf("incorrect indexed metadata: %s (%v)", data, err)
				}
			}
		})
	}
}

func TestMaintainerDiscoverySourceReadFailure(t *testing.T) {
	manual := []GentooMaintainer{{Type: "person", Email: "manual@example.invalid"}}
	c := Config{Name: "app", GentooMetadata: &GentooMetadataConfig{Maintainers: &manual, MaintainerDiscovery: &GentooMaintainerDiscovery{Sources: []string{"debian-control", "manual"}, Type: "person"}}}
	for _, tc := range []struct {
		err     error
		wantErr bool
	}{{fs.ErrNotExist, false}, {fs.ErrPermission, true}} {
		s := &maintainerTaggedSupplier{readErr: tc.err}
		got, err := discoverGentooMaintainers(context.Background(), s, fstest.MapFS{}, "owner/app", "exact-ref", c, Target{}, goReleaserHints{})
		if tc.wantErr {
			if err == nil || !strings.Contains(err.Error(), "debian/control at exact-ref") || got != nil {
				t.Fatal(got, err)
			}
		} else if err != nil || got == nil || (*got)[0].Email != "manual@example.invalid" {
			t.Fatal(got, err)
		}
	}
}

func TestMaintainerOrderMalformedDoesNotPublishIndex(t *testing.T) {
	fixture, err := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if err != nil {
		t.Fatal(err)
	}
	config := `-- config.json --
{"name":"app","license":"MIT","gentoo-metadata":{"maintainers":[{"type":"person","email":"manual@example.invalid"}],"maintainer-discovery":{"sources":["nfpm","manual"],"type":"person"}},"targets":{"ebuild-source":{"category":"app-misc"}}}
-- ebuild-source/ebuild.tmpl --
` + string(fixture["producer/ebuild-source/ebuild.tmpl"])
	fsys := fstest.MapFS{"config": {Data: []byte(config)}, ".goreleaser.yml": {Data: []byte("project_name: app\nnfpms:\n- package_name: app\n  maintainer: Robot <noreply@example.invalid>\n")}}
	out := filepath.Join(t.TempDir(), "out")
	if err := release(context.Background(), fixtureGentooSupplier(t, ReleaseInfo{Tag: "v1.2.3"}, "app", ""), fsys, "owner/app", "config", "v1.2.3", out, false, ""); err == nil || !strings.Contains(err.Error(), "noreply") {
		t.Fatal("malformed chosen source did not fail", err)
	}
	if _, err := os.Stat(filepath.Join(out, indexName)); !os.IsNotExist(err) {
		t.Fatalf("producer index exists on failed resolution: %v", err)
	}
}

func TestGoReleaserIndependentMaintainerFiles(t *testing.T) {
	const first = "project_name: tool\nnfpms:\n- package_name: selected\n  maintainer: Alice <alice@example.invalid>\n"
	const other = "project_name: tool\nnfpms:\n- package_name: selected\n  maintainer: Bob <bob@example.invalid>\n"
	const empty = "project_name: tool\n"
	const manual = "manual@example.invalid"
	fixture, err := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, sources, files, first, second, want, wantErr string
	}{
		{"explicit same contacts", `["goreleaser","manual"]`, `["packaging/release.yaml","packaging/other.yml"]`, first, first, "alice@example.invalid", ""},
		{"different contacts fail", `["goreleaser","manual"]`, `["packaging/release.yaml","packaging/other.yml"]`, first, other, "", "conflicting"},
		{"selected file missing", `["goreleaser","manual"]`, `["packaging/absent.yaml"]`, first, other, manual, ""},
		{"first valid stops lower source", `["manual","goreleaser"]`, `["packaging/release.yaml"]`, "not: [valid", other, manual, ""},
		{"malformed selected cannot fall through", `["goreleaser","manual"]`, `["packaging/release.yaml"]`, "not: [valid", other, "", "parse GoReleaser"},
		{"matching package absent", `["goreleaser","manual"]`, `["packaging/release.yaml"]`, empty, other, manual, ""},
		{"implicit manual first", `["goreleaser"]`, `["packaging/release.yaml"]`, first, other, manual, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "-- config.json --\n" + `{
  "name": "tool",
  "license": "MIT",
  "gentoo-metadata": {
    "maintainers": [
      {"type":"person","name":"Manual","email":"manual@example.invalid"}
    ],
    "maintainer-discovery": {
      "sources": ` + tc.sources + `,
      "type": "person",
      "goreleaser": {
        "files": ` + tc.files + `,
        "package": "selected"
      }
    }
  },
  "targets": {"ebuild-source":{"category":"app-misc"}}
}
` + "-- ebuild-source/ebuild.tmpl --\n" + string(fixture["producer/ebuild-source/ebuild.tmpl"])
			fsys := fstest.MapFS{
				"config":                 {Data: []byte(config)},
				"packaging/release.yaml": {Data: []byte(tc.first)},
				"packaging/other.yml":    {Data: []byte(tc.second)},
				// Two ordinary defaults must not intercept this explicit source-only selection.
				".goreleaser.yaml": {Data: []byte(first)},
				".goreleaser.yml":  {Data: []byte(other)},
			}
			out := filepath.Join(t.TempDir(), "out")
			err := release(context.Background(), fixtureGentooSupplier(t, ReleaseInfo{Tag: "v1.2.3"}, "tool", ""), fsys, "owner/tool", "config", "v1.2.3", out, false, "")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v want %s", err, tc.wantErr)
				}
				if _, err := os.Stat(filepath.Join(out, indexName)); !os.IsNotExist(err) {
					t.Fatal("failed source generated a completed index")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, indexName))
			if err != nil {
				t.Fatal(err)
			}
			var idx Index
			if err = json.Unmarshal(data, &idx); err != nil {
				t.Fatal(err)
			}
			files, err := gentooMetadataFiles(idx)
			if err != nil || len(files) != 1 {
				t.Fatalf("metadata files %v %v", files, err)
			}
			for _, f := range files {
				data, err := os.ReadFile(filepath.Join(out, f.Asset))
				if err != nil || digest(data) != f.SHA256 || !strings.Contains(string(data), tc.want) {
					t.Fatalf("wrong indexed sidecar: %s %v", data, err)
				}
			}
		})
	}
	for _, bad := range []string{"../release.yml", "https://example.invalid/release.yml", "packaging/../release.yml", "/release.yml", "packaging\\release.yml", "packaging/%2e%2e/release.yml", "release.txt"} {
		d := GentooMaintainerDiscovery{Sources: []string{"goreleaser"}, Type: "person", GoReleaser: &GentooGoReleaserDiscovery{Files: []string{bad}}}
		if d.validate() == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, tc := range []GentooMaintainerDiscovery{
		{Sources: []string{"goreleaser", "nfpm"}, Type: "person"},
		{Sources: []string{"goreleaser"}, Type: "person", GoReleaser: &GentooGoReleaserDiscovery{Files: []string{}}},
		{Sources: []string{"goreleaser"}, Type: "person", GoReleaser: &GentooGoReleaserDiscovery{Files: []string{"a.yml", "a.yml"}}},
		{Sources: []string{"manual"}, GoReleaser: &GentooGoReleaserDiscovery{}},
	} {
		if tc.validate() == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestGoReleaserDefaultMaintainerFile(t *testing.T) {
	fsys := fstest.MapFS{".goreleaser.yml": {Data: []byte("project_name: app\nnfpms:\n- maintainer: Alice <alice@example.invalid>\n")}}
	rows, err := discoverGoReleaserContacts(context.Background(), testSupplier{}, fsys, "owner/app", "v1.2.3", "app", nil)
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].raw, "alice@example.invalid") {
		t.Fatal(rows, err)
	}
	fsys[".goreleaser.yaml"] = fsys[".goreleaser.yml"]
	if _, err = discoverGoReleaserContacts(context.Background(), testSupplier{}, fsys, "owner/app", "v1.2.3", "app", nil); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err = os.WriteFile(filepath.Join(root, "actual.yml"), []byte("project_name: app"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("actual.yml", filepath.Join(root, ".goreleaser.yml")); err != nil {
		t.Fatal(err)
	}
	if _, err = discoverGoReleaserContacts(context.Background(), testSupplier{}, os.DirFS(root), "owner/app", "v1.2.3", "app", nil); err == nil || !strings.Contains(err.Error(), "regular") {
		t.Fatal(err)
	}
}

func TestGoReleaserMaintainerHintsOnlyForSelectedSourceTargets(t *testing.T) {
	c := Config{Name: "app", GentooMetadata: &GentooMetadataConfig{MaintainerDiscovery: &GentooMaintainerDiscovery{Sources: []string{"goreleaser"}, Type: "person", GoReleaser: &GentooGoReleaserDiscovery{Files: []string{"packaging/app.yml"}}}}, Targets: map[string]Target{"ebuild-source": {}, "ebuild-binary": {}, "scoop": {}}}
	for _, tc := range []struct {
		targets string
		want    bool
	}{
		{"", false}, {"ebuild-source", true}, {"ebuild-source, scoop", false}, {"ebuild-binary", false}, {"ebuild-source,ebuild-binary", false}, {",", false},
	} {
		if got := usesOnlySourceMaintainerHints(c, tc.targets); got != tc.want {
			t.Fatalf("targets %q: %v want %v", tc.targets, got, tc.want)
		}
	}
}
