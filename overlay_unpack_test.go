// SPDX-License-Identifier: AGPL-3.0-only

package pullpackager

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arran4/pull-packager/internal/overlaybundle"
)

func TestGentooOverlayCLI(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "pull-packager.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/pull-packager").CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}
	run := func(wantError bool, args ...string) string {
		t.Helper()
		output, err := exec.CommandContext(t.Context(), binary, args...).CombinedOutput()
		if (err != nil) != wantError {
			t.Fatalf("run %v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	snapshot := func(dir string) map[string]string {
		t.Helper()
		files := map[string]string{}
		if err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				files[name+"/"] = ""
				return nil
			}
			body, err := os.ReadFile(filepath.Join(dir, name))
			files[name] = string(body)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return files
	}
	const first = "app-misc/demo/demo-1.ebuild"
	const last = "app-misc/demo/files/example.patch"
	files := []overlaybundle.File{{Path: first, Data: []byte("EAPI=8\n")}, {Path: last, Data: []byte("patch\n")}}
	for _, format := range []overlaybundle.Format{overlaybundle.TXTAR, overlaybundle.TarGzip} {
		t.Run(string(format), func(t *testing.T) {
			dest := t.TempDir()
			unrelated := filepath.Join(dest, "local")
			if err := os.WriteFile(unrelated, []byte("preserve"), 0644); err != nil {
				t.Fatal(err)
			}
			b, err := overlaybundle.Encode(format, nil, files, false)
			if err != nil {
				t.Fatal(err)
			}
			bundle := filepath.Join(t.TempDir(), "bundle")
			if err := os.WriteFile(bundle, b, 0644); err != nil {
				t.Fatal(err)
			}
			args := []string{"unpack", "gentoo-overlay", "--bundle", bundle, "--output", dest, "--format", string(format)}
			before := snapshot(dest)
			if out := run(false, args...); !strings.Contains(out, "add "+first) || !reflect.DeepEqual(before, snapshot(dest)) {
				t.Fatalf("preview changed filesystem or missed entry: %s", out)
			}
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dest, last)), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dest, last), []byte("conflict"), 0644); err != nil {
				t.Fatal(err)
			}
			before = snapshot(dest)
			run(true, append(args, "--apply")...)
			if !reflect.DeepEqual(before, snapshot(dest)) {
				t.Fatal("conflict partially updated destination")
			}
			if err := os.Remove(filepath.Join(dest, last)); err != nil {
				t.Fatal(err)
			}
			run(false, append(args, "--apply")...)
			got := snapshot(dest)
			if got[first] != "EAPI=8\n" || got[last] != "patch\n" || got["local"] != "preserve" {
				t.Fatalf("bad unpack: %v", got)
			}
			if out := run(false, append(args, "--apply")...); !strings.Contains(out, "No files to add") || !reflect.DeepEqual(got, snapshot(dest)) {
				t.Fatalf("repeat changed destination: %s", out)
			}
		})
	}
	dest := t.TempDir()
	args := []string{"bootstrap", "gentoo-overlay", "--output", dest, "--name", "test-overlay", "--masters", "gentoo,guru"}
	original := snapshot(dest)
	run(false, args...)
	if !reflect.DeepEqual(original, snapshot(dest)) {
		t.Fatal("bootstrap preview changed destination")
	}
	run(false, append(args, "--apply")...)
	got := snapshot(dest)
	if got["profiles/repo_name"] != "test-overlay\n" || !strings.Contains(got["metadata/layout.conf"], "masters = gentoo guru\n") {
		t.Fatalf("invalid bootstrap: %v", got)
	}
	run(true, append(args, "--apply")...)
	if !reflect.DeepEqual(got, snapshot(dest)) {
		t.Fatal("second bootstrap modified existing overlay")
	}
}
