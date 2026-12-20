// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func TestGentooReceiverStagesExactCache(t *testing.T) {
	const pkg = "app-misc/example"
	const filename = "example-1.0-r1.ebuild"
	const cache = "metadata/md5-cache/app-misc/example-1.0-r1"
	snapshot, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	if err := snapshot.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.WriteFile(pkg+"/"+filename, []byte("EAPI=8\nDESCRIPTION='Example'\nLICENSE=MIT\nSLOT=0\nIUSE='getty systemd'\nsrc_install() { :; }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	eval := func(root *os.Root, identity g2.CacheIdentity) ([]byte, error) {
		content, err := root.ReadFile(identity.EbuildPath)
		if err != nil {
			return nil, err
		}
		return []byte(fmt.Sprintf("DEFINED_PHASES=install\nIUSE=getty systemd\n_md5_=%x\n", md5.Sum(content))), nil
	}
	base := fstest.MapFS{"metadata/md5-cache/app-misc/unrelated-1.0": {Data: []byte("unrelated")}}
	for _, tc := range []struct {
		name, formats, old string
		want               bool
	}{
		{"missing", "md5-dict", "", true},
		{"stale", "md5-dict", "IUSE=old\n", true},
		{"opt-out", "", "", false},
		{"other format", "pms", "", false},
		{"unchanged", "md5-dict", "canonical", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout, err := g2.ParseLayoutConfFromReader(strings.NewReader("cache-formats = " + tc.formats + "\n"))
			if err != nil {
				t.Fatal(err)
			}
			output, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer output.Close()
			if tc.old == "canonical" {
				scratch, err := os.OpenRoot(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				defer scratch.Close()
				if err := stageGentooCache(fstest.MapFS{}, snapshot, scratch, pkg, filename, layout, eval); err != nil {
					t.Fatal(err)
				}
				raw, err := scratch.ReadFile(cache)
				if err != nil {
					t.Fatal(err)
				}
				base[cache] = &fstest.MapFile{Data: raw}
			} else if tc.old != "" {
				base[cache] = &fstest.MapFile{Data: []byte(tc.old)}
			} else {
				delete(base, cache)
			}
			if err := stageGentooCache(base, snapshot, output, pkg, filename, layout, eval); err != nil {
				t.Fatal(err)
			}
			if !tc.want {
				assertNoReceiverFiles(t, output.FS())
				return
			}
			raw := mustReadReceiverFile(t, output.FS(), cache)
			if !strings.Contains(string(raw), "IUSE=getty systemd\n") || !strings.Contains(string(raw), "_md5_=") || !strings.Contains(string(raw), "DEFINED_PHASES=install") {
				t.Fatalf("incomplete cache: %s", raw)
			}
			if _, err := os.Stat(filepath.Join(output.Name(), "metadata/md5-cache/app-misc/unrelated-1.0")); !os.IsNotExist(err) {
				t.Fatalf("unexpected unrelated output: %v", err)
			}
		})
	}
}
