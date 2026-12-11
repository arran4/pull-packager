// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/json"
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
	files, err := flatpakRecipe(root, repo, ReleaseInfo{Tag: tag, Assets: assets}, d, nil, map[string]bool{})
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
	if _, err := flatpakRecipe(root, repo, ReleaseInfo{Tag: tag}, TemplateData{Target: Target{ID: "app"}, Assets: assets}, nil, map[string]bool{}); err == nil {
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
