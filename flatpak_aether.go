// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var flatpakID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_-]*){2,}$`)
var flatpakBranch = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var flatpakHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

type flatpakBundle struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}
type flatpakApp struct {
	ID       string                   `json:"id"`
	Branch   string                   `json:"branch"`
	Manifest string                   `json:"manifest,omitempty"`
	Runtime  string                   `json:"runtime,omitempty"`
	Arches   []string                 `json:"arches,omitempty"`
	Bundles  map[string]flatpakBundle `json:"bundles,omitempty"`
}
type flatpakEntry struct {
	Repository string     `json:"repository"`
	App        flatpakApp `json:"app"`
}

func flatpakEntryPath(id string) string    { return "flatpak/apps/" + id + ".json" }
func flatpakManifestPath(id string) string { return "manifests/" + id + ".json" }

func flatpakPath(p string) bool {
	id := strings.TrimSuffix(path.Base(p), ".json")
	return flatpakID.MatchString(id) && (p == flatpakEntryPath(id) || p == flatpakManifestPath(id))
}

// selectFlatpakAssets permits upstream archives that omit an architecture in
// their name, while requiring a deliberate per-architecture glob and a unique match.
func selectFlatpakAssets(assets []Asset, selectors map[string]string) ([]string, map[string]string, error) {
	var names []string
	platforms := map[string]string{}
	for arch, pattern := range selectors {
		if (arch != "x86_64" && arch != "aarch64") || pattern == "" || strings.ContainsAny(pattern, "/\\\\") {
			return nil, nil, fmt.Errorf("invalid Flatpak asset selector for %s", arch)
		}
		var matches []string
		for _, a := range assets {
			ok, err := path.Match(pattern, a.Name)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				matches = append(matches, a.Name)
			}
		}
		if len(matches) != 1 {
			return nil, nil, fmt.Errorf("Flatpak selector %q must match exactly one release asset, got %v", pattern, matches)
		}
		if _, exists := platforms[matches[0]]; exists {
			return nil, nil, fmt.Errorf("Flatpak asset %s selected for multiple architectures", matches[0])
		}
		platforms[matches[0]] = arch
		names = append(names, matches[0])
	}
	sort.Strings(names)
	return names, platforms, nil
}

func flatpakArchitecture(a Asset) (string, error) {
	switch a.Arch {
	case "intel", "amd64", "x86_64":
		return "x86_64", nil
	case "arm", "arm64", "aarch64":
		return "aarch64", nil
	default:
		return "", fmt.Errorf("unknown Flatpak architecture for %s", a.Name)
	}
}

func flatpakJSON(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// selectFlatpakTemplate treats the final extension as the renderer input and
// the preceding extension as its output format. The two forms are alternatives.
func selectFlatpakTemplate(files map[string][]byte) (string, error) {
	var selected string
	for _, name := range []string{"flatpak-binary/manifest.json.tmpl", "flatpak-binary/manifest.json.yaml.tmpl"} {
		if body, ok := files[name]; ok {
			if selected != "" || len(bytes.TrimSpace(body)) == 0 {
				return "", fmt.Errorf("Flatpak requires exactly one nonempty manifest template")
			}
			selected = name
		}
	}
	return selected, nil
}

func renderFlatpakTemplate(name string, files map[string][]byte, d TemplateData) ([]byte, error) {
	raw, err := renderWithFiles(string(files[name]), d, files)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !strings.HasSuffix(name, ".json.yaml.tmpl") {
		return raw, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var value map[string]any
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: expected exactly one YAML document", name)
	}
	if value == nil {
		return nil, fmt.Errorf("%s: expected a YAML mapping", name)
	}
	return flatpakJSON(value)
}

func flatpakRecipe(root *os.Root, repo string, rel ReleaseInfo, d TemplateData, tmpl string, resources map[string][]byte, used map[string]bool) ([]File, error) {
	if !flatpakID.MatchString(d.Target.ID) {
		return nil, fmt.Errorf("flatpak requires an explicit reverse-DNS application id")
	}
	app := flatpakApp{ID: d.Target.ID, Branch: d.Target.Branch}
	if app.Branch == "" {
		app.Branch = "stable"
	}
	if !flatpakBranch.MatchString(app.Branch) {
		return nil, fmt.Errorf("invalid Flatpak branch")
	}
	var result []File
	add := func(dest, suffix string, b []byte) error {
		name := app.ID + "-flatpak-" + suffix + ".json"
		if used[name] {
			return fmt.Errorf("duplicate Flatpak asset %s", name)
		}
		for _, a := range rel.Assets {
			if a.Name == name {
				return fmt.Errorf("release asset already exists: %s", name)
			}
		}
		used[name] = true
		if err := writeOutput(root, name, b); err != nil {
			return err
		}
		result = append(result, File{"flatpak", name, dest, digest(b)})
		return nil
	}
	arches := map[string]bool{}
	for _, a := range d.Assets {
		arch, err := flatpakArchitecture(a)
		if err != nil {
			return nil, err
		}
		if arches[arch] {
			return nil, fmt.Errorf("duplicate Flatpak architecture %s", arch)
		}
		arches[arch] = true
		if len(tmpl) == 0 {
			if !strings.HasSuffix(a.Name, ".flatpak") || !flatpakHash.MatchString(a.SHA256) || a.URL != flatpakAssetURL(repo, rel.Tag, a.Name) {
				return nil, fmt.Errorf("Flatpak requires a public GitHub release bundle with SHA256")
			}
			if app.Bundles == nil {
				app.Bundles = map[string]flatpakBundle{}
			}
			app.Bundles[arch] = flatpakBundle{a.URL, a.SHA256}
		} else {
			if a.OS != "linux" {
				return nil, fmt.Errorf("Flatpak manifest assets must be Linux binaries")
			}
			app.Arches = append(app.Arches, arch)
		}
	}
	if len(tmpl) > 0 {
		sort.Strings(app.Arches)
		raw, err := renderFlatpakTemplate(tmpl, resources, d)
		if err != nil {
			return nil, err
		}
		app.Manifest = flatpakManifestPath(app.ID)
		app.Runtime, err = flatpakManifestRuntime(raw, app.ID)
		if err != nil {
			return nil, err
		}
		if err = add(app.Manifest, "manifest", raw); err != nil {
			return nil, err
		}
	}
	b, err := flatpakJSON(flatpakEntry{repo, app})
	if err != nil {
		return nil, err
	}
	if err = add(flatpakEntryPath(app.ID), "app", b); err != nil {
		return nil, err
	}
	return result, nil
}

func flatpakManifestRuntime(raw []byte, id string) (string, error) {
	var m struct {
		ID      string            `json:"app-id"`
		Runtime string            `json:"runtime"`
		Version string            `json:"runtime-version"`
		SDK     string            `json:"sdk"`
		Modules []json.RawMessage `json:"modules"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", err
	}
	if m.ID != id || m.Runtime == "" || m.Version == "" || m.SDK == "" || len(m.Modules) == 0 {
		return "", fmt.Errorf("manifest must declare matching app-id, runtime, runtime-version, SDK and modules")
	}
	return m.Runtime + "//" + m.Version, nil
}

func flatpakAssetURL(repo, tag, name string) string {
	return "https://github.com/" + repo + "/releases/download/" + url.PathEscape(tag) + "/" + url.PathEscape(name)
}

// Reconcile only entries owned by the same trusted producer; preserve arbitrary
// receiver-owned configuration fields and all unrelated applications.
func reconcileFlatpak(fsys fs.FS, root *os.Root, owners map[string]string) error {
	if len(owners) == 0 {
		return nil
	}
	config := map[string]json.RawMessage{}
	raw, err := fs.ReadFile(fsys, "aetherpak.yaml")
	if err == nil {
		if err = json.Unmarshal(raw, &config); err != nil {
			return fmt.Errorf("aetherpak.yaml must use JSON (valid YAML): %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if config == nil {
		return fmt.Errorf("invalid AetherPak configuration")
	}
	var apps []json.RawMessage
	if b, ok := config["apps"]; ok {
		if err = json.Unmarshal(b, &apps); err != nil {
			return err
		}
	}
	positions := map[string]int{}
	for i, b := range apps {
		var a struct {
			ID string `json:"id"`
		}
		if err = json.Unmarshal(b, &a); err != nil {
			return err
		}
		if !flatpakID.MatchString(a.ID) {
			return fmt.Errorf("invalid existing app ID %q", a.ID)
		}
		if _, ok := positions[a.ID]; ok {
			return fmt.Errorf("duplicate existing app %s", a.ID)
		}
		positions[a.ID] = i
	}
	ids := make([]string, 0, len(owners))
	for id := range owners {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		b, err := root.ReadFile(flatpakEntryPath(id))
		if err != nil {
			return err
		}
		var e flatpakEntry
		if err = json.Unmarshal(b, &e); err != nil {
			return err
		}
		a := e.App
		if e.Repository != owners[id] || a.ID != id || !flatpakID.MatchString(id) || !flatpakBranch.MatchString(a.Branch) {
			return fmt.Errorf("invalid Flatpak entry identity %s", id)
		}
		if (a.Manifest == "") == (len(a.Bundles) == 0) {
			return fmt.Errorf("choose manifest or bundles for %s", id)
		}
		if a.Manifest != "" {
			if a.Manifest != flatpakManifestPath(id) || len(a.Arches) == 0 {
				return fmt.Errorf("invalid manifest entry %s", id)
			}
			manifest, err := root.ReadFile(a.Manifest)
			if err != nil {
				return err
			}
			runtime, err := flatpakManifestRuntime(manifest, id)
			if err != nil {
				return err
			}
			if a.Runtime != runtime {
				return fmt.Errorf("runtime mismatch for %s", id)
			}
			seen := map[string]bool{}
			for _, arch := range a.Arches {
				if (arch != "x86_64" && arch != "aarch64") || seen[arch] {
					return fmt.Errorf("unsupported or duplicate arch %s", arch)
				}
				seen[arch] = true
			}
		} else {
			if len(a.Arches) != 0 || a.Runtime != "" {
				return fmt.Errorf("unexpected bundle manifest settings")
			}
			if _, err := root.Stat(flatpakManifestPath(id)); err == nil || !os.IsNotExist(err) {
				return fmt.Errorf("unexpected manifest for bundle app %s", id)
			}
			for arch, bundle := range a.Bundles {
				if arch != "x86_64" && arch != "aarch64" {
					return fmt.Errorf("unsupported arch %s", arch)
				}
				if !flatpakHash.MatchString(bundle.SHA256) || !strings.HasPrefix(bundle.URL, "https://github.com/"+e.Repository+"/releases/download/") {
					return fmt.Errorf("invalid bundle reference")
				}
			}
		}
		if old, ok := positions[id]; ok {
			prev, err := fs.ReadFile(fsys, flatpakEntryPath(id))
			if err != nil {
				return fmt.Errorf("refusing to overwrite receiver-owned app %s; explicitly adopt it first", id)
			}
			var prior flatpakEntry
			if err = json.Unmarshal(prev, &prior); err != nil {
				return err
			}
			if prior.Repository != e.Repository || prior.App.ID != id {
				return fmt.Errorf("Flatpak ownership conflict %s", id)
			}
			// Preserve receiver-local extra app settings while replacing managed fields.
			var existing map[string]json.RawMessage
			if err = json.Unmarshal(apps[old], &existing); err != nil {
				return err
			}
			for _, k := range []string{"id", "branch", "manifest", "runtime", "arches", "bundles"} {
				delete(existing, k)
			}
			updated, err := json.Marshal(a)
			if err != nil {
				return err
			}
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(updated, &fields); err != nil {
				return err
			}
			for k, v := range fields {
				existing[k] = v
			}
			apps[old], err = json.Marshal(existing)
			if err != nil {
				return err
			}
		} else {
			if _, err := fs.Stat(fsys, flatpakEntryPath(id)); err == nil || !os.IsNotExist(err) {
				return fmt.Errorf("orphaned receiver ownership record for %s", id)
			}
			if a.Manifest != "" {
				if _, err := fs.Stat(fsys, a.Manifest); err == nil || !os.IsNotExist(err) {
					return fmt.Errorf("refusing to overwrite receiver-owned manifest for %s", id)
				}
			}
			v, err := json.Marshal(a)
			if err != nil {
				return err
			}
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(v, &fields); err != nil {
				return err
			}
			v, err = json.Marshal(fields)
			if err != nil {
				return err
			}
			apps = append(apps, v)
		}
	}
	config["apps"], err = json.Marshal(apps)
	if err != nil {
		return err
	}
	raw, err = flatpakJSON(config)
	if err != nil {
		return err
	}
	return writeOutput(root, "aetherpak.yaml", raw)
}
