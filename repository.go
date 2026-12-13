// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

type RepositoryTemplate struct {
	Target, Repository, Version, Publication, Schedule string
	Title, Layout, Runner, Tap, Bucket, CatalogueURL   string
	Sources                                            []string

	CatalogueAction string
}

var repositoryTemplates = map[string]RepositoryTemplate{
	"ebuild":     {Title: "Gentoo overlay", Layout: ".", Runner: "ubuntu-latest"},
	"homebrew":   {Title: "Homebrew tap", Layout: "Casks", Runner: "macos-latest", CatalogueAction: "arran4/homebrew-site-action@latest"},
	"scoop":      {Title: "Scoop bucket", Layout: "bucket", Runner: "windows-latest", CatalogueAction: "arran4/scoop-site-action@latest"},
	"arch":       {Title: "Arch package recipes", Layout: "packages", Runner: "ubuntu-latest", CatalogueAction: "arran4/arch-site-action@latest"},
	"nix":        {Title: "Nix package expressions", Layout: "packages", Runner: "ubuntu-latest"},
	"winget":     {Title: "WinGet package manifests", Layout: "manifests", Runner: "windows-latest", CatalogueAction: "arran4/fork-winget-search@latest"},
	"flatpak":    {Title: "Signed Flatpak catalogue", Layout: "manifests", Runner: "ubuntu-latest"},
	"chocolatey": {Title: "Chocolatey package recipes", Layout: "packages", Runner: "windows-latest", CatalogueAction: "arran4/chocolatey-site-action@latest"},
}

var actionVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][A-Za-z0-9.-]+)?$`)

func repositoryFiles(data RepositoryTemplate) (map[string][]byte, error) {
	profile, ok := repositoryTemplates[data.Target]
	if !ok {
		return nil, fmt.Errorf("unsupported repository target %q", data.Target)
	}
	if data.Version == "" {
		data.Version = "latest"
	}
	if !repoPattern.MatchString(data.Repository) || (data.Version != "latest" && !actionVersionPattern.MatchString(data.Version)) {
		return nil, fmt.Errorf("repository must be owner/name and version must be latest or a tagged Action version")
	}
	for i, source := range data.Sources {
		if repoPattern.MatchString(source) {
			source = "https://github.com/" + source
		}
		if _, err := sourceRepositories(map[string][]byte{"sources.txt": []byte(source)}, io.Discard); err != nil {
			return nil, err
		}
		data.Sources[i] = source
	}
	switch data.Publication {
	case "stage", "create-pr", "commit", "create-tag", "create-release":
	default:
		return nil, fmt.Errorf("invalid publication mode")
	}
	if data.Target == "ebuild" && data.Publication != "stage" && data.Publication != "create-pr" {
		return nil, fmt.Errorf("Gentoo requires stage or create-pr publication")
	}
	if data.Target == "flatpak" && data.Publication != "stage" && data.Publication != "create-pr" {
		return nil, fmt.Errorf("Flatpak requires stage or create-pr publication")
	}
	data.Title, data.Layout, data.Runner = profile.Title, profile.Layout, profile.Runner
	data.Bucket = path.Base(data.Repository)
	if data.Target == "homebrew" {
		owner, name, _ := strings.Cut(data.Repository, "/")
		if !strings.HasPrefix(name, "homebrew-") {
			return nil, fmt.Errorf("Homebrew repository must be named homebrew-<tap>")
		}
		data.Tap = owner + "/" + strings.TrimPrefix(name, "homebrew-")
	}
	files := map[string][]byte{path.Join(data.Layout, ".gitkeep"): {}}
	if data.Target == "homebrew" {
		files["Formula/.gitkeep"] = nil
	}
	if data.Target == "ebuild" {
		if !regexp.MustCompile(`^[A-Za-z0-9_-]+// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

type RepositoryTemplate struct {
	Target, Repository, Version, Publication, Schedule string
	Title, Layout, Runner, Tap, Bucket, CatalogueURL   string
	Sources                                            []string

	CatalogueAction string
}

var repositoryTemplates = map[string]RepositoryTemplate{
	"ebuild":     {Title: "Gentoo overlay", Layout: ".", Runner: "ubuntu-latest"},
	"homebrew":   {Title: "Homebrew tap", Layout: "Casks", Runner: "macos-latest", CatalogueAction: "arran4/homebrew-site-action@latest"},
	"scoop":      {Title: "Scoop bucket", Layout: "bucket", Runner: "windows-latest", CatalogueAction: "arran4/scoop-site-action@latest"},
	"arch":       {Title: "Arch package recipes", Layout: "packages", Runner: "ubuntu-latest", CatalogueAction: "arran4/arch-site-action@latest"},
	"nix":        {Title: "Nix package expressions", Layout: "packages", Runner: "ubuntu-latest"},
	"winget":     {Title: "WinGet package manifests", Layout: "manifests", Runner: "windows-latest", CatalogueAction: "arran4/fork-winget-search@latest"},
	"flatpak":    {Title: "Signed Flatpak catalogue", Layout: "manifests", Runner: "ubuntu-latest"},
	"chocolatey": {Title: "Chocolatey package recipes", Layout: "packages", Runner: "windows-latest", CatalogueAction: "arran4/chocolatey-site-action@latest"},
}

var actionVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][A-Za-z0-9.-]+)?$`)

func repositoryFiles(data RepositoryTemplate) (map[string][]byte, error) {
	profile, ok := repositoryTemplates[data.Target]
	if !ok {
		return nil, fmt.Errorf("unsupported repository target %q", data.Target)
	}
	if data.Version == "" {
		data.Version = "latest"
	}
	if !repoPattern.MatchString(data.Repository) || (data.Version != "latest" && !actionVersionPattern.MatchString(data.Version)) {
		return nil, fmt.Errorf("repository must be owner/name and version must be latest or a tagged Action version")
	}
	for i, source := range data.Sources {
		if repoPattern.MatchString(source) {
			source = "https://github.com/" + source
		}
		if _, err := sourceRepositories(map[string][]byte{"sources.txt": []byte(source)}, io.Discard); err != nil {
			return nil, err
		}
		data.Sources[i] = source
	}
	switch data.Publication {
	case "stage", "create-pr", "commit", "create-tag", "create-release":
	default:
		return nil, fmt.Errorf("invalid publication mode")
	}
	if data.Target == "ebuild" && data.Publication != "stage" && data.Publication != "create-pr" {
		return nil, fmt.Errorf("Gentoo requires stage or create-pr publication")
	}
	if data.Target == "flatpak" && data.Publication != "stage" && data.Publication != "create-pr" {
		return nil, fmt.Errorf("Flatpak requires stage or create-pr publication")
	}
	data.Title, data.Layout, data.Runner = profile.Title, profile.Layout, profile.Runner
	data.Bucket = path.Base(data.Repository)
	if data.Target == "homebrew" {
		owner, name, _ := strings.Cut(data.Repository, "/")
		if !strings.HasPrefix(name, "homebrew-") {
			return nil, fmt.Errorf("Homebrew repository must be named homebrew-<tap>")
		}
		data.Tap = owner + "/" + strings.TrimPrefix(name, "homebrew-")
	}
	files := map[string][]byte{path.Join(data.Layout, ".gitkeep"): {}}
	).MatchString(data.Bucket) {
			return nil, fmt.Errorf("Gentoo overlay repository name must use letters, numbers, underscores or hyphens")
		}
		delete(files, ".gitkeep")
		files["profiles/repo_name"] = []byte(data.Bucket + "\n")
		files["metadata/layout.conf"] = []byte("masters = gentoo\nthin-manifests = true\nmanifest-hashes = BLAKE2B SHA512\nmanifest-required-hashes = BLAKE2B SHA512\n")
	}
	names := map[string]string{
		"readme.tmpl": "README.md",
		"config.tmpl": ".pull-packaging.txtar",
		"pull.tmpl":   ".github/workflows/pull.yml",
		"verify.tmpl": ".github/workflows/verify.yml",
	}
	if data.Target == "ebuild" {
		names["gentoo-pull.tmpl"] = names["pull.tmpl"]
		delete(names, "pull.tmpl")
		names["gentoo-verify.tmpl"] = names["verify.tmpl"]
		delete(names, "verify.tmpl")
	}
	if data.Target == "flatpak" {
		owner, name, _ := strings.Cut(data.Repository, "/")
		data.CatalogueURL = "https://" + owner + ".github.io/" + name + "/"
		catalogue := map[string]any{"remote_name": owner + "-" + name, "repo_title": data.Title, "pages_url": strings.TrimSuffix(data.CatalogueURL, "/"), "apps": []any{}}
		body, err := flatpakJSON(catalogue)
		if err != nil {
			return nil, err
		}
		files["aetherpak.yaml"] = body
		files["flatpak/apps/.gitkeep"] = nil
	}
	data.CatalogueAction = profile.CatalogueAction
	if data.CatalogueAction != "" {
		owner, name, _ := strings.Cut(data.Repository, "/")
		data.CatalogueURL = "https://" + owner + ".github.io/" + name + "/"
		names["pages.tmpl"] = ".github/workflows/pages.yml"
	}
	for source, dest := range names {
		body, err := defaults.ReadFile("defaults/repository/" + source)
		if err != nil {
			return nil, err
		}
		t, err := template.New(source).Delims("[[%", "%]]").Funcs(template.FuncMap{"quote": func(s string) string {
			b, _ := json.Marshal(s)
			return string(b)
		}}).Parse(string(body))
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := t.Execute(&buf, data); err != nil {
			return nil, err
		}
		files[dest] = buf.Bytes()
	}
	if data.Target == "flatpak" && data.Publication == "create-pr" {
		raw, err := defaults.ReadFile("defaults/flatpak-receiver.tmpl")
		if err != nil {
			return nil, err
		}
		workflow := strings.ReplaceAll(string(raw), ".github/workflows/flatpak.yml", ".github/workflows/pull.yml")
		if data.Version != "latest" {
			workflow = strings.ReplaceAll(workflow, "arran4/pull-packager@latest", "arran4/pull-packager@"+data.Version)
			workflow = strings.ReplaceAll(workflow, "        with:\n          mode: pull", "        with:\n          version: "+data.Version+"\n          mode: pull")
		}
		schedule, err := json.Marshal(data.Schedule)
		if err != nil {
			return nil, err
		}
		workflow = strings.ReplaceAll(workflow, "'17 19 * * *'", string(schedule))
		files[".github/workflows/pull.yml"] = []byte(workflow)
		delete(files, ".github/workflows/verify.yml")
	}
	return files, nil
}

func writeRepository(output string, files map[string][]byte) error {
	root, err := openOutput(output)
	if err != nil {
		return err
	}
	defer root.Close()
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !fs.ValidPath(name) {
			return fmt.Errorf("invalid template path %q", name)
		}
		if err := writeOutput(root, name, files[name]); err != nil {
			return err
		}
	}
	return nil
}

// HydrateRepository is a subcommand `pull-packager hydrate repository` -- Generate a package receiver repository.
// Flags:
//
//	target: --target (required)
//	repository: --repository (required)
//	output: --output (required)
//	version: --version (default: "latest")
//	sources: --sources
//	publication: --publication (default: "stage")
//	schedule: --schedule (default: "0 19 * * *")
func HydrateRepository(target, repository, output, version, sources, publication, schedule string) error {
	var sourceList []string
	for _, source := range strings.Split(sources, ",") {
		if source = strings.TrimSpace(source); source != "" {
			sourceList = append(sourceList, source)
		}
	}
	files, err := repositoryFiles(RepositoryTemplate{Target: target, Repository: repository, Version: version, Publication: publication, Schedule: schedule, Sources: sourceList})
	if err != nil {
		return err
	}
	if _, err := os.Stat(output); err == nil {
		return fmt.Errorf("output must be a new directory")
	}
	return writeRepository(output, files)
}
