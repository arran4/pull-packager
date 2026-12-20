// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestHydrateRepository(t *testing.T) {
	// Independent expectations: do not derive these from production profiles.
	catalogues := map[string]string{
		"arch":       "arran4/arch-site-action@latest",
		"chocolatey": "arran4/chocolatey-site-action@latest",
		"homebrew":   "arran4/homebrew-site-action@latest",
		"nix":        "arran4/nix-site-action@latest",
		"scoop":      "arran4/scoop-site-action@latest",
		"winget":     "arran4/fork-winget-search@latest",
	}
	for target := range repositoryTemplates {
		t.Run(target, func(t *testing.T) {
			files, err := repositoryFiles(RepositoryTemplate{Target: target, Repository: "owner/homebrew-test", Version: "v0.0.5", Publication: "stage", Schedule: "0 19 * * *", Sources: []string{"owner/app"}})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"README.md", ".pull-packaging.txtar", ".github/workflows/pull.yml", ".github/workflows/verify.yml"} {
				if len(files[name]) == 0 || strings.Contains(string(files[name]), "[[%") {
					t.Errorf("missing or unrendered %s", name)
				}
			}
			if !strings.Contains(string(files[".pull-packaging.txtar"]), "owner/app") || !strings.Contains(string(files[".github/workflows/pull.yml"]), "@v0.0.5") {
				t.Fatal("missing supplied configuration")
			}
			pages, exists := files[".github/workflows/pages.yml"]
			if catalogue, expected := catalogues[target]; expected {
				if !exists {
					t.Fatal("missing catalogue workflow")
				}
				for _, other := range catalogues {
					if other != catalogue && strings.Contains(string(pages), other) {
						t.Fatal("catalogue workflow contains an unexpected action")
					}
				}
				for _, want := range []string{
					catalogue,
					"jq -e 'if type == \"array\" then true elif type == \"object\" then (.packages | type == \"array\") else false end'",
					"branches: [main]",
					"workflow_dispatch:",
					"workflow_run:",
					"workflows: ['Pull packages']",
					"types: [completed]",
					"github.event.workflow_run.conclusion == 'success'",
					"github.event.workflow_run.head_repository.full_name == github.repository",
					"github.event.workflow_run.head_branch == github.event.repository.default_branch",
					`contains(fromJSON('["push","schedule","workflow_dispatch"]'), github.event.workflow_run.event)`,
					"schedule:",
					"github.ref == 'refs/heads/main' && github.event_name != 'pull_request'",
					"actions/deploy-pages@",
					"catalogue-preview",
				} {
					if !strings.Contains(string(pages), want) {
						t.Errorf("catalogue workflow missing %q", want)
					}
				}
				if strings.Contains(string(pages), "pull_request:") || strings.Contains(string(pages), "test/**") || strings.Contains(string(pages), "branches: [main,") {
					t.Fatal("temporary test branch triggers must not appear in generated workflows")
				}
				if strings.Contains(string(pages), "[[%") {
					t.Fatal("unrendered catalogue workflow")
				}
				if !strings.Contains(string(files["README.md"]), "https://owner.github.io/homebrew-test/") {
					t.Error("missing catalogue URL in README")
				}
			} else if exists {
				t.Error("unexpected catalogue workflow for target")
			}
			if err := writeRepository(t.TempDir()+"/new", files); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRepositoryPublicationFallback(t *testing.T) {
	for _, mode := range []string{"create-release", "create-pr", "commit", "create-tag", "stage"} {
		files, err := repositoryFiles(RepositoryTemplate{Target: "chocolatey", Repository: "owner/packages", Version: "v0.0.8", Publication: mode, Schedule: "0 19 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		workflow := string(files[".github/workflows/pull.yml"])
		if mode == "stage" {
			if strings.Contains(workflow, "  publish:") {
				t.Fatal("stage has publication")
			}
		} else if !strings.Contains(workflow, "needs.verify.result == 'failure' && '"+mode+"' == 'create-release'") {
			t.Errorf("incorrect fallback for %s", mode)
		}
		if !strings.Contains(string(files["README.md"]), "choco install") {
			t.Fatal("missing user installation instructions")
		}
	}
}

func TestFlatpakRepositoryPublication(t *testing.T) {
	files, err := repositoryFiles(RepositoryTemplate{Target: "flatpak", Repository: "owner/flatpak-repo", Version: "v0.1.0", Publication: "create-pr", Schedule: "0 19 * * *", Sources: []string{"owner/app"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"aetherpak.yaml", "manifests/.gitkeep", "flatpak/apps/.gitkeep", ".github/workflows/pull.yml", "README.md"} {
		if _, ok := files[path]; !ok {
			t.Fatalf("missing %s", path)
		}
	}
	if _, ok := files["bundles/.gitkeep"]; ok {
		t.Fatal("obsolete bundle layout")
	}
	workflow := string(files[".github/workflows/pull.yml"])
	for _, want := range []string{"arran4/pull-packager@v0.1.0", "version: v0.1.0", "target: flatpak", "publish-mode: create-pr", "aetherpak/actions/", "workflow-path: .github/workflows/pull.yml", "signing: gpg", "deploy: true"} {
		if !strings.Contains(workflow, want) {
			t.Fatalf("missing workflow setting %q", want)
		}
	}
	if strings.Contains(workflow, "AETHERPAK_ENABLED") || strings.Contains(workflow, "PULL_PACKAGER_ENABLED") || strings.Contains(workflow, "PULL_PACKAGER_VERSION") {
		t.Fatal("Flatpak retrieval should not require repository variables")
	}
	if _, exists := files[".github/workflows/pages.yml"]; exists {
		t.Fatal("Flatpak publication must remain delegated to AetherPak")
	}
	if strings.Contains(string(files["README.md"]), "does not host package binaries") {
		t.Fatal("recipe-only description on native Flatpak catalogue")
	}
	if !strings.Contains(string(files["aetherpak.yaml"]), "https://owner.github.io/flatpak-repo") {
		t.Fatal("incorrect catalogue URL")
	}
}

func TestRepositoryDefaultVersion(t *testing.T) {
	for _, target := range []string{"homebrew", "flatpak"} {
		for _, version := range []string{"", "latest", "v0.1.0", "main"} {
			files, err := repositoryFiles(RepositoryTemplate{Target: target, Repository: "owner/homebrew-test", Version: version, Publication: "create-pr", Schedule: "0 19 * * *"})
			if version == "main" {
				if err == nil {
					t.Fatal("accepted non-release version")
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			workflow := string(files[".github/workflows/pull.yml"])
			if version == "" || version == "latest" {
				if !strings.Contains(workflow, "arran4/pull-packager@latest") || strings.Contains(workflow, "version: latest") || strings.Contains(workflow, "PULL_PACKAGER_VERSION") {
					t.Fatalf("unexpected latest workflow for %s: %s", target, workflow)
				}
			} else {
				want := 2
				if target == "flatpak" {
					want = 1
				}
				if strings.Count(workflow, "arran4/pull-packager@"+version) != want || strings.Count(workflow, "version: "+version) != want {
					t.Fatalf("inconsistent pinned workflow for %s: %s", target, workflow)
				}
			}
		}
	}
}

func TestRepositoryNativeDependencies(t *testing.T) {
	for target, checks := range map[string][]string{
		"arch":       {"makepkg --syncdeps --noconfirm", "NOPASSWD: /usr/bin/pacman", "pacman -U"},
		"chocolatey": {"https://community.chocolatey.org/api/v2/", "Get-FileHash", "choco install", "did not match"},
	} {
		files, err := repositoryFiles(RepositoryTemplate{Target: target, Repository: "owner/packages", Publication: "create-release", Schedule: "0 19 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		verify := string(files[".github/workflows/verify.yml"])
		if target == "arch" {
			verify += string(files["scripts/arch-repository.sh"])
		}
		for _, want := range checks {
			if !strings.Contains(verify, want) {
				t.Errorf("%s verification missing %q", target, want)
			}
		}
		pull := string(files[".github/workflows/pull.yml"])
		for _, want := range []string{"pull_request:", "github.event_name == 'pull_request'", "github.ref == 'refs/heads/main'"} {
			if !strings.Contains(pull, want) {
				t.Errorf("%s retrieval missing %q", target, want)
			}
		}
	}
}

func TestRepositoryCandidateChangeDetection(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	files, err := repositoryFiles(RepositoryTemplate{Target: "scoop", Repository: "owner/packages", Publication: "create-release", Schedule: "0 19 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(files[".github/workflows/pull.yml"])
	_, tail, ok := strings.Cut(workflow, "      - id: candidate\n        shell: bash\n        run: |\n")
	if !ok {
		t.Fatal("missing candidate step")
	}
	body, _, ok := strings.Cut(tail, "      - uses: actions/upload-artifact")
	if !ok {
		t.Fatal("missing artifact step")
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		lines = append(lines, strings.TrimPrefix(line, "          "))
	}
	script := strings.Join(lines, "\n")
	for _, tc := range []struct {
		name, current, candidate, want string
	}{
		{"empty", "", "", "false"},
		{"identical", "same", "same", "false"},
		{"changed", "before", "after", "true"},
		{"new", "", "new", "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			run := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", args...)
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			run("init", "-q")
			write := func(name, value string) {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.current != "" {
				write("bucket/example.json", tc.current)
				run("add", "bucket/example.json")
			}
			if tc.candidate != "" {
				write("candidate/bucket/example.json", tc.candidate)
			}
			output := filepath.Join(dir, "outputs")
			cmd := exec.Command("bash", "-c", script)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+output)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("candidate script: %v: %s", err, out)
			}
			got, err := os.ReadFile(output)
			if err != nil || strings.TrimSpace(string(got)) != "present="+tc.want {
				t.Fatalf("candidate output %q, %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestArchRepositoryHydration(t *testing.T) {
	files, err := repositoryFiles(RepositoryTemplate{Target: "arch", Repository: "owner/arch-packages", Publication: "stage", Schedule: "0 19 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	verify := string(files[".github/workflows/verify.yml"])
	workflow := string(files[".github/workflows/arch-repository.yml"])
	script := string(files["scripts/arch-repository.sh"])
	for _, want := range []string{"pull_request:", "BASE_SHA:", "CANDIDATE=${CANDIDATE:-false}", "scripts/arch-repository.sh select", "scripts/arch-repository.sh build"} {
		if !strings.Contains(verify, want) {
			t.Errorf("missing verification setting %q", want)
		}
	}
	if strings.Contains(verify, "\n  push:") || strings.Contains(verify, "secrets.") {
		t.Fatal("verification must not run on main pushes or receive signing secrets")
	}
	for _, want := range []string{"workflow_dispatch:", "environment: arch-signing", "needs: build", "needs: index", "secrets.ARCH_SIGNING_KEY", "vars.ARCH_SIGNING_FINGERPRINT", "arch-repository-x86_64", "scripts/arch-repository.sh verify", "default_branch"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("missing staging setting %q", want)
		}
	}
	if strings.Contains(workflow, "pull_request:") || strings.Contains(workflow, "contents: write") || strings.Contains(workflow, "[[%") {
		t.Fatal("unsafe or unrendered staging workflow")
	}
	for _, want := range []string{"namcap", "repo-add --include-sigs", "GNUPGHOME", "gpg --batch --verify", "pacman -S --noconfirm", "pacman -Syu --noconfirm"} {
		if !strings.Contains(script, want) {
			t.Errorf("missing native operation %q", want)
		}
	}
	if _, err := exec.LookPath("bash"); err == nil {
		cmd := exec.Command("bash", "-n")
		cmd.Stdin = strings.NewReader(script)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("invalid Arch script: %v: %s", err, output)
		}
	}
}

func TestArchSigningOptIn(t *testing.T) {
	for _, mode := range []string{"", "disabled", "required"} {
		t.Run(mode, func(t *testing.T) {
			files, err := repositoryFiles(RepositoryTemplate{Target: "arch", Repository: "owner/arch-packages", Publication: "stage", Schedule: "0 19 * * *", ArchSigning: mode, HydratorVersion: "v0.1.99"})
			if err != nil {
				t.Fatal(err)
			}
			body := files[".github/workflows/arch-repository.yml"]
			var workflow struct {
				Jobs map[string]struct {
					Environment string
					Steps       []struct {
						Env map[string]string
					}
				}
			}
			if err := yaml.Unmarshal(body, &workflow); err != nil {
				t.Fatal(err)
			}
			index := workflow.Jobs["index"]
			wantSigning := mode == "required"
			if (index.Environment == "arch-signing") != wantSigning {
				t.Fatalf("incorrect protected environment for %q", mode)
			}
			if !wantSigning && index.Environment != "" {
				t.Fatal("unsigned workflow requires an environment")
			}
			keys := map[string]string{}
			for _, step := range index.Steps {
				for key, value := range step.Env {
					keys[key] = value
				}
			}
			for _, key := range []string{"ARCH_SIGNING_MODE", "ARCH_SIGNING_KEY", "ARCH_SIGNING_PASSPHRASE", "ARCH_SIGNING_FINGERPRINT"} {
				if _, ok := keys[key]; ok != wantSigning {
					t.Errorf("wrong activation for %s in %q", key, mode)
				}
				if !wantSigning && !strings.Contains(string(body), "# "+key+":") {
					t.Errorf("missing editable signing comment for %s", key)
				}
			}
			if wantSigning && keys["ARCH_SIGNING_MODE"] != "required" {
				t.Fatal("enabled signing must fail closed")
			}
			for _, path := range []string{"README.md", ".pull-packaging.txtar", ".github/workflows/pull.yml", ".github/workflows/verify.yml", ".github/workflows/arch-repository.yml", "scripts/arch-repository.sh"} {
				if !strings.Contains(string(files[path]), "Hydration schema: 1; Pull Packager: v0.1.99") {
					t.Errorf("missing generator version in %s", path)
				}
			}
			if !strings.HasPrefix(string(files["scripts/arch-repository.sh"]), "#!/usr/bin/env bash\n") {
				t.Fatal("shell script lost its shebang")
			}
		})
	}
	for _, data := range []RepositoryTemplate{
		{Target: "arch", Repository: "owner/arch-packages", Publication: "stage", ArchSigning: "typo"},
		{Target: "nix", Repository: "owner/nix-packages", Publication: "stage", ArchSigning: "required"},
	} {
		if _, err := repositoryFiles(data); err == nil {
			t.Fatal("invalid signing configuration accepted")
		}
	}
}
