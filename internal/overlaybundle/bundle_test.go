// SPDX-License-Identifier: AGPL-3.0-only

package overlaybundle

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestOverlayBundleRoundTrip(t *testing.T) {
	files := []File{{"app-misc/demo/demo-1.ebuild", []byte("EAPI=8\n")}, {"app-misc/demo/files/fix.patch", []byte("patch\n")}}
	for _, format := range []Format{TXTAR, TarGzip} {
		t.Run(string(format), func(t *testing.T) {
			prose, err := RenderPreamble(PreambleData{Generator: "Pull Packager", Format: format, Repository: "example/demo"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(prose, []byte("example/demo")) {
				t.Fatalf("unexpected instructions: %s", prose)
			}
			a, err := Encode(format, prose, files, false)
			if err != nil {
				t.Fatal(err)
			}
			b, err := Encode(format, prose, []File{files[1], files[0]}, false)
			if err != nil || !bytes.Equal(a, b) {
				t.Fatalf("non-deterministic: %v", err)
			}
			got, err := Decode(Schema, format, bytes.NewReader(a), false)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.EqualFunc(got, files, func(a, b File) bool { return a.Path == b.Path && bytes.Equal(a.Data, b.Data) }) {
				t.Fatalf("wrong inventory: %v", got)
			}
			preview, err := PlanAdditions(fstest.MapFS{files[0].Path: {Data: files[0].Data}}, got, false)
			if err != nil || len(preview) != 1 || preview[0].Path != files[1].Path {
				t.Fatalf("preview = %v, %v", preview, err)
			}
			preview, err = PlanAdditions(fstest.MapFS{files[1].Path: {Data: []byte("different")}}, got, false)
			if err == nil || len(preview) != 0 {
				t.Fatalf("conflict returned partial plan: %v, %v", preview, err)
			}
		})
	}
}

func TestBundleRejectsAmbiguity(t *testing.T) {
	recipe := "app-misc/demo/demo-1.ebuild"
	for _, input := range []string{
		"-- " + recipe + " --\nEAPI=8\n-- " + recipe + " --\nEAPI=7\n",
		"-- " + recipe + " --\nEAPI=8\n-- ../escape --\ntext\n",
		"-- " + recipe + " --\nEAPI=8\n-- app-misc/demo/Manifest --\ntext\n",
		"-- " + recipe + " --\nEAPI=8\n-- eclass/demo.eclass --\ntext\n",
	} {
		if _, err := Decode(Schema, TXTAR, strings.NewReader(input), false); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
	if _, err := Encode(TXTAR, nil, []File{{recipe, []byte("no trailing newline")}}, false); err == nil {
		t.Fatal("TXTAR mutated text")
	}
	if _, err := Decode(Schema, TXTAR, strings.NewReader("-- "+recipe+" --\nEAPI=8\n"), false); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"-- injected --\n", "{{", "{{.Unknown}}"} {
		if _, err := RenderPreamble(PreambleData{}, &src); err == nil {
			t.Fatalf("accepted override %q", src)
		}
	}
	empty := ""
	if b, err := RenderPreamble(PreambleData{}, &empty); err != nil || len(b) != 0 {
		t.Fatalf("empty preamble: %q %v", b, err)
	}
}
