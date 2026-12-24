// SPDX-License-Identifier: AGPL-3.0-only

package pullpackager

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/arran4/pull-packager/internal/overlaybundle"
)

func memoryOverlayWriter(base fstest.MapFS) func([]overlaybundle.File) error {
	return func(files []overlaybundle.File) error {
		for _, f := range files {
			if _, exists := base[f.Path]; exists {
				return fs.ErrExist
			}
			base[f.Path] = &fstest.MapFile{Data: f.Data}
		}
		return nil
	}
}

func TestGentooOverlayUnpack(t *testing.T) {
	const recipe = "app-misc/demo/demo-1.ebuild"
	const aux = "app-misc/demo/files/example.patch"
	files := []overlaybundle.File{{Path: recipe, Data: []byte("EAPI=8\n")}, {Path: aux, Data: []byte("patch\n")}}
	for _, format := range []overlaybundle.Format{overlaybundle.TXTAR, overlaybundle.TarGzip} {
		t.Run(string(format), func(t *testing.T) {
			data, err := overlaybundle.Encode(format, nil, files, false)
			if err != nil {
				t.Fatal(err)
			}
			base := fstest.MapFS{"local": {Data: []byte("preserve")}}
			var out bytes.Buffer
			run := func(write func([]overlaybundle.File) error) error {
				out.Reset()
				return unpackGentooOverlay(bytes.NewReader(data), format, base, &out, write)
			}
			if err := run(nil); err != nil || out.String() != "add "+recipe+"\nadd "+aux+"\n" || len(base) != 1 {
				t.Fatalf("preview: %q, %v, %v", out.String(), base, err)
			}
			base[aux] = &fstest.MapFile{Data: []byte("conflict")}
			if err := run(memoryOverlayWriter(base)); err == nil || len(base) != 2 || string(base[aux].Data) != "conflict" {
				t.Fatalf("conflict changed destination: %v, %v", base, err)
			}
			delete(base, aux)
			if err := run(memoryOverlayWriter(base)); err != nil {
				t.Fatal(err)
			}
			for name, want := range map[string]string{recipe: "EAPI=8\n", aux: "patch\n", "local": "preserve"} {
				got, err := fs.ReadFile(base, name)
				if err != nil || string(got) != want {
					t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
				}
			}
			if err := run(func([]overlaybundle.File) error { t.Fatal("replay attempted write"); return nil }); err != nil || out.String() != "No files to add.\n" {
				t.Fatalf("replay: %q, %v", out.String(), err)
			}
		})
	}
}

func TestGentooOverlayBootstrap(t *testing.T) {
	base := fstest.MapFS{}
	var out bytes.Buffer
	run := func(write func([]overlaybundle.File) error) error {
		out.Reset()
		return bootstrapGentooOverlay("test-overlay", "gentoo,guru", base, &out, write)
	}
	if err := run(nil); err != nil || len(base) != 0 || out.String() != "add metadata/layout.conf\nadd profiles/repo_name\n" {
		t.Fatalf("preview: %q, %v, %v", out.String(), base, err)
	}
	if err := run(memoryOverlayWriter(base)); err != nil {
		t.Fatal(err)
	}
	want := fstest.MapFS{
		"profiles/repo_name":   {Data: []byte("test-overlay\n")},
		"metadata/layout.conf": {Data: []byte("masters = gentoo guru\nthin-manifests = true\n")},
	}
	if !reflect.DeepEqual(base, want) {
		t.Fatalf("bootstrap: %v", base)
	}
	if err := run(memoryOverlayWriter(base)); err == nil || !reflect.DeepEqual(base, want) {
		t.Fatalf("second bootstrap changed overlay: %v, %v", base, err)
	}
}

func TestOverlayPreviewWriteFailure(t *testing.T) {
	want := errors.New("apply failed")
	files := []overlaybundle.File{{Path: "profiles/repo_name", Data: []byte("example\n")}}
	if err := previewOverlay(io.Discard, files, func([]overlaybundle.File) error { return want }); !errors.Is(err, want) {
		t.Fatalf("apply error: %v", err)
	}
}
