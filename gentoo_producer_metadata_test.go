// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func TestGentooProducerMetadataTXTAR(t *testing.T) {
	ctx := context.Background()
	fixture, err := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if err != nil {
		t.Fatal(err)
	}
	const repo = "owner/app"
	const pkg = "app-misc/app"
	policy, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": fixture["receiver/gentoo-metadata.json"]})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, common, target, want string
		companion                  bool
	}{
		{"common named", string(fixture["producer/config.json"]), "", "first-party@example.invalid", true},
		{"target null inherits", string(fixture["producer/config.json"]), `{"gentoo-maintainers":null}`, "first-party@example.invalid", true},
		{"target empty", string(fixture["producer/config.json"]), `{"gentoo-maintainers":[]}`, "maintainer-needed", true},
		{"target named", string(fixture["producer/config.json"]), `{"gentoo-maintainers":[{"type":"project","email":"third-party@example.invalid"}]}`, "third-party@example.invalid", true},
		{"legacy omitted", `{"name":"app","license":"MIT","targets":{"ebuild-source":{"category":"app-misc"}}}`, "", "legacy@example.invalid", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "-- config.json --\n" + tc.common + "\n-- ebuild-source/ebuild.tmpl --\n" + string(fixture["producer/ebuild-source/ebuild.tmpl"])
			if tc.target != "" {
				config += "\n-- ebuild-source-config.json --\n" + tc.target + "\n"
			}
			out := filepath.Join(t.TempDir(), "producer")
			supplier := fixtureGentooSupplier(t, ReleaseInfo{Tag: "v1.2.3"}, "app", "")
			if err := release(ctx, supplier, fstest.MapFS{"config": {Data: []byte(config)}}, repo, "config", "v1.2.3", out, false, ""); err != nil {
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
			companions, err := gentooMetadataFiles(idx)
			if err != nil {
				t.Fatal(err)
			}
			if (len(companions) == 1) != tc.companion {
				t.Fatalf("companion entries %+v", idx)
			}
			if idx.Version != 1 || len(idx.Files) != 1+len(companions) {
				t.Fatalf("bad index %+v", idx)
			}
			f := receiverFixture{release: ReleaseInfo{Tag: idx.Tag, Assets: []Asset{{Name: indexName}}}, assets: map[string][]byte{indexName: raw}}
			for _, file := range idx.Files {
				content, err := os.ReadFile(filepath.Join(out, file.Asset))
				if err != nil {
					t.Fatal(err)
				}
				if digest(content) != file.SHA256 {
					t.Fatalf("wrong checksum %s", file.Asset)
				}
				f.assets[file.Asset] = content
				f.release.Assets = append(f.release.Assets, Asset{Name: file.Asset})
			}
			fetcher := receiverFetcher(func(url string, hashes []string) (*g2.Checksums, error) {
				record, err := hashGentooLocalFile(strings.NewReader(url), "DIST", path.Base(url), hashes)
				if err != nil {
					return nil, err
				}
				cs := &g2.Checksums{Size: record.Size, Hashes: map[string]string{}}
				for _, h := range record.Hashes {
					cs.Hashes[h.Type] = h.Value
				}
				return cs, nil
			})
			stage := func(base fstest.MapFS, supplier receiverFixture, wantErr bool) string {
				t.Helper()
				base["metadata/layout.conf"] = &fstest.MapFile{Data: fixture["base/metadata/layout.conf"]}
				dst := filepath.Join(t.TempDir(), "receiver")
				err := pullGentoo(ctx, supplier, base, []string{repo}, dst, fetcher, nil, policy)
				if (err != nil) != wantErr {
					t.Fatalf("pull = %v, wantErr %v", err, wantErr)
				}
				if wantErr {
					assertNoReceiverFiles(t, os.DirFS(dst))
					return ""
				}
				files := os.DirFS(dst)
				manifest := mustReadReceiverFile(t, files, pkg+"/Manifest")
				if !strings.Contains(manifest, "MISC metadata.xml ") {
					t.Fatalf("missing metadata manifest: %s", manifest)
				}
				return mustReadReceiverFile(t, files, pkg+"/metadata.xml")
			}
			got := stage(fstest.MapFS{}, f, false)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("unexpected metadata: %s", got)
			}
			if tc.companion {
				m := companions[pkg]
				if got != string(f.assets[m.Asset]) {
					t.Fatal("receiver rewrote producer bytes")
				}
				if tc.name == "common named" && !bytes.Equal([]byte(got), fixture["expected/metadata.xml"]) {
					t.Fatalf("whole native XML differs:\n%s", got)
				}
				if strings.Contains(got, "legacy@example.invalid") {
					t.Fatal("fallback overrode producer")
				}
				old := `<pkgmetadata><!-- human --><upstream><remote-id type="github">owner/app</remote-id></upstream></pkgmetadata>`
				if got := stage(fstest.MapFS{pkg + "/metadata.xml": {Mode: 0644, Data: []byte(old)}}, f, false); got != old {
					t.Fatal("human bytes changed")
				}
				after := strings.ReplaceAll(old, "human", "reviewed")
				if got := stage(fstest.MapFS{pkg + "/metadata.xml": {Mode: 0644, Data: []byte(old)}, "metadata/pull-packager/" + pkg + "/before.xml": {Mode: 0644, Data: []byte(old)}, "metadata/pull-packager/" + pkg + "/after.xml": {Mode: 0644, Data: []byte(after)}}, f, false); got != after {
					t.Fatal("exact reviewed replacement not selected")
				}
				if got := stage(fstest.MapFS{"metadata/pull-packager/" + pkg + "/after.xml": {Data: []byte(after)}}, f, false); got != after {
					t.Fatal("local override not selected")
				}
				original := f.assets[m.Asset]
				f.assets[m.Asset] = append(bytes.Clone(original), ' ')
				stage(fstest.MapFS{}, f, true)
				f.assets[m.Asset] = []byte(strings.ReplaceAll(string(original), "www.gentoo.org", "untrusted.example.invalid"))
				bad := m
				bad.SHA256 = digest(f.assets[m.Asset])
				badIndex := idx
				badIndex.Files = append([]File(nil), idx.Files...)
				for i := range badIndex.Files {
					if badIndex.Files[i].Asset == m.Asset {
						badIndex.Files[i] = bad
					}
				}
				f.assets[indexName] = verifyJSON(t, badIndex)
				stage(fstest.MapFS{}, f, true)
				f.assets[m.Asset] = original
				f.assets[indexName] = verifyJSON(t, Index{Version: idx.Version, Repository: idx.Repository, Tag: idx.Tag, Files: append(idx.Files, m)})
				stage(fstest.MapFS{}, f, true)
			}
		})
	}
	if got := policy.fallback("app-misc/app", "third-party/app"); got != nil {
		t.Fatal("fallback leaked across repositories")
	}
	if got := policy.fallback("app-misc/app-bin", repo); got == nil || len(got) != 0 {
		t.Fatal("package empty did not override repository fallback")
	}
}

func TestGentooProducerMetadataValidation(t *testing.T) {
	const repo = "owner/app"
	const pkg = "app-misc/app"
	contact := GentooMaintainer{Type: "person", Email: "contact@example.invalid"}
	for _, tc := range []struct {
		contacts []GentooMaintainer
		wantErr  bool
	}{
		{nil, false}, {[]GentooMaintainer{contact}, false}, {[]GentooMaintainer{contact, contact}, true}, {[]GentooMaintainer{{Type: "person", Email: "bad"}}, true},
	} {
		_, err := generatedGentooMetadata(pkg, repo, tc.contacts)
		if (err != nil) != tc.wantErr {
			t.Fatalf("contacts %+v: %v", tc.contacts, err)
		}
	}
	body, err := generatedGentooMetadata(pkg, repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{
		strings.ReplaceAll(string(body), "owner/app", "other/app"),
		strings.ReplaceAll(string(body), "<!-- maintainer-needed -->", ""),
		strings.ReplaceAll(string(body), "<!-- maintainer-needed -->", "<longdescription>maintainer-needed</longdescription>"),
		string(body) + "<pkgmetadata/>",
		string(body) + "unexpected trailing text",
		strings.ReplaceAll(string(body), "www.gentoo.org", "untrusted.example.invalid"),
		strings.ReplaceAll(string(body), `SYSTEM "https://www.gentoo.org/dtd/metadata.dtd"`, `[<!ENTITY external SYSTEM "https://untrusted.example.invalid/secret">]`),
		strings.ReplaceAll(string(body), `SYSTEM "https://www.gentoo.org/dtd/metadata.dtd"`, `SYSTEM "https://www.gentoo.org/dtd/metadata.dtd" [<!ENTITY internal "content">]`),
		strings.ReplaceAll(string(body), "<pkgmetadata>", `<pkgmetadata><?xml-stylesheet href="https://untrusted.example.invalid/sheet"?>`),
	} {
		if err := validateProducerGentooMetadata([]byte(broken), repo); err == nil {
			t.Fatalf("accepted %s", broken)
		}
	}
	for _, valid := range []string{
		string(body),
		strings.ReplaceAll(string(body), `"https://www.gentoo.org/dtd/metadata.dtd"`, `'http://www.gentoo.org/dtd/metadata.dtd'`),
		strings.ReplaceAll(string(body), `<!DOCTYPE pkgmetadata SYSTEM "https://www.gentoo.org/dtd/metadata.dtd">`+"\n", ""),
	} {
		if err := validateProducerGentooMetadata([]byte(valid), repo); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGentooMetadataIndexPairing(t *testing.T) {
	recipe := File{Target: "ebuild", Asset: "app-1.0.ebuild", Path: "app-misc/app/app-1.0.ebuild"}
	metadata, _, err := gentooProducerMetadata(recipe, "owner/app", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, files := range [][]File{{metadata}, {recipe, metadata, metadata}, {recipe, metadata, {Target: "cask", Asset: metadata.Asset, Path: "Casks/foo.rb"}}, {recipe, {Target: gentooMetadataTarget, Asset: metadata.Asset, Path: "app-misc/other/metadata.xml"}}} {
		if _, err := gentooMetadataFiles(Index{Files: files}); err == nil {
			t.Fatalf("accepted %+v", files)
		}
	}
	if _, err := gentooMetadataFiles(Index{Files: []File{recipe, metadata}}); err != nil {
		t.Fatal(err)
	}
}

func TestGentooMetadataIndependentPullRejected(t *testing.T) {
	err := pull(context.Background(), receiverFixture{}, fstest.MapFS{}, "missing", gentooMetadataTarget, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "not an independent receiver target") {
		t.Fatalf("got %v", err)
	}
}

func TestGentooMaintainerConfigRejected(t *testing.T) {
	for _, contacts := range []string{
		`[{"type":"person","email":"bad"}]`,
		`[{"type":"person","email":"a@example.invalid"},{"type":"project","email":"A@example.invalid"}]`,
		`[{"type":"person","email":"a@example.invalid","unexpected":true}]`,
	} {
		_, err := readConfig(map[string][]byte{"config.json": []byte(`{"gentoo-maintainers":` + contacts + `}`)})
		if err == nil {
			t.Fatalf("accepted %s", contacts)
		}
	}
}
