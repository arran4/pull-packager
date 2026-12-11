// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestExportSkill(t *testing.T) {
	want, err := os.ReadFile("skills/pull-packager/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := exportSkill(&out, ""); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatal("stdout differs from canonical skill")
	}
	dir := filepath.Join(t.TempDir(), "pull-packager")
	out.Reset()
	if err := exportSkill(&out, dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil || !bytes.Equal(got, want) || out.Len() != 0 {
		t.Fatalf("export differs from canonical skill: %v", err)
	}
	if err := exportSkill(&out, dir); err == nil {
		t.Fatal("existing directory accepted")
	}
	got, err = os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("existing skill changed")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err == nil {
		if err := exportSkill(&out, link); err == nil {
			t.Fatal("symlink accepted")
		}
	}
}
