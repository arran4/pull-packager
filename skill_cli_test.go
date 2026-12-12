// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"
)

func TestSkillCLI(t *testing.T) {
	scenarios, err := txtar.ParseFile("testdata/skill-cli.txtar")
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := os.ReadFile("skills/pull-packager/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "pull-packager.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/pull-packager").CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}

	for _, fixture := range scenarios.Files {
		t.Run(fixture.Name, func(t *testing.T) {
			var scenario struct {
				Args            []string
				Status          int
				Stdout          string
				StderrContains  []string
				CanonicalStdout bool
				Existing        map[string]string
				SkillFile       string
				ReportInstall   bool
			}
			if err := json.Unmarshal(fixture.Data, &scenario); err != nil {
				t.Fatal(err)
			}

			sandbox := t.TempDir()
			project := filepath.Join(sandbox, "project")
			home := filepath.Join(sandbox, "home")
			for _, dir := range []string{project, home} {
				if err := os.Mkdir(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			root, err := os.OpenRoot(sandbox)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			wantFiles := make(map[string]string)
			for name, contents := range scenario.Existing {
				if err := writeOutput(root, name, []byte(contents)); err != nil {
					t.Fatal(err)
				}
				wantFiles[name] = contents
			}
			if scenario.SkillFile != "" {
				wantFiles[scenario.SkillFile] = string(canonical)
			}
			wantStdout := scenario.Stdout
			if scenario.CanonicalStdout {
				wantStdout = string(canonical)
			}
			if scenario.ReportInstall {
				wantStdout = fmt.Sprintf("Installed pull-packager skill at %s\n", filepath.Join(sandbox, filepath.FromSlash(path.Dir(scenario.SkillFile))))
			}

			var stdout, stderr bytes.Buffer
			command := exec.CommandContext(t.Context(), binary, scenario.Args...)
			command.Dir = project
			command.Env = append(command.Environ(), "HOME="+home, "USERPROFILE="+home)
			command.Stdout, command.Stderr = &stdout, &stderr
			status := 0
			if err := command.Run(); err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				status = exit.ExitCode()
			}
			if status != scenario.Status {
				t.Errorf("exit status = %d, want %d; stderr: %s", status, scenario.Status, &stderr)
			}
			if stdout.String() != wantStdout {
				t.Errorf("stdout = %q, want %q", &stdout, wantStdout)
			}
			if len(scenario.StderrContains) == 0 && stderr.Len() != 0 {
				t.Errorf("unexpected stderr: %s", &stderr)
			}
			for _, phrase := range scenario.StderrContains {
				if !strings.Contains(stderr.String(), phrase) {
					t.Errorf("stderr lacks %q:\n%s", phrase, &stderr)
				}
			}
			assertSkillFiles(t, root.FS(), wantFiles)
		})
	}
}

func assertSkillFiles(t *testing.T, files fs.FS, wantFiles map[string]string) {
	t.Helper()
	wantDirs := map[string]bool{".": true, "project": true, "home": true}
	for name, want := range wantFiles {
		got, err := fs.ReadFile(files, name)
		if err != nil || string(got) != want {
			t.Errorf("%s: file differs from expected content: %v", name, err)
		}
		for dir := path.Dir(name); !wantDirs[dir]; dir = path.Dir(dir) {
			wantDirs[dir] = true
		}
	}
	if err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if !wantDirs[name] {
				t.Errorf("unexpected directory %s", name)
			}
		} else if _, ok := wantFiles[name]; !ok {
			t.Errorf("unexpected file %s", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
