// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"errors"
	"io"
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

func TestInstallSkillRejectsSymlinkEscape(t *testing.T) {
	for _, link := range []string{".agents", ".agents/skills", ".agents/skills/pull-packager"} {
		t.Run(link, func(t *testing.T) {
			project, outside := t.TempDir(), t.TempDir()
			linkPath := filepath.Join(project, link)
			if err := os.MkdirAll(filepath.Dir(linkPath), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, linkPath); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			if err := installSkill(io.Discard, project, ".agents/skills"); err == nil {
				t.Fatal("install accepted a symlink outside the project")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("outside directory changed: %v (%v)", entries, err)
			}
		})
	}
}

func TestConcurrentSkillInstall(t *testing.T) {
	project := t.TempDir()
	results := make(chan error, 2)
	for range 2 {
		go func() {
			results <- installSkill(io.Discard, project, ".agents/skills")
		}()
	}
	var installed, conflicts int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			installed++
		case errors.Is(err, os.ErrExist):
			conflicts++
		default:
			t.Errorf("unexpected installation error: %v", err)
		}
	}
	if installed != 1 || conflicts != 1 {
		t.Fatalf("wanted one successful installation and one conflict, got %d and %d", installed, conflicts)
	}
	got, err := os.ReadFile(filepath.Join(project, ".agents/skills/pull-packager/SKILL.md"))
	if err != nil || !bytes.Equal(got, agentSkill) {
		t.Fatalf("installed file differs from bundled content: %v", err)
	}
}
