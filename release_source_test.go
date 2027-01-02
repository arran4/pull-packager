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
	tag, commit    string
	tagErr, refErr error
	resolved       []string
}

func (s *sourceRefFixture) ResolveSourceRef(_ context.Context, _, ref string) (string, error) {
	s.resolved = append(s.resolved, ref)
	return s.commit, s.refErr
}

func (s *sourceRefFixture) ReleaseTagCommit(context.Context, string, string) (string, error) {
	return s.tag, s.tagErr
}

func TestDraftSourceRef(t *testing.T) {
	sha := "1111111111111111111111111111111111111111"
	other := "2222222222222222222222222222222222222222"
	for _, tc := range []struct {
		name, explicit, resolved, target, tag string
		draft                                 bool
		tagErr, refErr                        error
		want                                  string
	}{
		{"ordinary", "", "", "", "", false, nil, nil, "v1.0.0"},
		{"untagged exact SHA", sha, sha, sha, "", true, fs.ErrNotExist, nil, sha},
		{"untagged valid branch", "feature/build", sha, sha, "", true, fs.ErrNotExist, nil, sha},
		{"untagged valid tag", "build-test", sha, sha, "", true, fs.ErrNotExist, nil, sha},
		{"untagged mutable target", "main", sha, "main", "", true, fs.ErrNotExist, nil, ""},
		{"untagged mismatch", "main", sha, other, "", true, fs.ErrNotExist, nil, ""},
		{"tag exact", "main", sha, "main", sha, true, nil, nil, sha},
		{"tag mismatch", "main", sha, sha, other, true, nil, nil, ""},
		{"tag API failure", "main", sha, sha, "", true, errors.New("network"), nil, ""},
		{"source ref missing", "unknown", "", sha, "", true, fs.ErrNotExist, fs.ErrNotExist, ""},
		{"noncommit resolution", "main", "main", sha, "", true, fs.ErrNotExist, nil, ""},
		{"published override", "main", sha, sha, sha, false, nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &sourceRefFixture{tag: tc.tag, commit: tc.resolved, tagErr: tc.tagErr, refErr: tc.refErr}
			got, err := releaseSourceRef(context.Background(), s, "owner/repo", ReleaseInfo{Tag: "v1.0.0", Draft: tc.draft, TargetCommitish: tc.target}, tc.explicit)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q %v want %q", got, err, tc.want)
			}
			if tc.explicit == "" || !tc.draft {
				if len(s.resolved) != 0 {
					t.Fatalf("unexpected source lookup %v", s.resolved)
				}
			} else if len(s.resolved) != 1 || s.resolved[0] != tc.explicit {
				t.Fatalf("expected exactly one source resolution, got %v", s.resolved)
			}
		})
	}
}

type draftSourceFixture struct {
	gentooArchiveFixture
	commit   string
	config   []byte
	reads    []string
	resolved []string
}

func (s *draftSourceFixture) ResolveSourceRef(_ context.Context, _, ref string) (string, error) {
	s.resolved = append(s.resolved, ref)
	if len(s.resolved) != 1 {
		return "", errors.New("source ref moved")
	}
	return s.commit, nil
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
		if s.config != nil {
			return s.config, nil
		}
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
	if err := release(ctx, s, local, "owner/app", "config.txtar", rel.Tag, out, false, "", "feature/build"); err != nil {
		t.Fatal(err)
	}
	if len(s.resolved) != 1 || s.resolved[0] != "feature/build" {
		t.Fatalf("unexpected ref resolution %v", s.resolved)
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
