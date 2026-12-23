// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type sourceRefFixture struct {
	testSupplier
	tag string
	err error
}

func (s sourceRefFixture) ReleaseTagCommit(context.Context, string, string) (string, error) {
	return s.tag, s.err
}

func TestDraftSourceRef(t *testing.T) {
	sha := "1111111111111111111111111111111111111111"
	other := "2222222222222222222222222222222222222222"
	for _, tc := range []struct {
		name, explicit, target, tag string
		draft                       bool
		err                         error
		want                        string
	}{
		{"ordinary", "", "", "", false, nil, "v1.0.0"},
		{"untagged exact target", sha, sha, "", true, fs.ErrNotExist, sha},
		{"untagged branch", sha, "main", "", true, fs.ErrNotExist, ""},
		{"untagged mismatch", sha, other, "", true, fs.ErrNotExist, ""},
		{"tag exact", sha, "main", sha, true, nil, sha},
		{"tag mismatch", sha, sha, other, true, nil, ""},
		{"API failure", sha, sha, "", true, errors.New("network"), ""},
		{"mutable input", "main", "main", "", true, fs.ErrNotExist, ""},
		{"published override", sha, sha, sha, false, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := releaseSourceRef(context.Background(), sourceRefFixture{tag: tc.tag, err: tc.err}, "owner/repo", ReleaseInfo{Tag: "v1.0.0", Draft: tc.draft, TargetCommitish: tc.target}, tc.explicit)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q %v want %q", got, err, tc.want)
			}
		})
	}
}

type draftSourceFixture struct {
	gentooArchiveFixture
	commit string
	reads  []string
}

func (s *draftSourceFixture) ReleaseTagCommit(context.Context, string, string) (string, error) {
	return "", fs.ErrNotExist
}
func (s *draftSourceFixture) ReadFile(_ context.Context, _, ref, name string) ([]byte, error) {
	s.reads = append(s.reads, ref+":"+name)
	if ref != s.commit {
		return nil, fs.ErrNotExist
	}
	switch name {
	case "config.txtar":
		return []byte("-- config.json --\n{\"name\":\"app\",\"license\":\"MIT\",\"targets\":{\"cask\":{\"type\":\"binary\",\"archive-id\":\"app\"}}}\n"), nil
	case ".goreleaser.yml":
		return []byte("project_name: app\nbuilds:\n- id: app\n  binary: app\n  goos: [linux]\n  goarch: [amd64]\narchives:\n- id: app\n  ids: [app]\n"), nil
	default:
		return nil, fs.ErrNotExist
	}
}

func TestDraftSourceRelease(t *testing.T) {
	sha := "1111111111111111111111111111111111111111"
	rel := ReleaseInfo{Tag: "v1.2.3", Draft: true, TargetCommitish: sha, Assets: []Asset{{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/app.tar.gz"}}}
	s := &draftSourceFixture{gentooArchiveFixture: fixtureGentooSupplier(t, rel, "app", ""), commit: sha}
	local := fstest.MapFS{"config.txtar": {Data: []byte("-- config.json --\n{\"name\":\"app\",\"license\":\"MIT\",\"targets\":{\"cask\":{\"type\":\"binary\",\"archive-id\":\"app\"}}}\n")}}
	ctx := context.Background()
	if err := release(ctx, s, local, "owner/app", "config.txtar", rel.Tag, filepath.Join(t.TempDir(), "red"), false, ""); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("expected untagged archive discovery failure: %v", err)
	}
	s.reads = nil
	local["config.txtar"] = &fstest.MapFile{Data: []byte("invalid mutable checkout")}
	out := filepath.Join(t.TempDir(), "green")
	if err := release(ctx, s, local, "owner/app", "config.txtar", rel.Tag, out, false, "", sha); err != nil {
		t.Fatal(err)
	}
	if len(s.reads) == 0 {
		t.Fatal("no source reads")
	}
	for _, read := range s.reads {
		if !strings.HasPrefix(read, sha+":") {
			t.Fatalf("mutable source lookup %q", read)
		}
	}
	raw, err := os.ReadFile(filepath.Join(out, indexName))
	if err != nil {
		t.Fatal(err)
	}
	var idx Index
	if err = json.Unmarshal(raw, &idx); err != nil || idx.Tag != rel.Tag || idx.Repository != "owner/app" || len(idx.Files) == 0 {
		t.Fatalf("index %s: %v", raw, err)
	}
}
