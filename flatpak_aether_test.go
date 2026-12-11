// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestFlatpakBundleRecipe(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const repo, tag, id = "owner/project", "v1.0.0", "io.github.owner.Project"
	var assets []Asset
	for _, arch := range []string{"intel", "arm"} {
		name := "app-" + arch + ".flatpak"
		assets = append(assets, Asset{Name: name, Arch: arch, URL: flatpakAssetURL(repo, tag, name), SHA256: strings.Repeat("a", 64)})
	}
	d := TemplateData{Target: Target{ID: id}, Assets: assets}
	files, err := flatpakRecipe(root, repo, ReleaseInfo{Tag: tag, Assets: assets}, d, "", nil, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != flatpakEntryPath(id) {
		t.Fatalf("unexpected metadata: %+v", files)
	}
	raw, err := root.ReadFile(files[0].Asset)
	if err != nil {
		t.Fatal(err)
	}
	if digest(raw) != files[0].SHA256 {
		t.Fatal("metadata hash mismatch")
	}
	var entry flatpakEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}
	if len(entry.App.Bundles) != 2 || entry.App.Bundles["aarch64"].URL != assets[1].URL {
		t.Fatalf("unexpected bundle entries: %+v", entry)
	}
	if _, err := flatpakRecipe(root, repo, ReleaseInfo{Tag: tag}, TemplateData{Target: Target{ID: "app"}, Assets: assets}, "", nil, map[string]bool{}); err == nil {
		t.Fatal("accepted invalid application ID")
	}
}

func TestFlatpakReconcile(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const id, repo = "io.github.owner.App", "owner/project"
	e := flatpakEntry{Repository: repo, App: flatpakApp{ID: id, Branch: "stable", Bundles: map[string]flatpakBundle{"x86_64": {URL: flatpakAssetURL(repo, "v2", "app.flatpak"), SHA256: strings.Repeat("b", 64)}}}}
	raw, err := flatpakJSON(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeOutput(root, flatpakEntryPath(id), raw); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"aetherpak.yaml": {Data: []byte(`{"branding":{"accent_color":"blue"},"apps":[{"id":"io.github.owner.Other","manifest":"other.json"}]}`)}}
	owners := map[string]string{id: repo}
	if err := reconcileFlatpak(fsys, root, owners); err != nil {
		t.Fatal(err)
	}
	config, err := root.ReadFile("aetherpak.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), "io.github.owner.Other") || !strings.Contains(string(config), "accent_color") || !strings.Contains(string(config), "/v2/") {
		t.Fatalf("lost configuration: %s", config)
	}
	fsys["aetherpak.yaml"] = &fstest.MapFile{Data: config}
	if err := reconcileFlatpak(fsys, root, owners); err == nil {
		t.Fatal("overwrote manually owned app")
	}
	fsys[flatpakEntryPath(id)] = &fstest.MapFile{Data: raw}
	if err := reconcileFlatpak(fsys, root, owners); err != nil {
		t.Fatal(err)
	}
	repeated, err := root.ReadFile("aetherpak.yaml")
	if err != nil || string(config) != string(repeated) {
		t.Fatalf("reconciliation is not idempotent: %v", err)
	}
}

func TestFlatpakPaths(t *testing.T) {
	for _, p := range []string{"aetherpak.yaml", "bundles/io.github.owner.App/app.flatpak", "../manifests/io.github.owner.App.json", "manifests/io.github.owner.App.json/extra"} {
		if permitted("flatpak", p) {
			t.Errorf("accepted %s", p)
		}
	}
	if !permitted("flatpak", flatpakEntryPath("io.github.owner.App")) {
		t.Fatal("rejected metadata path")
	}
}

func TestFlatpakAssetSelectors(t *testing.T) {
	assets := []Asset{{Name: "flutter_google_datastore-0.1.49-linux.zip"}, {Name: "flutter_google_datastore-0.1.49-windows.zip"}}
	names, platforms, err := selectFlatpakAssets(assets, map[string]string{"x86_64": "flutter_google_datastore-*-linux.zip"})
	if err != nil || len(names) != 1 || platforms[names[0]] != "x86_64" {
		t.Fatalf("names=%v platforms=%v error=%v", names, platforms, err)
	}
	for _, selectors := range []map[string]string{
		{"x86_64": "*.zip"},
		{"aarch64": "missing-*.zip"},
		{"x86_64": "*-linux.zip", "aarch64": "*-linux.zip"},
		{"riscv64": "*-linux.zip"},
	} {
		if _, _, err := selectFlatpakAssets(assets, selectors); err == nil {
			t.Fatalf("accepted %v", selectors)
		}
	}
}

type flatpakFixtureSupplier struct {
	info ReleaseInfo
	data map[string][]byte
}

func (s flatpakFixtureSupplier) Release(_ context.Context, _, _ string) (ReleaseInfo, error) {
	return s.info, nil
}

func (s flatpakFixtureSupplier) Download(_ context.Context, _, _, asset string, out io.Writer) error {
	b, ok := s.data[asset]
	if !ok {
		return fmt.Errorf("missing asset %s", asset)
	}
	_, err := out.Write(b)
	return err
}

func TestFlatpakProducerReceiver(t *testing.T) {
	const repo, tag, id = "arran4/pull-packager", "v0.9.0", "io.github.arran4.PullPackager"
	name := "pull-packager_0.9.0_linux_amd64.tar.gz"
	config, err := os.ReadFile(".pull-packaging.txtar")
	if err != nil {
		t.Fatal(err)
	}
	s := flatpakFixtureSupplier{
		info: ReleaseInfo{Tag: tag, CreatedAt: "2026-12-11T00:00:00Z", Assets: []Asset{{Name: name, URL: flatpakAssetURL(repo, tag, name)}}},
		data: map[string][]byte{name: []byte("fixture binary archive")},
	}
	producer := t.TempDir() + "/producer"
	if err := release(context.Background(), s, fstest.MapFS{"config.txtar": {Data: config}}, repo, "config.txtar", tag, producer, false, "flatpak"); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{indexName, id + "-flatpak-app.json", id + "-flatpak-manifest.json"} {
		raw, err := os.ReadFile(producer + "/" + entry)
		if err != nil {
			t.Fatal(err)
		}
		s.info.Assets = append(s.info.Assets, Asset{Name: entry})
		s.data[entry] = raw
	}
	receiver := t.TempDir() + "/receiver"
	input := fstest.MapFS{"config.txtar": {Data: []byte("-- sources.txt --\n" + repo + "\n")}, "aetherpak.yaml": {Data: []byte(`{"remote_name":"existing","apps":[]}`)}}
	if err := pull(context.Background(), s, input, "config.txtar", "flatpak", receiver); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{flatpakEntryPath(id), flatpakManifestPath(id), "aetherpak.yaml"} {
		b, err := os.ReadFile(receiver + "/" + path)
		if err != nil {
			t.Fatal(err)
		}
		if !json.Valid(b) {
			t.Fatalf("invalid JSON at %s", path)
		}
		input[path] = &fstest.MapFile{Data: b}
	}
	manifest := string(input[flatpakManifestPath(id)].Data)
	if !strings.Contains(manifest, flatpakAssetURL(repo, tag, name)) || !strings.Contains(manifest, digest(s.data[name])) || !strings.Contains(manifest, "2026-12-11") || !strings.Contains(manifest, "0.9.0") {
		t.Fatalf("incorrect staged manifest: %s", manifest)
	}
	configJSON := string(input["aetherpak.yaml"].Data)
	if !strings.Contains(configJSON, "existing") || !strings.Contains(configJSON, flatpakManifestPath(id)) || !strings.Contains(configJSON, "master") || strings.Contains(configJSON, "aarch64") {
		t.Fatalf("incorrect staged catalogue: %s", configJSON)
	}
	repeated := t.TempDir() + "/repeat"
	if err := pull(context.Background(), s, input, "config.txtar", "flatpak", repeated); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{flatpakEntryPath(id), flatpakManifestPath(id), "aetherpak.yaml"} {
		raw, err := os.ReadFile(repeated + "/" + path)
		if err != nil || string(raw) != string(input[path].Data) {
			t.Fatalf("non-idempotent receiver output %s: %v", path, err)
		}
	}
}

func TestFlatpakYAMLTemplate(t *testing.T) {
	const name = "flatpak-binary/manifest.json.yaml.tmpl"
	files := map[string][]byte{
		name: []byte(`app-id: io.github.owner.App
runtime: org.gnome.Platform
runtime-version: "50"
sdk: org.gnome.Sdk
modules:
  - name: app
    sources:
      - type: inline
        dest-filename: app.xml
        contents: {{ renderFile "flatpak-binary/app.xml.tmpl" | json }}
      - type: inline
        dest-filename: app.patch
        contents: {{ file "flatpak-binary/app.patch" | json }}
`),
		"flatpak-binary/app.xml.tmpl": []byte("<release version=\"{{ .Version }}\"/>\n"),
		"flatpak-binary/app.patch":    []byte("line 1\nline 2\n"),
	}
	chosen, err := selectPackageTemplate(files, "flatpak-binary/manifest.json")
	if err != nil || chosen != name {
		t.Fatalf("template selection: %q %v", chosen, err)
	}
	raw, err := renderPackageTemplate(chosen, "flatpak-binary/manifest.json", files, TemplateData{Version: "1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	if runtime, err := flatpakManifestRuntime(raw, "io.github.owner.App"); err != nil || runtime != "org.gnome.Platform//50" {
		t.Fatalf("manifest runtime %q: %v", runtime, err)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	sources := data["modules"].([]any)[0].(map[string]any)["sources"].([]any)
	if sources[0].(map[string]any)["contents"] != "<release version=\"1.2.3\"/>\n" || sources[1].(map[string]any)["contents"] != "line 1\nline 2\n" {
		t.Fatalf("resource contents changed: %s", raw)
	}
	files["flatpak-binary/manifest.json.tmpl"] = []byte("{}")
	if _, err := selectPackageTemplate(files, "flatpak-binary/manifest.json"); err == nil {
		t.Fatal("accepted competing manifest templates")
	}
	for _, input := range []string{"a: 1\na: 2\n", "a: 1\n---\nb: 2\n", "a: {{ file \"missing\" }}", "null"} {
		files[name] = []byte(input)
		if _, err := renderPackageTemplate(name, "flatpak-binary/manifest.json", files, TemplateData{}); err == nil {
			t.Fatalf("accepted invalid template %q", input)
		}
	}
}
