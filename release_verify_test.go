// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

const verifySHA = "1111111111111111111111111111111111111111"
const verifyTag = "v1.2.3"

type verifyFixture struct {
	source map[string][]byte
	assets map[string][]byte
}

func (s verifyFixture) Release(context.Context, string, string) (ReleaseInfo, error) {
	rel := ReleaseInfo{Tag: verifyTag, Draft: true, TargetCommitish: verifySHA}
	for n := range s.assets {
		rel.Assets = append(rel.Assets, Asset{Name: n})
	}
	return rel, nil
}
func (s verifyFixture) ResolveSourceRef(_ context.Context, _, ref string) (string, error) {
	switch ref {
	case verifySHA, verifyTag, "main":
		return verifySHA, nil
	case "different-branch":
		return strings.Repeat("2", 40), nil
	default:
		return "", fs.ErrNotExist
	}
}
func (s verifyFixture) ReleaseTagCommit(context.Context, string, string) (string, error) {
	return verifySHA, nil
}
func (s verifyFixture) ReadFile(_ context.Context, _, ref, n string) ([]byte, error) {
	if ref != verifySHA {
		return nil, fmt.Errorf("mutable lookup")
	}
	b, ok := s.source[n]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return b, nil
}
func (s verifyFixture) Download(_ context.Context, _, tag, n string, w io.Writer) error {
	if tag != verifyTag {
		return fmt.Errorf("wrong tag")
	}
	b, ok := s.assets[n]
	if !ok {
		return fs.ErrNotExist
	}
	_, err := w.Write(b)
	return err
}
func verifyJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func newVerifyFixture(t *testing.T, split bool) (verifyFixture, fstest.MapFS, fstest.MapFS) {
	s := verifyFixture{source: map[string][]byte{}, assets: map[string][]byte{}}
	evidence := fstest.MapFS{}
	plan := ReleaseVerification{IndexTargets: []string{"cask"}, Invocations: []ReleaseInvocation{
		{ID: "linux", Config: ".goreleaser-linux.yml", Project: "phonenumber", Checksum: "checksums.txt", RunnerOS: "linux", RequiredAssets: []string{"phonenumber_{version}_linux_amd64.tar.gz", "phonenumber_{version}_linux_arm64.tar.gz", "phonenumber_{version}_linux_armv6.tar.gz", "phonenumber_{version}_linux_armv7.tar.gz", "phonenumber_{version}_darwin_amd64.tar.gz", "phonenumber_{version}_darwin_arm64.tar.gz", "phonenumber_{version}_windows_amd64.zip", "phonenumber_{version}_windows_arm64.zip"}},
	}}
	if split {
		plan.Invocations = append(plan.Invocations, ReleaseInvocation{ID: "windows", Config: ".goreleaser-windows.yml", Project: "phonenumberwin", Checksum: "checksums-win.txt", RunnerOS: "windows", RequiredAssets: []string{"phonenumberwin_{version}_windows_amd64.zip"}})
	}
	for _, inv := range plan.Invocations {
		s.source[inv.Config] = []byte(fmt.Sprintf("project_name: %s\nchecksum:\n  name_template: %s\n", inv.Project, inv.Checksum))
		meta := map[string]any{"project_name": inv.Project, "tag": verifyTag, "version": "1.2.3", "commit": verifySHA, "runtime": map[string]string{"goos": inv.RunnerOS}}
		evidence[inv.ID+"/metadata.json"] = &fstest.MapFile{Data: verifyJSON(t, meta)}
		artifacts := []goReleaserArtifact{{Name: inv.Checksum, Type: "Checksum"}}
		var manifest strings.Builder
		for _, p := range inv.RequiredAssets {
			n := strings.ReplaceAll(p, "{version}", "1.2.3")
			s.assets[n] = []byte("artifact " + n)
			fmt.Fprintf(&manifest, "%s  %s\n", digest(s.assets[n]), n)
			artifacts = append(artifacts, goReleaserArtifact{Name: n, Type: "Archive"})
		}
		s.assets[inv.Checksum] = []byte(manifest.String())
		evidence[inv.ID+"/"+inv.Checksum] = &fstest.MapFile{Data: s.assets[inv.Checksum]}
		evidence[inv.ID+"/artifacts.json"] = &fstest.MapFile{Data: verifyJSON(t, artifacts)}
	}
	s.source["config.txtar"] = append([]byte("-- release-verification.json --\n"), verifyJSON(t, plan)...)
	s.assets["phonenumber-cask.rb"] = []byte("fixture cask")
	idx := Index{Version: 1, Repository: "owner/phonenumber", Tag: verifyTag, Files: []File{{Target: "cask", Asset: "phonenumber-cask.rb", Path: "Casks/phonenumber.rb", SHA256: digest(s.assets["phonenumber-cask.rb"])}}}
	s.assets[indexName] = verifyJSON(t, idx)
	return s, evidence, fstest.MapFS{indexName: {Data: s.assets[indexName]}}
}

func TestVerifySplitRelease(t *testing.T) {
	for _, tc := range []struct {
		name           string
		split, indexed bool
		mutate         func(*verifyFixture, fstest.MapFS, fstest.MapFS)
		wantErr        bool
	}{
		{"one invocation", false, false, nil, false},
		{"two invocations", true, false, nil, false},
		{"indexed candidate", true, true, nil, false},
		{"missing Windows invocation", true, false, func(_ *verifyFixture, e, _ fstest.MapFS) { delete(e, "windows/metadata.json") }, true},
		{"missing GUI asset", true, false, func(s *verifyFixture, _, _ fstest.MapFS) { delete(s.assets, "phonenumberwin_1.2.3_windows_amd64.zip") }, true},
		{"mismatched commit", true, false, func(_ *verifyFixture, e, _ fstest.MapFS) {
			p := "windows/metadata.json"
			e[p] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(string(e[p].Data), verifySHA, strings.Repeat("2", 40)))}
		}, true},
		{"changed archive", true, false, func(s *verifyFixture, _, _ fstest.MapFS) {
			s.assets["phonenumber_1.2.3_darwin_arm64.tar.gz"] = []byte("tamper")
		}, true},
		{"changed manifest", true, false, func(s *verifyFixture, _, _ fstest.MapFS) { s.assets["checksums-win.txt"] = []byte("tamper") }, true},
		{"unverified extra asset", true, false, func(s *verifyFixture, _, _ fstest.MapFS) { s.assets["stray.zip"] = []byte("extra") }, true},
		{"wrong draft index", true, true, func(s *verifyFixture, _, _ fstest.MapFS) {
			s.assets[indexName] = []byte(strings.ReplaceAll(string(s.assets[indexName]), verifyTag, "v2.0.0"))
		}, true},
		{"stale but internally consistent recipe", true, true, func(s *verifyFixture, _, _ fstest.MapFS) {
			s.assets["phonenumber-cask.rb"] = []byte("different")
			s.assets[indexName] = []byte(strings.ReplaceAll(string(s.assets[indexName]), digest([]byte("fixture cask")), digest([]byte("different"))))
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, e, c := newVerifyFixture(t, tc.split)
			if !tc.indexed {
				delete(s.assets, indexName)
				delete(s.assets, "phonenumber-cask.rb")
			}
			if tc.mutate != nil {
				tc.mutate(&s, e, c)
			}
			err := verifyRelease(context.Background(), s, e, c, "owner/phonenumber", "config.txtar", verifyTag, verifySHA, tc.indexed)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got %v, want error=%v", err, tc.wantErr)
			}
		})
	}
}

func TestVerifyReleaseSourceRef(t *testing.T) {
	for _, tc := range []struct {
		ref     string
		wantErr bool
	}{
		{"", false},
		{"main", false},
		{verifyTag, false},
		{verifySHA, false},
		{"different-branch", true},
		{"missing", true},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			s, e, c := newVerifyFixture(t, true)
			delete(s.assets, indexName)
			delete(s.assets, "phonenumber-cask.rb")
			err := verifyRelease(context.Background(), s, e, c, "owner/phonenumber", "config.txtar", verifyTag, tc.ref, false)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got %v, want error=%v", err, tc.wantErr)
			}
		})
	}
}

func TestVerifyGentooMetadataCompanion(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		metadata, corrupt, unpaired bool
	}{
		{"legacy", false, false, false},
		{"metadata paired", true, false, false},
		{"metadata digest mismatch", true, true, false},
		{"metadata unpaired", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, e, c := newVerifyFixture(t, false)
			delete(s.assets, "phonenumber-cask.rb")
			s.source["config.txtar"] = []byte(strings.ReplaceAll(string(s.source["config.txtar"]), `"cask"`, `"ebuild"`))
			const repo = "owner/phonenumber"
			recipe := File{Target: "ebuild", Asset: "phonenumber-bin-1.2.3.ebuild", Path: "media-gfx/phonenumber-bin/phonenumber-bin-1.2.3.ebuild"}
			s.assets[recipe.Asset] = []byte("fixture ebuild")
			recipe.SHA256 = digest(s.assets[recipe.Asset])
			idx := Index{Version: 1, Repository: repo, Tag: verifyTag, Files: []File{recipe}}
			if tc.metadata {
				m, body, err := gentooProducerMetadata(recipe, repo, nil)
				if err != nil {
					t.Fatal(err)
				}
				if tc.unpaired {
					m.Path = "media-gfx/unrelated/metadata.xml"
				}
				s.assets[m.Asset] = body
				if tc.corrupt {
					s.assets[m.Asset] = []byte("wrong")
				}
				idx.Files = append(idx.Files, m)
			}
			s.assets[indexName] = verifyJSON(t, idx)
			c[indexName] = &fstest.MapFile{Data: s.assets[indexName]}
			err := verifyRelease(context.Background(), s, e, c, repo, "config.txtar", verifyTag, verifySHA, true)
			if (err != nil) != (tc.corrupt || tc.unpaired) {
				t.Fatalf("verify: %v", err)
			}
		})
	}
}
